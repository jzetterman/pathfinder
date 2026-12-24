package hook

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/shell"
)

// treeCommands are the git subcommands that move HEAD or change the index or tracked
// files. Run in a checkout that another session uses, any of them can move its branch or
// discard its edits. changesTree adds the writing forms of branch, symbolic-ref, fetch
// and submodule, and lets the read-only forms of others pass. pull is left out: git
// refuses one that would overwrite uncommitted edits.
var treeCommands = []string{"add", "am", "apply", "bisect", "checkout", "cherry-pick", "clean", "commit",
	"merge", "mv", "rebase", "reset", "restore", "revert", "rm", "stash", "switch", "update-ref"}

var dryClean = regexp.MustCompile(`^-[A-Za-z]*n`)

func hasAny(args []string, wanted ...string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return slices.Contains(wanted, a) })
}

// shortFlag reports whether a group of short flags, such as -fm, holds one of letters.
func shortFlag(args []string, letters string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a, letters)
	})
}

// changesTree reports whether a command can move HEAD or change the files of the
// checkout it runs in.
func changesTree(c shell.Command) bool {
	switch c.Program {
	case "git":
		command, rest := gitSubcommand(c.Args)
		first := ""
		if len(rest) > 0 {
			first = rest[0]
		}
		switch {
		case first == "-h" || first == "--help":
			return false
		case command == "branch":
			return shortFlag(rest, "mM") || slices.ContainsFunc(rest, func(a string) bool { return strings.HasPrefix(a, "--move") })
		case command == "symbolic-ref":
			words := slices.DeleteFunc(slices.Clone(rest), func(a string) bool { return strings.HasPrefix(a, "-") })
			return shortFlag(rest, "d") || hasAny(rest, "--delete") || len(words) > 1
		case command == "fetch":
			return shortFlag(rest, "u") || hasAny(rest, "--update-head-ok")
		case command == "submodule":
			return hasAny(rest, "update", "deinit", "add")
		case command == "stash" && (first == "list" || first == "show"),
			command == "apply" && !hasAny(rest, "--apply") && hasAny(rest, "--check", "--stat", "--numstat", "--summary"),
			command == "clean" && slices.ContainsFunc(rest, func(a string) bool { return a == "--dry-run" || dryClean.MatchString(a) }),
			command == "checkout" && len(rest) == 0:
			return false
		}
		return slices.Contains(treeCommands, command)
	case "gh":
		if hasAny(c.Args, "-h", "--help") {
			return false
		}
		words := ghWords(c.Args)
		if len(words) < 2 {
			return false
		}
		switch words[0] + " " + words[1] {
		case "pr checkout", "pr co":
			return true
		case "pr merge":
			// With a repo named, gh merges on GitHub only. Without one, --delete-branch
			// switches the local checkout.
			return !slices.ContainsFunc(c.Args, func(a string) bool {
				return strings.HasPrefix(a, "-R") || a == "--repo" || strings.HasPrefix(a, "--repo=")
			})
		case "repo sync":
			return len(words) == 2 // with no repo named, it syncs the local checkout
		}
	}
	return false
}

// ghWords gives gh's words without its flags and their values.
func ghWords(args []string) (out []string) {
	for i := 0; i < len(args); i++ {
		if hasAny(args[i:i+1], "-R", "--repo", "-s", "--source", "-b", "--branch") {
			i++
		} else if !strings.HasPrefix(args[i], "-") {
			out = append(out, args[i])
		}
	}
	return out
}

// switchLong are the long options of git switch and git checkout (2.56), true for those
// that take a value. --track and --recurse-submodules take one only after `=`.
var switchLong = map[string]map[string]bool{
	"switch": {"create": true, "force-create": true, "guess": false, "discard-changes": false, "quiet": false,
		"recurse-submodules": false, "progress": false, "merge": false, "conflict": true, "detach": false,
		"track": false, "force": false, "orphan": true, "overwrite-ignore": false, "ignore-other-worktrees": false},
	"checkout": {"guess": false, "overlay": false, "auto-advance": false, "quiet": false, "recurse-submodules": false,
		"progress": false, "merge": false, "conflict": true, "detach": false, "track": false, "force": false,
		"orphan": true, "overwrite-ignore": false, "ignore-other-worktrees": false, "ours": false, "theirs": false,
		"patch": false, "unified": true, "inter-hunk-context": true, "ignore-skip-worktree-bits": false,
		"pathspec-from-file": true, "pathspec-file-nul": false},
}

