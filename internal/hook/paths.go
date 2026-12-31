package hook

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/shell"
	"github.com/jzetterman/pathfinder/internal/wsl"
)

// maxDirs bounds the directories one command can name. A command with more is a script.
const maxDirs = 64

// space holds what a command line says about directories and variables, so a rule can
// ask which paths a word may mean.
type space struct {
	home  string
	bound map[string][]string
	pool  []string // where the shell may be: its start, and each cd or pushd target
}

// newSpace reads the variables and the cd targets of a script that starts in start.
// Every cd counts for the whole command, so a subshell, popd or loop cannot hide one.
func newSpace(script *shell.Script, home, start, project string) *space {
	s := &space{home: home, bound: script.Bound}
	for name, value := range map[string]string{"HOME": home, "PWD": start, "CLAUDE_PROJECT_DIR": project} {
		if value != "" {
			s.bound[name] = append(s.bound[name], value)
		}
	}
	s.add(filepath.Clean(start), realpath(start))
	for _, c := range script.Commands {
		if c.Program != "cd" && c.Program != "pushd" {
			continue
		}
		operands, physical := cdTargets(c.Program, c.Args)
		for _, word := range operands {
			for _, w := range s.expand(word) {
				s.add(resolve(w, s.pool, physical)...)
			}
		}
	}
	return s
}

func (s *space) add(paths ...string) {
	for _, p := range paths {
		if len(s.pool) < maxDirs && !slices.Contains(s.pool, p) {
			s.pool = append(s.pool, p)
		}
	}
}

var cdFlags = regexp.MustCompile(`^-[LPe@]+$`)

// cdTargets gives the operands of cd or pushd. A bare cd goes home. The last of -L and
// -P wins; -P follows links before `..`.
func cdTargets(program string, args []string) (operands []string, physical bool) {
	var flags string
	for i, a := range args {
		if a == "--" {
			operands = args[i+1:]
			break
		}
		if cdFlags.MatchString(a) {
			flags += a
		}
		if a != "" && a[0] != '-' && a[0] != '+' {
			operands = append(operands, a)
		}
	}
	if len(operands) == 0 && program == "cd" && !slices.Contains(args, "-") {
		operands = []string{"~"}
	}
	return operands, strings.LastIndex(flags, "P") > strings.LastIndex(flags, "L")
}

var variable = regexp.MustCompile(`\$(?:([A-Za-z_][A-Za-z0-9_]*|[1-9@*])|\{([A-Za-z_][A-Za-z0-9_]*|[1-9@*])(?:[%#][^}]*)?\})`)

// expand gives the words that a word can become with the variables the command sets
// itself, and HOME and PWD. ${NAME%...} counts as NAME. A word that needs a value the
// guard cannot see gives nothing.
func (s *space) expand(word string) (out []string) {
	words := []string{word}
	for range 8 { // a variable may name another
		var todo []string
		for _, w := range words {
			found := false
			for _, m := range variable.FindAllStringSubmatchIndex(w, -1) {
				at := 2
				if m[2] < 0 {
					at = 4
				}
				values, ok := s.bound[w[m[at]:m[at+1]]]
				if !ok {
					continue
				}
				found = true
				for _, v := range values {
					todo = append(todo, w[:m[0]]+v+w[m[1]:])
				}
				break
			}
			if !found && !strings.ContainsAny(w, "$`") {
				out = append(out, s.tilde(w))
			}
		}
		words = todo[:min(len(todo), maxDirs)]
	}
	return out[:min(len(out), maxDirs)]
}

// at is the space as one command sees it, after its env -C and sudo -D.
func (s *space) at(c shell.Command) *space {
	moved := *s
	for _, dir := range c.Dirs {
		moved.move(dir)
	}
	return &moved
}

