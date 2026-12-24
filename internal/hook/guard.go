package hook

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/shell"
)

// guard decides on one tool call. Each rule returns the reason to block, or "".
type guard struct {
	cfg  config.Guard
	home string
}

// check returns why a tool call is blocked, or "" to allow it. project is the folder
// Claude Code opened, when it is known.
func (g *guard) check(e Event, project string) string {
	if command, ok := e.command(); ok {
		if why := g.command(command, e.Cwd, e.workdir(), project); why != "" {
			return why
		}
	}
	s := &space{home: g.home, pool: []string{e.workdir()}}
	for _, p := range e.paths() {
		if why := g.word(p, s); why != "" {
			return why
		}
	}
	for _, model := range models(e.Input) {
		if g.banned(model) {
			return "Blocked: your settings do not allow the model " + model + "."
		}
	}
	return ""
}

func (g *guard) command(command, cwd, workdir, project string) string {
	script := shell.Parse(command)
	s := newSpace(script, g.home, workdir, project)
	for _, c := range script.Commands {
		for _, rule := range []func() string{
			func() string { return g.checkDenied(c) },
			func() string { return g.checkRoot(c) },
			func() string { return g.checkPaths(c, s) },
			func() string { return g.checkSigning(c, workdir) },
			func() string { return g.checkForcePush(c) },
			func() string { return g.checkModel(c) },
		} {
			if why := rule(); why != "" {
				return why
			}
		}
	}
	if g.cfg.CommitText {
		if why := checkText(script, func(before []shell.Command) *space {
			return newSpace(&shell.Script{Commands: before, Bound: script.Bound}, g.home, workdir, project)
		}); why != "" {
			return why
		}
	}
	if g.cfg.Checkouts {
		return checkCheckouts(script, s, cwd, project)
	}
	return ""
}

// checkDenied applies the user's own [[guard.deny]] rules.
func (g *guard) checkDenied(c shell.Command) string {
	for _, d := range g.cfg.Deny {
		if d.Program != "" && (c.Program == d.Program || slices.Contains(c.Via, d.Program)) {
			return strings.TrimSpace("Blocked: your settings do not allow `" + d.Program + "`. " + d.Reason)
		}
	}
	return ""
}

func (g *guard) checkRoot(c shell.Command) string {
	if len(c.Root) == 0 || g.cfg.Root == config.RootAllow {
		return ""
	}
	const byHand = "Give the user the command to run."
	if g.cfg.Root == config.RootBlock {
		return "Blocked: your settings do not allow `" + c.Root[0] + "`. " + byHand
	}
	for _, tool := range c.Root {
		if tool == "pkexec" {
			continue
		}
		if _, err := exec.LookPath("pkexec"); err != nil {
			return "Blocked: `" + tool + "` cannot ask for a password here, and this machine has no `pkexec`. " + byHand
		}
		return "Blocked: `" + tool + "` cannot ask for a password here. If the command needs root, run " +
			"`pkexec PROGRAM ARGS` (`pkexec --user NAME` for another user): the user types the password in a " +
			"dialog. pkexec starts in that user's home (--keep-cwd stays here) with a clean environment, and a " +
			"pipe or redirect that needs root goes inside `pkexec sh -c`. If no dialog can open: " + byHand
	}
	return ""
}

// checkForcePush blocks a push that can replace commits on the server.
func (g *guard) checkForcePush(c shell.Command) string {
	if !g.cfg.ForcePush || c.Program != "git" {
		return ""
	}
	sub, args := gitSubcommand(c.Args)
	if sub != "push" {
		return ""
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		cluster := ""
		if len(a) > 1 && a[0] == '-' && a[1] != '-' {
			cluster, _, _ = strings.Cut(a[1:], "o") // -o takes a value
		}
		if strings.HasPrefix(a, "--force") || a == "--mirror" || strings.HasPrefix(a, "+") || strings.Contains(cluster, "f") {
			return "Blocked: a force-push rewrites shared history. Give the user the exact command to run."
		}
		if a == "-o" || a == "--push-option" || a == "--repo" || a == "--receive-pack" || a == "--exec" {
			i++
		}
	}
	return ""
}

// agentPrograms are the harnesses' commands, whose arguments can choose a model.
var agentPrograms = []string{"agy", "claude", "codex", "cursor-agent", "gemini", "grok", "hermes", "hermes-acp",
	"hermes-agent", "pf", "pi"}

// banned reports whether a model is on the user's list. It compares whole parts of the
// name, so "mini" is in gpt-5-mini and not in gemini-3-pro.
func (g *guard) banned(model string) bool {
	parts := func(name string) string {
		return "-" + strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}), "-") + "-"
	}
	return slices.ContainsFunc(g.cfg.BannedModels, func(b string) bool {
		return parts(b) != "--" && strings.Contains(parts(model), parts(b))
	})
}

var (
	shortModel   = regexp.MustCompile(`(?s)^-[A-Za-z]*?m(.*)`)
	longModel    = regexp.MustCompile(`^--[a-z-]*-models?$`)
	modelSetting = regexp.MustCompile(`(?s)^(?:-c|--config=)?((?:[\w".-]*[._])?model\s*=.*)`)
)