var (
	switchShortValue = map[string]string{"switch": "cC", "checkout": "bBU"}
	switchShort      = map[byte]string{'c': "create", 'C': "force-create", 'b': "create", 'B': "force-create",
		'd': "detach", 'p': "patch", '2': "ours", '3': "theirs"}
)

// switchOptions reads the arguments of git switch or checkout as git does: options
// anywhere, a unique prefix of a long name, and groups such as -qb NAME or -qbNAME.
// A --no- option clears an earlier one. dashed is true when there is a `--`.
func switchOptions(command string, args []string) (options map[string]bool, words, paths []string, dashed bool) {
	options = map[string]bool{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return options, words, args[i+1:], true
		case strings.HasPrefix(arg, "--"):
			name, _, inline := strings.Cut(arg[2:], "=")
			name, negated := strings.CutPrefix(name, "no-")
			var match []string
			for option := range switchLong[command] {
				if option == name {
					match = []string{name}
					break
				}
				if strings.HasPrefix(option, name) {
					match = append(match, option)
				}
			}
			if len(match) != 1 {
				continue
			}
			if negated {
				delete(options, match[0])
				continue
			}
			options[match[0]] = true
			if switchLong[command][match[0]] && !inline {
				i++
			}
		case len(arg) > 1 && arg[0] == '-':
			for k := 1; k < len(arg); k++ {
				if name, ok := switchShort[arg[k]]; ok {
					options[name] = true
				}
				if strings.IndexByte(switchShortValue[command], arg[k]) >= 0 {
					if k == len(arg)-1 {
						i++ // the value is the next word
					}
					break
				}
			}
		default:
			words = append(words, arg)
		}
	}
	return options, words, nil, false
}

// switching says how a command can switch the branch of the checkout it runs in.
type switching struct {
	can    bool
	always bool
	word   string // the branch, or for `git checkout WORD` perhaps a file
	file   bool   // word can be a file
}

// switchTarget covers git switch, git checkout, git stash branch and gh pr checkout.
func switchTarget(c shell.Command) switching {
	if c.Program == "gh" {
		words := ghWords(c.Args)
		yes := !hasAny(c.Args, "-h", "--help") && len(words) > 1 && words[0] == "pr" && (words[1] == "checkout" || words[1] == "co")
		return switching{can: yes, always: yes}
	}
	if c.Program != "git" {
		return switching{}
	}
	command, rest := gitSubcommand(c.Args)
	if hasAny(rest, "-h", "--help") {
		return switching{}
	}
	if command == "stash" && len(rest) > 0 && rest[0] == "branch" {
		return switching{can: true, always: true}
	}
	if command != "switch" && command != "checkout" {
		return switching{}
	}
	options, words, paths, dashed := switchOptions(command, rest)
	if options["create"] || options["force-create"] || options["orphan"] || options["detach"] {
		return switching{can: true, always: true}
	}
	restores := len(paths) > 0 || options["patch"] || options["ours"] || options["theirs"] || len(words) > 1
	if command == "checkout" && restores || len(words) == 0 {
		return switching{} // checkout [TREE] [--] PATH... restores files; a bare switch fails
	}
	return switching{can: true, word: words[0], file: command == "checkout" && !dashed}
}

// switchesBranch reports whether t moves the main checkout at top off its branch.
// `git checkout WORD` restores files when WORD names no commit but matches a file.
func switchesBranch(top, where string, t switching) bool {
	if t.always || t.word == "-" {
		return true
	}
	if t.word == "HEAD" || t.word == "@" {
		return false
	}
	if branch, err := gitLine(top, "symbolic-ref", "--short", "-q", "HEAD"); err == nil && branch == t.word {
		return false
	}
	if t.file {
		if _, err := git(top, "rev-parse", "--verify", "-q", t.word+"^{commit}"); err != nil {
			if !isDir(where) {
				where = top
			}
			_, err := git(where, "ls-files", "--error-unmatch", "--", t.word)
			return err != nil
		}
	}
	return true
}