// in moves the space to the folder that git's -C options name.
func (s *space) in(c shell.Command) *space {
	if c.Program == "git" {
		for i := 0; i < gitOptions(c.Args)-1; i++ {
			if slices.Contains(gitValueOptions, c.Args[i]) {
				if c.Args[i] == "-C" {
					s.move(c.Args[i+1])
				}
				i++
			}
		}
	}
	return s
}

// move changes the pool to the folders that a word names from it. An unknown one leaves
// the pool as it is.
func (s *space) move(word string) {
	if to := s.paths(word); len(to) > 0 {
		s.pool = to
	}
}

// paths gives the real paths that a word can mean.
func (s *space) paths(word string) (out []string) { return s.resolved(word, true) }

// either also gives the paths before their links are followed: a key in ~/.ssh can link to
// another folder.
func (s *space) either(word string) []string {
	return append(s.resolved(word, true), s.resolved(word, false)...)
}

func (s *space) resolved(word string, physical bool) (out []string) {
	for _, w := range s.expand(word) {
		out = append(out, resolve(w, s.pool, physical)...)
	}
	return out
}

func (s *space) tilde(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		return s.home + path[1:]
	}
	return path
}

// resolve gives the absolute paths that a word can mean from each base. A shell's cd is
// logical: `..` undoes the last step, even through a link. Everything else is physical.
func resolve(word string, bases []string, physical bool) (out []string) {
	paths := []string{word}
	if !filepath.IsAbs(word) {
		paths = nil
		for _, b := range bases {
			paths = append(paths, b+"/"+word)
		}
	}
	for _, p := range paths {
		matches := []string{p}
		if strings.ContainsAny(p, "*?[") {
			if found, err := filepath.Glob(strings.TrimRight(p, "/")); err == nil && len(found) > 0 {
				matches = found
			}
		}
		for _, m := range matches {
			if physical {
				out = append(out, realpath(m))
			} else {
				out = append(out, filepath.Clean(m))
			}
		}
	}
	return out[:min(len(out), maxDirs)]
}

var (
	// textPrograms take text or settings. Their arguments are not files to open.
	textPrograms = []string{"declare", "echo", "export", "gh", "git", "local", "printf", "readonly", "typeset"}
	// searchers take a pattern first, and files after it.
	searchers = []string{"ack", "ag", "egrep", "fgrep", "grep", "rg"}
	// showers print, edit, pack or send the files they are given.
	showers = []string{"7z", "base64", "bat", "batcat", "bzip2", "cat", "cmp", "code", "comm", "curl", "cut", "dd", "diff",
		"emacs", "gbase64", "gzip", "head", "hexdump", "less", "more", "nano", "nl", "nvim", "od",
		"paste", "sort", "split", "strings", "sudoedit", "tac", "tail", "vi", "vim", "wget", "xclip", "xxd", "xz",
		"zip", "zstd"}
	// editors take a script first, and files after it.
	editors = []string{"awk", "gawk", "gsed", "jq", "sed", "yq"}
	// copiers copy every operand to the last one.
	copiers = []string{"cp", "install", "mv", "rsync", "scp"}
	// coders run code from an argument.
	coders = regexp.MustCompile(`^(node|perl|php|python[\d.]*|ruby)$`)
	// keyOption is an option or setting whose value is the path of a key to use, as in
	// --private-key PATH, --ssh-key-file=PATH and IdentityFile=PATH.
	keyOption = regexp.MustCompile(`(?i)(?:key|identity|ssh)[\w-]*$|IdentityFile$`)
	// identityFlag is ssh's -i at the end of a text, as in rsync -e "ssh -i PATH".
	identityFlag = regexp.MustCompile(`(?:^|[^\w-])-i$`)
)