// checkModel blocks a harness started with a model on the user's list. The flag is
// --model or --models, or a prefix of one down to --m, which some harnesses take; one
// such as --fallback-model; -m, alone or last in a group of short flags; or Codex's
// -c model=NAME. Each argument is read by itself, so a prompt
// that only mentions a flag is not one.
func (g *guard) checkModel(c shell.Command) string {
	if len(g.cfg.BannedModels) == 0 || !slices.Contains(agentPrograms, c.Program) {
		return ""
	}
	for i, arg := range c.Args {
		var value string
		var attached bool
		if m := modelSetting.FindStringSubmatch(arg); m != nil && (arg != m[1] || i > 0 && (c.Args[i-1] == "-c" || c.Args[i-1] == "--config")) {
			_, value, attached = strings.Cut(m[1], "=")
		} else if m := shortModel.FindStringSubmatch(arg); m != nil && !strings.HasPrefix(arg, "--") {
			attached, value = m[1] != "", strings.TrimPrefix(m[1], "=")
		} else {
			var name string
			name, value, attached = strings.Cut(arg, "=")
			if (len(name) < 3 || !strings.HasPrefix("--models", name)) && !longModel.MatchString(name) {
				continue
			}
		}
		if !attached && i+1 < len(c.Args) {
			value = c.Args[i+1]
		}
		if g.banned(value) {
			return "Blocked: your settings do not allow the model " + value + "."
		}
	}
	return ""
}

// models gives every `model` field in a tool's input, at any depth.
func models(value any) (out []string) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if name, ok := item.(string); ok && key == "model" {
				out = append(out, name)
			} else {
				out = append(out, models(item)...)
			}
		}
	case []any:
		for _, item := range v {
			out = append(out, models(item)...)
		}
	}
	return out
}

var (
	signingCommands = []string{"am", "cherry-pick", "commit", "commit-tree", "merge", "pull", "rebase", "revert", "tag"}
	gitValueOptions = []string{"--attr-source", "--config-env", "--exec-path", "--git-dir", "--namespace",
		"--super-prefix", "--work-tree", "-C", "-c"}
	// signerKeys are the Git settings that decide whether and how a commit is signed.
	signerKeys    = regexp.MustCompile(`(?i)^(user\.signingkey|gpg\.(format|program)|gpg\.\w+\.program|(commit|tag)\.gpgsign)$`)
	signerSection = regexp.MustCompile(`(?i)^(user|gpg(\..+)?|commit|tag)$`)
	signerFlag    = regexp.MustCompile(`^(--no-gpg-sign|-S.+|--gpg-sign=.+|--local-user=.+)$`)
	signerTag     = regexp.MustCompile(`^-[^-mF]*u`)                   // git tag -u KEY
	messageFlag   = regexp.MustCompile(`^(-[^-mCFSctu]*m|--message)$`) // the next word is text
	configWrites  = []string{"--add", "--remove-section", "--rename-section", "--replace-all", "--unset", "--unset-all"}
	configReads   = []string{"--get", "--get-all", "--get-regexp", "--get-urlmatch", "--list", "-l"}
	tagReads      = []string{"--contains", "--delete", "--list", "--merged", "--no-contains", "--no-merged", "--points-at", "--verify", "-d", "-l", "-n", "-v"}
	tagLines      = regexp.MustCompile(`^-n\d+$`)
	fastForwardOK = []string{"--ff-only", "--quiet", "--verbose", "-q", "-v"}
)

// gitOptions returns the index of git's subcommand, after its global options.
func gitOptions(args []string) int {
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		if slices.Contains(gitValueOptions, args[i]) {
			i++
		}
		i++
	}
	return min(i, len(args))
}

// gitSubcommand gives git's subcommand and its arguments, or "" when git only shows a
// help page or its version.
func gitSubcommand(args []string) (string, []string) {
	i := gitOptions(args)
	for k := 0; k < i; k++ {
		if slices.Contains(gitValueOptions, args[k]) {
			k++
		} else if slices.Contains([]string{"-h", "--help", "-v", "--version"}, args[k]) {
			return "", nil
		}
	}
	if i == len(args) {
		return "", nil
	}
	return args[i], args[i+1:]
}

// checkSigning blocks a command that turns commit signing off, points it at another key
// or program, or runs a command that signs without the session's Git settings, which a
// harness can pass in GIT_CONFIG_* variables.
func (g *guard) checkSigning(c shell.Command, dir string) string {
	if !g.cfg.Signing {
		return ""
	}
	const keep = "Blocked: this can change how commits are signed. Never commit unsigned, or with another signer or key."
	isGitVar := func(name string) bool { return strings.HasPrefix(name, "GIT_CONFIG_") }
	if slices.ContainsFunc(c.Vars, func(v shell.Var) bool { return isGitVar(v.Name) }) || slices.ContainsFunc(unexported(c), isGitVar) {
		return keep
	}
	if c.Program != "git" {
		return ""
	}
	if changesSigner(c.Args) {
		return keep
	}
	if (c.Cleared || slices.ContainsFunc(c.Unset, isGitVar)) && signsOrPushes(c.Args, dir) {
		return "Blocked: this command signs or pushes, but runs without the session's Git settings, such as the " +
			"commit signer. Run it without `env -i`, `env -u GIT_CONFIG_...`, `sudo` or `pkexec`."
	}
	return ""
}