// treeDirs is where one command that changes a checkout acts: each directory in the
// pool, moved by env -C and then git -C. --git-dir, --work-tree, GIT_DIR and
// GIT_WORK_TREE add their directories, since either one alone still uses the other.
func treeDirs(c shell.Command, s *space) []string {
	at := s.at(c)
	if c.Program != "git" {
		return at.pool
	}
	var trees []string
	for i := 0; i < gitOptions(c.Args); i++ {
		name, value, inline := strings.Cut(c.Args[i], "=")
		if slices.Contains(gitValueOptions, name) && !inline && i+1 < len(c.Args) {
			i++
			value = c.Args[i]
		}
		switch name {
		case "-C":
			at.move(value)
		case "--git-dir", "--work-tree":
			trees = append(trees, value)
		}
	}
	out := slices.Clone(at.pool)
	for _, word := range slices.Concat(trees, s.bound["GIT_DIR"], s.bound["GIT_WORK_TREE"]) {
		out = append(out, at.paths(word)...)
	}
	return out
}

// checkouts answers questions about the repos on disk, each asked of git once.
type checkouts struct{ tops map[string]string }

// main is the top of a repo's main checkout when path is in one, else "". A linked
// worktree is not one. A path in .git counts as the checkout around it, and a missing
// path as its nearest parent.
func (k *checkouts) main(path string) string {
	outside := func(p string) string {
		if at := strings.Index(p+"/", "/.git/"); at >= 0 {
			return p[:at]
		}
		return p
	}
	path = outside(path)
	for !isDir(path) && filepath.Dir(path) != path {
		path = filepath.Dir(path)
	}
	path = outside(realpath(path)) // a link can point into .git
	if top, ok := k.tops[path]; ok {
		return top
	}
	top := ""
	out, err := gitLine(path, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
	if lines := strings.Split(out, "\n"); err == nil && len(lines) == 3 && realpath(lines[1]) == realpath(lines[2]) {
		top = realpath(lines[0])
	}
	k.tops[path] = top
	return top
}

// submoduleOf reports whether top is a submodule of own, or of one of its submodules,
// rather than a clone that only sits inside it.
func submoduleOf(top, own string) bool {
	for range 5 {
		parent, err := gitLine(top, "rev-parse", "--show-superproject-working-tree")
		if err != nil || parent == "" {
			return false
		}
		if top = realpath(parent); top == own {
			return true
		}
		if !inside(top, own) {
			return false
		}
	}
	return false
}

// checkCheckouts blocks a command that switches the branch of the session's own main
// checkout, or can change another repo's main checkout, since another session may be
// using either. Linked worktrees and the session's own submodules stay free.
func checkCheckouts(script *shell.Script, s *space, cwd, project string) string {
	type target struct {
		dir string
		to  switching
	}
	var targets []target
	for _, c := range script.Commands {
		if !changesTree(c) {
			continue
		}
		to := switchTarget(c)
		for _, dir := range treeDirs(c, s) {
			if t := (target{dir, to}); !slices.Contains(targets, t) {
				targets = append(targets, t)
			}
		}
	}
	if len(targets) == 0 {
		return ""
	}
	known := &checkouts{tops: map[string]string{}}
	if project == "" {
		project = cwd
	}
	own := repoRoot(project)
	for _, t := range targets {
		top := known.main(t.dir)
		if top == "" {
			continue
		}
		if top == own {
			if t.to.can && switchesBranch(top, t.dir, t.to) {
				return "Blocked: this command switches the branch of " + top + ", the main checkout, which other " +
					"sessions may share. Work in a new worktree: `git -C " + top + " worktree add " + top +
					"-<branch> -b <branch> <base>`. If this command moves into a worktree with `cd`, run that `cd` on " +
					"its own first. To restore a file, use `git restore FILE`. If the user wants this checkout " +
					"switched, give them the command."
			}
			continue
		}
		if own != "" && inside(top, own) && submoduleOf(top, own) {
			continue
		}
		base, err := gitLine(top, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
		if err != nil {
			base = "origin/main"
		}
		here := ""
		if own != "" && known.main(filepath.Clean(cwd)) == top {
			here = " Your shell is in " + top + ": run `cd " + own + "` on its own first."
		}
		return "Blocked: this command can change the branch or files of " + top + ", the main checkout of another " +
			"repo, which another session may be using. `git pull` may sync it. To change it, work in a worktree: " +
			"`git -C " + top + " worktree add " + top + "-<branch> -b <branch> " + base + "`, and merge with " +
			"`gh pr merge -R <owner>/<repo>`. If part of this command works in your own checkout or a worktree, run " +
			"that part as its own command." + here
	}
	return ""
}