// checkPaths blocks a command that names a path the user listed, or that shows or copies
// a private key.
func (g *guard) checkPaths(c shell.Command, s *space) string {
	for _, f := range c.Files { // the shell opens these before env -C moves
		if why := g.word(f, s); why != "" {
			return why
		}
	}
	for _, b := range c.Before {
		if why := g.checkPaths(b, s); why != "" {
			return why
		}
	}
	s = s.at(c).in(c)
	moved := *s
	files, folder := shownFiles(c, &moved)
	for _, check := range []struct {
		words []named
		from  *space
	}{{append(namedFiles(c), candidates(c.Path, "")...), s}, {files, &moved}} {
		for _, w := range check.words {
			for _, p := range check.from.either(w.path) {
				if g.listed(p) {
					return listedPath(p)
				}
			}
		}
	}
	s = &moved
	for _, f := range files {
		if f.toUse {
			continue
		}
		for _, p := range s.either(f.path) {
			if g.privateKey(p) || folder && g.keyFolder(p) {
				return keyPath(p)
			}
		}
	}
	if g.cfg.PrivateKeys && len(files) > 0 && slices.Contains(c.Args, "{}") {
		return g.foundKey(c, s)
	}
	return ""
}

// word checks a path that a tool or a redirection opens.
func (g *guard) word(word string, s *space) string {
	for _, w := range candidates(word, "") {
		for _, p := range s.either(w.path) {
			if g.listed(p) {
				return listedPath(p)
			}
			if g.privateKey(p) {
				return keyPath(p)
			}
		}
	}
	return ""
}

func listedPath(p string) string {
	return "Blocked: " + p + " is on the list of paths that agents may not open."
}

func keyPath(p string) string {
	return "Blocked: " + p + " holds a private key. ssh and git use it on their own; do not open or copy it."
}

// named is a path in a command's words. toUse is true for the value of an option that
// names a key for a program to use, such as ssh's -i.
type named struct {
	path  string
	toUse bool
}

var homePath = regexp.MustCompile("(?:~|\\$HOME|\\$\\{HOME\\}|/)[^\\s'\"`;,()|&<>]*")

// candidates gives the paths that a word can hold: the word, the value after = or @, and
// any absolute path inside it, as in python -c "open('/home/sam/.ssh/id_rsa')". before is
// the word before it.
func candidates(word, before string) []named {
	if len(word) > 4096 {
		word = word[:4096]
	}
	option := strings.HasPrefix(before, "-") && keyOption.MatchString(before)
	out := []named{{word, option}}
	if name, value, ok := strings.Cut(word, "="); ok {
		out = append(out, named{value, option || keyOption.MatchString(name)})
	}
	if rest, ok := strings.CutPrefix(word, "@"); ok { // curl -d @FILE
		out = append(out, named{rest, false})
	}
	for _, m := range homePath.FindAllStringIndex(word, maxDirs) {
		if m[0] == 0 && m[1] == len(word) {
			break
		}
		lead := strings.TrimRight(word[:m[0]], ` "',`)
		name, setting := strings.CutSuffix(lead, "=")
		out = append(out, named{word[m[0]:m[1]], option || identityFlag.MatchString(lead) || setting && keyOption.MatchString(name)})
	}
	return out
}

func allCandidates(args []string) (out []named) {
	before := ""
	for _, a := range args {
		out = append(out, candidates(a, before)...)
		before = a
	}
	return out
}

// sendsFiles reports whether git or gh opens files outside the repo.
func sendsFiles(c shell.Command) bool {
	command := append(ghCommand(c.Args), "")[0]
	return c.Program == "gh" && (command == "gist" || command == "release") ||
		c.Program == "git" && slices.Contains(c.Args, "--no-index")
}

// textOptions are the options whose value is text, or a pattern for files to leave out.
var textOptions = map[string][]string{
	"gh":    {"--desc", "--notes", "--title", "-d", "-n", "-t"},
	"rsync": {"--exclude", "--filter", "--include", "-f"},
	"tar":   {"--exclude"},
}