// unexported gives the variables a builtin takes from every later command.
func unexported(c shell.Command) []string {
	flag := func(sign byte, letter string) bool {
		return slices.ContainsFunc(c.Args, func(a string) bool {
			return len(a) > 1 && a[0] == sign && strings.Contains(a, letter)
		})
	}
	switch {
	case c.Program == "unset", c.Program == "export" && flag('-', "n"),
		(c.Program == "declare" || c.Program == "typeset") && flag('+', "x"):
		var names []string
		for _, a := range c.Args {
			name, _, _ := strings.Cut(a, "=")
			names = append(names, name)
		}
		return names
	}
	return nil
}

func changesSigner(args []string) bool {
	i := gitOptions(args)
	for k := 0; k < i; k++ {
		setting := ""
		switch a := args[k]; {
		case slices.Contains(gitValueOptions, a):
			k++
			if (a == "-c" || a == "--config-env") && k < len(args) {
				setting = args[k]
			}
		case strings.HasPrefix(a, "--config-env="):
			setting = strings.TrimPrefix(a, "--config-env=")
		case strings.HasPrefix(a, "-c"):
			setting = a[2:] // -ckey=value
		}
		if name, _, _ := strings.Cut(setting, "="); signerKeys.MatchString(name) {
			return true
		}
	}
	if i == len(args) {
		return false
	}
	command, rest := args[i], beforeDashes(args[i+1:])
	if slices.Contains(signingCommands, command) {
		for i, a := range rest {
			message := i > 0 && messageFlag.MatchString(rest[i-1])
			if !message && (signerFlag.MatchString(a) || command == "tag" && (a == "--local-user" || signerTag.MatchString(a))) {
				return true
			}
		}
		return false
	}
	if command != "config" || len(rest) == 0 {
		return false
	}
	section := slices.IndexFunc(rest, func(a string) bool {
		return strings.HasSuffix(a, "remove-section") || strings.HasSuffix(a, "rename-section")
	})
	if section >= 0 && slices.ContainsFunc(rest[section:], signerSection.MatchString) {
		return true
	}
	key := slices.IndexFunc(rest, signerKeys.MatchString)
	if key < 0 {
		return false
	}
	has := func(flags []string) bool {
		return slices.ContainsFunc(rest, func(a string) bool { return slices.Contains(flags, a) })
	}
	if (rest[0] == "get" || rest[0] == "list" || has(configReads)) && !has(configWrites) {
		return false
	}
	return key+1 < len(rest) || has(configWrites) || rest[0] == "set" || rest[0] == "unset"
}

func beforeDashes(args []string) []string {
	if i := slices.Index(args, "--"); i >= 0 {
		return args[:i]
	}
	return args
}

// signsOrPushes reports whether git, run in dir, starts a command that signs or pushes.
// It reads the subcommand through its aliases, as git does. An alias to a shell command
// can run anything, so it counts. An abort, a help page, a plain `git pull --ff-only`
// and a `git tag` that makes no tag do not.
func signsOrPushes(args []string, dir string) bool {
	command, rest := gitSubcommand(args)
	known := func() bool { return command == "push" || slices.Contains(signingCommands, command) }
	for range 5 { // an alias can name another alias
		if command == "" || known() {
			break // git never reads an alias for one of its own commands
		}
		out, err := gitLine(dir, append(slices.Clone(args[:gitOptions(args)]), "config", "--get", "alias."+command)...)
		alias := strings.Fields(out)
		if err != nil || len(alias) == 0 {
			break
		}
		if strings.HasPrefix(alias[0], "!") {
			return true
		}
		command, rest = alias[0], append(alias[1:], rest...)
	}
	if !known() || len(rest) == 1 && slices.Contains([]string{"--abort", "--quit", "--help", "-h"}, rest[0]) {
		return false
	}
	isOption := func(a string) bool { return strings.HasPrefix(a, "-") }
	switch command {
	case "pull": // a fast-forward makes no commit; any other option could undo --ff-only
		return !slices.Contains(rest, "--ff-only") || slices.ContainsFunc(rest, func(a string) bool {
			return isOption(a) && !slices.Contains(fastForwardOK, a)
		})
	case "tag":
		reads := slices.ContainsFunc(beforeDashes(rest), func(a string) bool {
			name, _, _ := strings.Cut(a, "=")
			return slices.Contains(tagReads, name) || tagLines.MatchString(a)
		})
		return !reads && slices.ContainsFunc(rest, func(a string) bool { return !isOption(a) })
	}
	return true
}

// abs makes a path from a command absolute.
func abs(path, dir string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return dir + "/" + path
}