// withoutText gives the arguments, without the values of textOptions and what zip -x
// leaves out.
func withoutText(c shell.Command) (args []string) {
	text := textOptions[c.Program]
	for i := 0; i < len(c.Args); i++ {
		a := c.Args[i]
		name, _, inline := strings.Cut(a, "=")
		switch {
		case slices.Contains(text, name):
			if !inline {
				i++
			}
		case c.Program == "zip" && (a == "-x" || a == "--exclude"):
			for i+1 < len(c.Args) && !strings.HasPrefix(c.Args[i+1], "-") {
				i++
			}
		case c.Program == "gh":
			file, _, _ := strings.Cut(a, "#") // FILE#LABEL
			args = append(args, file)
		default:
			args = append(args, a)
		}
	}
	return args
}

// lineFlag is the -n or -p with which perl and ruby read files as sed does.
var lineFlag = regexp.MustCompile(`^-[A-Za-z0-9]*[np][A-Za-z0-9]*$`)

func isEditor(c shell.Command) bool {
	return slices.Contains(editors, c.Program) ||
		(c.Program == "perl" || c.Program == "ruby") && slices.ContainsFunc(c.Args, lineFlag.MatchString)
}

// scriptFlag is -e, alone or last in a group: the next word is a script.
var scriptFlag = regexp.MustCompile(`^-[A-Za-z0-9]*e$`)

// attachedScript is -e in a group with the script in the same word, as in -nep.
var attachedScript = regexp.MustCompile(`^-[acnlprsuwzE0-9]*e.`)

// editedFiles gives the files that sed, awk, jq and their kind read, without the script.
func editedFiles(c shell.Command) (files []string) {
	scripted := false
	var operands []string
	for i := 0; i < len(c.Args); i++ {
		a := c.Args[i]
		switch {
		case a == "--expression" || scriptFlag.MatchString(a) && c.Program != "jq" && c.Program != "yq":
			scripted = true
			i++
		case strings.HasPrefix(a, "--expression="), attachedScript.MatchString(a) && c.Program != "jq" && c.Program != "yq":
			scripted = true
		case a == "-f" || a == "--file" || a == "--from-file":
			scripted = true
			if i+1 < len(c.Args) {
				i++
				files = append(files, c.Args[i])
			}
		case a == "--arg" || a == "--argjson":
			i += 2
		case (a == "-v" || a == "-F") && strings.HasSuffix(c.Program, "awk"):
			i++
		case a == "" && i > 0 && c.Args[i-1] == "-i": // macOS: sed -i '' SCRIPT FILE
		case !strings.HasPrefix(a, "-"):
			if c.Program == "yq" && len(operands) == 0 && slices.Contains([]string{"e", "ea", "eval", "eval-all"}, a) {
				continue
			}
			operands = append(operands, a)
		}
	}
	if !scripted && len(operands) > 0 {
		operands = operands[1:]
	}
	return append(files, operands...)
}

// namedFiles gives every path in a command's arguments, except in those that are text.
func namedFiles(c shell.Command) []named {
	switch {
	case slices.Contains(textPrograms, c.Program) && !sendsFiles(c), c.Program == "eval":
		return nil // Parse lists eval's commands on their own
	case slices.Contains(searchers, c.Program):
		return allCandidates(searchedFiles(c.Program, c.Args))
	case isEditor(c):
		return allCandidates(editedFiles(c))
	}
	return allCandidates(slices.DeleteFunc(withoutText(c), func(a string) bool {
		return c.Script != "" && a == c.Script || isRemote(c, a)
	}))
}

// shownFiles gives the paths whose content a command shows or copies. Most programs show
// none: a key that ssh, docker or a script gets is there to be used. folder is true when
// it takes whole folders.
func shownFiles(c shell.Command, s *space) (files []named, folder bool) {
	switch {
	case isEditor(c):
		return allCandidates(editedFiles(c)), false
	case slices.Contains(showers, c.Program):
		return allCandidates(withoutText(c)), c.Program == "zip" || c.Program == "7z"
	case slices.Contains(searchers, c.Program):
		return allCandidates(searchedFiles(c.Program, c.Args)), false
	case slices.Contains(copiers, c.Program):
		return allCandidates(copied(c)), true
	case c.Program == "tar":
		return allCandidates(packed(withoutText(c), s)), true
	case sendsFiles(c):
		return allCandidates(withoutText(c)), false
	case coders.MatchString(c.Program):
		for i, a := range c.Args {
			if i > 0 && slices.Contains([]string{"-c", "-e", "-p", "-r", "--eval", "--print"}, c.Args[i-1]) {
				files = append(files, candidates(a, "")...)
				if strings.Contains(a, "argv") && strings.Contains(a, "open(") {
					files = append(files, allCandidates(c.Args[i+1:])...)
				}
			}
		}
	}
	return files, false
}

// isRemote reports whether scp or rsync reads a word as a path on another machine: a
// colon comes before any slash.
func isRemote(c shell.Command, a string) bool {
	if c.Program != "scp" && c.Program != "rsync" {
		return false
	}
	i := strings.IndexAny(a, ":/")
	return i > 0 && a[i] == ':' && a[0] != '-'
}

// copied gives a copier's arguments without its target, and without remote paths.
func copied(c shell.Command) (args []string) {
	if c.Program == "install" && slices.ContainsFunc(c.Args, makesFolders.MatchString) {
		return nil
	}
	c.Args = withoutText(c)
	target := -1 // the last operand, unless an option names the target
	for i, a := range c.Args {
		if !strings.HasPrefix(a, "-") {
			target = i
		}
	}
	for i, a := range c.Args {
		if c.Program != "scp" && c.Program != "rsync" && (targetFlag.MatchString(a) || a == "--target-directory") {
			target = i + 1
			break
		}
		if strings.HasPrefix(a, "--target-directory=") {
			target = i
			break
		}
	}
	for i, a := range c.Args {
		// Keep the word before each argument right: scp -i KEY names a key to use.
		if c.Program == "scp" && i > 0 && scpKey.MatchString(c.Args[i-1]) {
			continue
		}
		if i != target && !isRemote(c, a) {
			args = append(args, a)
		}
	}
	return args
}

var (
	makesFolders = regexp.MustCompile(`^(-[A-Za-z]*d|--directory)$`) // install -d
	scpKey       = regexp.MustCompile(`^-[A-Za-z0-9]*i$`)
)

var targetFlag = regexp.MustCompile(`^-[A-Za-z]*t$`) // -t, -vt

// packed gives the files that tar puts in an archive, or none when it reads one. Each -C
// counts for the names after it, so it gives real paths.
func packed(args []string, s *space) (files []string) {
	creates := false
	for i, a := range args {
		short := len(a) > 0 && (i == 0 || a[0] == '-') && !strings.HasPrefix(a, "--")
		creates = creates || short && tarCreates.MatchString(a) || a == "--create" || a == "--append" || a == "--update"
	}
	if !creates {
		return nil
	}
	for i := 0; i < len(args); i++ {
		if (args[i] == "-C" || args[i] == "--directory") && i+1 < len(args) {
			i++
			s.move(args[i])
		} else if dir, ok := strings.CutPrefix(args[i], "--directory="); ok {
			s.move(dir)
		} else {
			files = append(files, s.either(args[i])...)
		}
	}
	return files
}

var tarCreates = regexp.MustCompile(`^-?[A-BD-Za-eg-z]*[cru]`) // before any f or C, which take a value

// foundKey blocks find -exec when it passes a key to a program that shows it. From a
// folder above ~/.ssh, only a -name that fits a key counts: a wide search is like grep -r.
func (g *guard) foundKey(c shell.Command, s *space) (why string) {
	keys := realpath(g.home + "/.ssh")
	in := func(dir string) bool { return inside(dir, keys) || wsl.Keys(dir) }
	for _, start := range c.Found.Starts {
		for _, dir := range s.paths(start) {
			if inside(keys, dir) && dir != keys {
				if len(c.Found.Names) == 0 {
					continue
				}
				dir = keys
			}
			if !in(dir) {
				continue
			}
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				fits := func(pattern string) bool {
					ok, _ := filepath.Match(strings.ToLower(pattern), strings.ToLower(d.Name()))
					return ok
				}
				if (len(c.Found.Names) == 0 || slices.ContainsFunc(c.Found.Names, fits)) &&
					!slices.ContainsFunc(c.Found.Without, fits) && g.privateKey(path) {
					why = keyPath(path)
					return fs.SkipAll
				}
				return nil
			})
		}
	}
	return why
}

// searchedFiles gives the files that grep and its kind open: those after the pattern, and
// the value of an option such as -f. Most options that take a value do not name a file.
func searchedFiles(program string, args []string) (files []string) {
	short := "ABCDdefm"
	if program == "rg" || program == "ag" || program == "ack" {
		short = "ABCEMTdefgjmrt"
	}
	pattern := false // -e or -f gave it, so every operand is a file
	var operands []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch {
		case a == "--":
			operands = append(operands, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(a, "--"):
			name, value, inline := strings.Cut(a[2:], "=")
			if !inline && slices.Contains(searchValues, name) && (program == "rg" || !strings.HasPrefix(name, "color")) {
				value = next()
			}
			if name == "file" || name == "ignore-file" || name == "exclude-from" {
				files = append(files, value)
			}
			pattern = pattern || name == "file" || name == "regexp" || name == "files"
		case len(a) > 1 && a[0] == '-':
			k := strings.IndexAny(a[1:], short)
			if k < 0 {
				break
			}
			flag, value := a[k+1], a[k+2:]
			if value == "" {
				value = next()
			}
			if flag == 'f' {
				files = append(files, value)
			}
			pattern = pattern || flag == 'e' || flag == 'f'
		default:
			operands = append(operands, a)
		}
	}
	if !pattern && len(operands) > 0 {
		operands = operands[1:]
	}
	return append(files, operands...)
}

// searchValues are the long options of grep and rg whose value can be the next word.
var searchValues = []string{"after-context", "before-context", "binary-files", "color", "colors", "context",
	"context-separator", "devices", "directories", "encoding", "engine", "exclude", "exclude-dir", "exclude-from", "file",
	"glob", "iglob", "ignore-file", "include", "label", "max-columns", "max-count", "max-depth", "max-filesize", "regexp",
	"replace", "sort", "sortr", "threads", "type", "type-not"}

// keyFolder reports whether a real path is ~/.ssh or a folder in it. A Windows user's .ssh counts too.
func (g *guard) keyFolder(path string) bool {
	return g.cfg.PrivateKeys && (inside(path, realpath(g.home+"/.ssh")) || wsl.Keys(path)) && isDir(path)
}

// listed reports whether a real path is one of the user's own protected paths.
func (g *guard) listed(path string) bool {
	return slices.ContainsFunc(g.cfg.Paths, func(p string) bool {
		if p == "~" || strings.HasPrefix(p, "~/") {
			p = g.home + p[1:]
		}
		return filepath.IsAbs(p) && (inside(path, filepath.Clean(p)) || inside(path, realpath(p)))
	})
}

// privateKey reports whether a path is a file in ~/.ssh, or in that of a Windows user, with a private key in it.
// It goes by the file's first line, since a key can have any name.
func (g *guard) privateKey(path string) bool {
	if !g.cfg.PrivateKeys || !inside(path, g.home+"/.ssh") && !inside(path, realpath(g.home+"/.ssh")) && !wsl.Keys(path) {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return filepath.Ext(path) != ".pub"
	}
	defer file.Close()
	head := make([]byte, 200)
	n, _ := io.ReadFull(file, head)
	return bytes.Contains(head[:n], []byte("PRIVATE KEY")) || bytes.HasPrefix(head, []byte("PuTTY-User-Key-File"))
}
