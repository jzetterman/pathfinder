// Package shell reads a shell command line and lists the simple commands it can run:
// those in pipelines, substitutions, functions and loops, and those behind `sh -c`,
// `sh <<EOF`, `find -exec`, eval and wrappers such as env, timeout, sudo, `op run` and
// `mise exec`.
//
// It does not run or expand anything, so it answers "could this run X", not "will it".
package shell

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

const (
	// maxSource is the longest text to parse. Linux allows 128 KiB for one argument, so
	// a longer `sh -c` cannot run. The limit also keeps the parser's recursion far from
	// a stack overflow, which Go cannot recover from.
	maxSource = 256 << 10
	maxDepth  = 8   // scripts inside scripts
	maxWords  = 256 // words one brace expansion may add
)

// Hidden stands in a word for a command or process substitution, whose result is not known.
const Hidden = "$(...)"

// Var is an assignment, as in NAME=value cmd, env NAME=value cmd or export NAME=value.
type Var struct{ Name, Value string }

// Command is one simple command with its wrappers taken off.
type Command struct {
	Program string    // base name; "" when only assignments, redirections or a lookup are left
	Path    string    // the program as written
	Args    []string  // the program's arguments
	Script  string    // the argument that Parse read as a script, as in sh -c SCRIPT
	Words   []string  // every word as written, wrappers and assignments included
	Files   []string  // redirection targets
	Writes  []string  // those that > replaces
	Found   Found     // for a command of find -exec: what find passes to it
	Texts   []string  // here-documents and here-strings it reads, or that a substitution in its words reads
	Vars    []Var     // assignments this command makes
	Unset   []string  // variables that env -u takes from it
	Cleared bool      // env -i, sudo, pkexec or mise's --deny-env gives it a new environment
	Dirs    []string  // directories env -C, sudo -D and mise -C move it to, in order
	Root    []string  // the tools it takes root with, such as sudo
	Via     []string  // the wrappers in front of the program, such as env, sudo and op
	Before  []Command // each `op run` and `mise exec` in front of the program, with its path and folders, and the options of op
}

// Found is where find looks, and the names it takes and leaves out. A -name * is no name.
type Found struct{ Starts, Names, Without []string }

// Script is everything Parse found.
type Script struct {
	Commands []Command
	Bound    map[string][]string // values the script gives each variable
}

// Parse lists the commands in src. Text that no shell can parse gives the commands
// before the error, and those on any line that parses alone.
func Parse(src string) *Script {
	s := &Script{Bound: map[string][]string{}}
	s.parse(src, Command{}, 0)
	return s
}

func (s *Script) parse(src string, outer Command, depth int) {
	if len(src) > maxSource || depth > maxDepth {
		return
	}
	var partial []*syntax.Stmt
	for _, lang := range []syntax.LangVariant{syntax.LangBash, syntax.LangZsh} {
		stmts, err := statements(src, lang)
		if err == nil {
			s.walk(stmts, outer, depth)
			return
		}
		partial = append(partial, stmts...)
	}
	s.walk(partial, outer, depth)
	for line := range strings.Lines(src) {
		if stmts, err := statements(line, syntax.LangBash); err == nil {
			s.walk(stmts, outer, depth)
		}
	}
}

func statements(src string, lang syntax.LangVariant) (stmts []*syntax.Stmt, err error) {
	for stmt, err := range syntax.NewParser(syntax.Variant(lang)).StmtsSeq(strings.NewReader(src)) {
		if err != nil {
			return stmts, err
		}
		stmts = append(stmts, stmt)
	}
	return stmts, nil
}

func (s *Script) walk(stmts []*syntax.Stmt, outer Command, depth int) {
	for _, stmt := range stmts {
		syntax.Walk(stmt, func(node syntax.Node) bool {
			switch n := node.(type) {
			case *syntax.Stmt:
				s.statement(n, outer, depth)
			case *syntax.WordIter:
				if n.Name != nil {
					for _, w := range words(n.Items) {
						s.bind(n.Name.Value, w.text)
					}
				}
			case *syntax.DblQuoted:
				s.quotedDefaults(n, outer, depth)
			}
			return true
		})
	}
}

// quotedDefaults parses the text between single quotes in "${x:-'...'}". Inside double
// quotes those are plain characters, so a substitution between them runs. The parser
// reads them as quotes.
func (s *Script) quotedDefaults(d *syntax.DblQuoted, outer Command, depth int) {
	for _, p := range d.Parts {
		param, ok := p.(*syntax.ParamExp)
		if !ok || param.Exp == nil || param.Exp.Word == nil {
			continue
		}
		for _, q := range param.Exp.Word.Parts {
			if q, ok := q.(*syntax.SglQuoted); ok && !q.Dollar && strings.ContainsAny(q.Value, "$`") {
				s.parse(": \""+q.Value+"\"", outer, depth+1)
			}
		}
	}
}

func (s *Script) bind(name, value string) { s.Bound[name] = append(s.Bound[name], value) }

// statement records the simple command of one statement, and its redirections. Walk
// reaches the statements inside it on its own.
func (s *Script) statement(stmt *syntax.Stmt, outer Command, depth int) {
	c := Command{
		Unset: slices.Clone(outer.Unset), Cleared: outer.Cleared,
		Dirs: slices.Clone(outer.Dirs), Root: slices.Clone(outer.Root),
		Found: outer.Found,
	}
	syntax.Walk(stmt, func(node syntax.Node) bool {
		if r, ok := node.(*syntax.Redirect); ok && r.Hdoc != nil {
			c.Texts = append(c.Texts, text(r.Hdoc))
		} else if ok && r.Op == syntax.WordHdoc {
			c.Texts = append(c.Texts, text(r.Word))
		}
		return true
	})
	var input []string // here-documents and here-strings
	for _, r := range stmt.Redirs {
		switch {
		case r.Hdoc != nil:
			input = append(input, heredoc(r))
		case r.Op == syntax.WordHdoc:
			input = append(input, text(r.Word))
		case r.Word != nil && r.Op != syntax.DplIn && r.Op != syntax.DplOut:
			c.Files = append(c.Files, text(r.Word))
			if r.Op != syntax.RdrIn && r.Op != syntax.RdrInOut && r.Op != syntax.AppOut && r.Op != syntax.AppAll {
				c.Writes = append(c.Writes, text(r.Word))
			}
		}
	}
	var args []word
	switch cmd := stmt.Cmd.(type) {
	case *syntax.CallExpr:
		s.assign(&c, cmd.Assigns)
		args = words(cmd.Args)
	case *syntax.DeclClause:
		s.assign(&c, cmd.Assigns)
		args = []word{{text: cmd.Variant.Value}}
		for _, a := range cmd.Args {
			args = append(args, word{text: assignText(a)})
			if !a.Naked && a.Name != nil {
				v := Var{a.Name.Value, text(a.Value)}
				c.Vars = append(c.Vars, v)
				s.bind(v.Name, v.Value)
			}
		}
	}
	for _, w := range args {
		c.Words = append(c.Words, w.text)
	}
	if len(c.Words) == 0 && len(c.Files) == 0 {
		return
	}
	s.unwrap(&c, args, depth)
	if slices.Contains(shells, c.Program) && readsInput(c.Args) {
		for _, script := range input {
			s.parse(script, c, depth+1)
		}
	}
	s.Commands = append(s.Commands, c)
}

// heredoc is a here-document as a program reads it. A quoted delimiter keeps every
// character as written.
func heredoc(r *syntax.Redirect) string {
	for _, p := range r.Word.Parts {
		if l, ok := p.(*syntax.Lit); ok && !strings.Contains(l.Value, "\\") {
			continue
		}
		var b strings.Builder
		for _, p := range r.Hdoc.Parts {
			if l, ok := p.(*syntax.Lit); ok {
				b.WriteString(l.Value)
			}
		}
		return b.String()
	}
	return text(r.Hdoc)
}

func (s *Script) assign(c *Command, assigns []*syntax.Assign) {
	for _, a := range assigns {
		if a.Name == nil {
			continue
		}
		v := Var{a.Name.Value, text(a.Value)}
		c.Vars = append(c.Vars, v)
		c.Words = append(c.Words, assignText(a))
		s.bind(v.Name, v.Value)
	}
}

func assignText(a *syntax.Assign) string {
	switch {
	case a.Name == nil:
		return text(a.Value)
	case a.Naked:
		return a.Name.Value
	case a.Append:
		return a.Name.Value + "+=" + text(a.Value)
	}
	return a.Name.Value + "=" + text(a.Value)
}

// word is a word's text, and whether it can expand to nothing, so that the next word
// is the program: $(true) sudo ls. For a program named by a variable or a lookup, it has
// the variable or the likely name: $SSH, ${SSH:-ssh}, $(command -v ssh).
type word struct {
	text     string
	vanish   bool
	variable string
	likely   string
}

// words gives the text of each word after brace expansion: {,}sudo is two words.
func words(in []*syntax.Word) (out []word) {
	for _, w := range in {
		parts := []*syntax.Word{w}
		if syntax.SplitBraces(w) {
			parts = nil
			for e, err := range expand.BracesSeq(nil, w) {
				if err != nil || len(parts) == maxWords {
					break
				}
				parts = append(parts, e)
			}
		}
		for _, p := range parts {
			t := text(p)
			// An unquoted {,}sudo gives an empty first word, which the shell drops.
			if t == "" && len(parts) > 1 {
				continue
			}
			variable, likely := standsFor(p)
			out = append(out, word{t, vanishes(p), variable, likely})
		}
	}
	return out
}

// standsFor reads a word that is only a variable or a lookup. See word.
func standsFor(w *syntax.Word) (variable, likely string) {
	parts := w.Parts
	if len(parts) == 1 {
		if q, ok := parts[0].(*syntax.DblQuoted); ok {
			parts = q.Parts
		}
	}
	if len(parts) != 1 {
		return "", ""
	}
	switch p := parts[0].(type) {
	case *syntax.ParamExp:
		if p.Param != nil {
			variable = p.Param.Value
		}
		if p.Exp != nil && (p.Exp.Op == syntax.DefaultUnset || p.Exp.Op == syntax.DefaultUnsetOrNull) {
			likely = text(p.Exp.Word)
		}
	case *syntax.CmdSubst:
		if len(p.Stmts) == 1 {
			if c, ok := p.Stmts[0].Cmd.(*syntax.CallExpr); ok && len(c.Args) > 1 {
				if name := text(c.Args[0]); name == "which" || name == "command" {
					likely = text(c.Args[len(c.Args)-1])
				}
			}
		}
	}
	return variable, likely
}

func vanishes(w *syntax.Word) bool {
	for _, p := range w.Parts {
		switch p.(type) {
		case *syntax.CmdSubst, *syntax.ParamExp:
		default:
			return false
		}
	}
	return len(w.Parts) > 0
}

// text is a word without its quotes. Variables stay as written ($X), and a command
// substitution becomes Hidden.
func text(w *syntax.Word) string {
	if w == nil {
		return ""
	}
	var b strings.Builder
	for _, p := range w.Parts {
		part(&b, p, false)
	}
	return b.String()
}

func part(b *strings.Builder, p syntax.WordPart, quoted bool) {
	switch p := p.(type) {
	case *syntax.Lit:
		unescape(b, p.Value, quoted)
	case *syntax.SglQuoted:
		if v, err := expand.Literal(nil, &syntax.Word{Parts: []syntax.WordPart{p}}); p.Dollar && err == nil {
			b.WriteString(v)
		} else {
			b.WriteString(p.Value)
		}
	case *syntax.DblQuoted:
		for _, q := range p.Parts {
			part(b, q, true)
		}
	case *syntax.CmdSubst, *syntax.ProcSubst: // Walk reaches the commands inside
		b.WriteString(Hidden)
	default:
		_ = syntax.NewPrinter().Print(b, &syntax.Word{Parts: []syntax.WordPart{p}})
	}
}

// unescape writes a literal without its backslashes. Inside double quotes a backslash
// counts only before $, `, " and itself.
func unescape(b *strings.Builder, s string, quoted bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (!quoted || strings.IndexByte("$`\"\\", s[i+1]) >= 0) {
			i++
		}
		b.WriteByte(s[i])
	}
}

// wrapper describes a program that runs the command in its arguments.
type wrapper struct {
	short    string   // short options that take a value
	long     []string // long options that take a value, which can be the next word
	operands int      // words before the command, such as timeout's duration
	root     bool     // it runs the command as another user, with a new environment
	vars     bool     // NAME=value words may come before the command
}

var wrappers = map[string]wrapper{
	"builtin":    {},
	"caffeinate": {short: "tw"},
	"command":    {},
	"exec":       {short: "a"},
	"repeat":     {operands: 1}, // zsh
	"ionice":     {short: "cnpPu"},
	"nice":       {short: "n", long: []string{"adjustment"}},
	"nocorrect":  {}, // zsh
	"noglob":     {}, // zsh
	"nohup":      {},
	"setsid":     {},
	"ssh-agent":  {short: "aEOPt"},
	"stdbuf":     {short: "ioe", long: []string{"input", "output", "error"}},
	"time":       {short: "fo", long: []string{"format", "output"}},
	"timeout":    {short: "ks", long: []string{"kill-after", "signal"}, operands: 1},
	"xargs": {short: "adEIJLnPRSs", long: []string{"arg-file", "delimiter", "max-lines",
		"max-args", "max-procs", "max-chars", "process-slot-var"}},

	"doas":   {short: "Cu", root: true},
	"pkexec": {short: "u", long: []string{"user"}, root: true},
	"run0": {short: "ugD", root: true, long: []string{"user", "group", "chdir", "nice", "setenv",
		"slice", "description", "unit", "property", "machine", "background"}},
	"sudo": {short: "CDghpRrTtUu", root: true, vars: true, long: []string{"chdir", "chroot",
		"close-from", "command-timeout", "group", "host", "other-user", "prompt", "role", "type", "user"}},
	"systemd-run": {short: "EHMpu", root: true, long: []string{"description", "gid", "host",
		"machine", "nice", "property", "service-type", "setenv", "slice", "uid", "unit",
		"working-directory", "on-active", "on-boot", "on-calendar"}},
}

var (
	shells    = []string{"sh", "bash", "zsh", "dash", "ksh", "fish"}
	assigning = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\+?=`)
)

// unwrap finds the program behind assignments and wrappers, and parses the script that
// a shell, eval, su or `env -S` runs.
func (s *Script) unwrap(c *Command, args []word, depth int) {
	i := 0
	vars := false // after env or sudo, NAME=value is an assignment
	for i < len(args) {
		w := args[i]
		if values := s.Bound[w.variable]; w.variable != "" && len(values) > 0 {
			w.likely = values[len(values)-1]
		}
		if w.likely != "" && !strings.ContainsAny(w.likely, " $`") {
			w = word{text: w.likely}
		}
		if w.vanish && i+1 < len(args) && strings.HasPrefix(args[i+1].text, "-") {
			c.Args = texts(args[i+1:]) // an option follows, so this is a program with an unknown name
			break
		}
		if w.vanish {
			i++
			continue
		}
		if m := assigning.FindStringSubmatch(w.text); vars && m != nil {
			value := w.text[len(m[0]):]
			c.Vars = append(c.Vars, Var{m[1], value})
			s.bind(m[1], value)
			i++
			continue
		}
		name := programName(w.text)
		if name == "env" {
			c.Via = append(c.Via, name)
			var script string
			i, script = env(c, args, i+1)
			vars = true
			if script != "" {
				s.parse("env "+script+" "+join(args[min(i, len(args)):]), *c, depth+1)
				return
			}
			continue
		}
		if name == "su" {
			c.Program, c.Args = name, texts(args[i+1:])
			c.Root, c.Via, c.Cleared = append(c.Root, name), append(c.Via, name), true
			c.Path, c.Script = w.text, suScript(c.Args)
			s.parse(c.Script, *c, depth+1)
			return
		}
		if n := opRun(name, args[i+1:]); n > 0 {
			c.Via = append(c.Via, name)
			c.Before = append(c.Before, Command{Program: name, Path: w.text, Args: texts(args[i+1 : i+1+n]), Dirs: slices.Clone(c.Dirs)})
			vars = false
			i += 1 + n
			continue
		}
		if name == "mise" {
			before := Command{Program: name, Path: w.text, Dirs: slices.Clone(c.Dirs)}
			if n, script := miseExec(c, args[i+1:]); n > 0 {
				c.Via, c.Before = append(c.Via, name), append(c.Before, before)
				if script != "" {
					s.parse(script, *c, depth+1)
					return
				}
				vars = false
				i += 1 + n
				continue
			}
		}
		wrap, ok := wrappers[name]
		if !ok {
			c.Program, c.Path, c.Args = name, w.text, texts(args[i+1:])
			break
		}
		c.Via = append(c.Via, name)
		vars = wrap.vars
		start := i + 1
		i = wrap.skip(c, args, start)
		has := func(letters string) bool {
			return slices.ContainsFunc(args[start:i], func(a word) bool {
				if len(a.text) < 2 || a.text[0] != '-' || a.text[1] == '-' {
					return false
				}
				flags := a.text
				if at := strings.IndexAny(flags, wrap.short); at >= 0 {
					flags = flags[:at] // the rest is that option's value
				}
				return strings.ContainsAny(flags, letters)
			})
		}
		switch {
		case name == "command" && has("vV"):
			return // a lookup, not a launch
		case name == "exec" && has("c"):
			c.Cleared = true
		case name == "sudo" && (has("e") || slices.Contains(texts(args[start:i]), "--edit")):
			c.Root, c.Cleared = append(c.Root, name), true
			c.Program, c.Args = "sudoedit", texts(args[i:])
			return
		}
		if wrap.root && !(name == "systemd-run" && slices.Contains(texts(args[start:i]), "--user")) {
			c.Root, c.Cleared = append(c.Root, name), true
		}
	}
	switch {
	case slices.Contains(shells, c.Program):
		if script, ok := shellScript(c.Args); ok {
			c.Script = script
			_, _, at := shellOptions(c.Args)
			for i, value := range c.Args[min(at+2, len(c.Args)):] { // after the script and $0
				s.bind(strconv.Itoa(i+1), value)
				s.bind("@", value)
				s.bind("*", value)
			}
			s.parse(script, *c, depth+1)
		}
	case c.Program == "eval":
		rest := c.Args
		if len(rest) > 0 && rest[0] == "--" {
			rest = rest[1:]
		}
		s.parse(strings.Join(rest, " "), *c, depth+1)
	case c.Program == "find":
		inner := *c
		var commands []string
		commands, inner.Found = findCommands(c.Args)
		for _, command := range commands {
			s.parse(command, inner, depth+1)
		}
	}
}

// opOptions are the options of 1Password's op, before and after its `run`.
var opOptions = wrapper{long: []string{"account", "config", "encoding", "env-file", "environment", "format", "inject-file", "session"}}

// opRun gives the number of words in front of the command that `op run` or `op plugin run` starts, or 0 when op does
// something else. A program with a name such as op-work is a wrapper of op, for one of several accounts.
func opRun(name string, args []word) int {
	if name != "op" && !strings.HasPrefix(name, "op-") {
		return 0
	}
	i := opOptions.skip(&Command{}, args, 0)
	if i < len(args) && args[i].text == "plugin" {
		i = opOptions.skip(&Command{}, args, i+1)
	}
	if i == len(args) || args[i].text != "run" {
		return 0
	}
	return opOptions.skip(&Command{}, args, i+1)
}

// The options of mise and of `mise exec` that take a value, also those that its help does not show. In front of the
// subcommand, -c is another option, without a value.
var (
	miseLong = []string{"allow-connect-port", "allow-env", "allow-net", "allow-read", "allow-unix", "allow-write", "cd",
		"command", "env", "jobs", "log-level", "output", "profile", "secrets", "shell", "tool"}
	miseShort, miseExecShort = "CEPjst", "CEPcj"
)

// miseExec gives the number of words in front of the command that `mise exec` or `mise x` starts after --, or 0 when
// mise does something else. With -c, script is what it runs instead. It tells c the folder and the environment.
func miseExec(c *Command, args []word) (n int, script string) {
	exec, cleared, dir := false, false, ""
	for n < len(args) {
		arg := args[n].text
		if arg == "--" && exec {
			n++
			break
		}
		if len(arg) < 2 || arg[0] != '-' { // the subcommand, and after it the tools, such as node@24
			if !exec && arg != "exec" && arg != "x" {
				return 0, ""
			}
			exec = true
			n++
			continue
		}
		if arg == "--" {
			return 0, ""
		}
		n++
		name, value, inline := strings.Cut(arg[2:], "=")
		takes := slices.Contains(miseLong, name)
		if arg[1] != '-' {
			short := miseShort
			if exec {
				short = miseExecShort
			}
			at := strings.IndexAny(arg, short)
			if at < 0 {
				continue
			}
			name, takes = arg[at:at+1], true
			value, inline = strings.TrimPrefix(arg[at+1:], "="), at+1 < len(arg)
		}
		if takes && !inline && n < len(args) {
			value = args[n].text
			n++
		}
		switch name {
		case "C", "cd":
			dir = value // the last one counts
		case "c", "command":
			script = value
		case "allow-env", "deny-all", "deny-env":
			cleared = true
		}
	}
	if !exec {
		return 0, ""
	}
	if dir != "" {
		c.Dirs = append(c.Dirs, dir)
	}
	c.Cleared = c.Cleared || cleared
	return n, script
}

// findCommands gives the commands that find runs with -exec and its kind, the folders it
// starts in, and its names.
func findCommands(args []string) (out []string, found Found) {
	for len(args) > 0 && slices.Contains([]string{"-H", "-L", "-P"}, args[0]) {
		args = args[1:]
	}
	for _, a := range args {
		if strings.HasPrefix(a, "-") || a == "(" || a == "!" {
			break
		}
		found.Starts = append(found.Starts, a)
	}
	if len(found.Starts) == 0 {
		found.Starts = []string{"."}
	}
	for i, a := range args {
		if a != "-name" && a != "-iname" || i+1 == len(args) || args[i+1] == "*" {
			continue
		}
		if i > 0 && (args[i-1] == "!" || args[i-1] == "-not") {
			found.Without = append(found.Without, args[i+1])
		} else {
			found.Names = append(found.Names, args[i+1])
		}
	}
	for i := 0; i < len(args); i++ {
		if !slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, args[i]) {
			continue
		}
		var command []word
		for i++; i < len(args) && args[i] != ";" && (args[i] != "+" || args[i-1] != "{}"); i++ {
			command = append(command, word{text: args[i]})
		}
		out = append(out, join(command))
	}
	return out, found
}

// programName is the base name of a program. Under WSL, git.exe is Windows' git.
func programName(word string) string {
	name := filepath.Base(strings.ReplaceAll(word, Hidden, ""))
	if strings.HasSuffix(strings.ToLower(name), ".exe") {
		name = strings.ToLower(name[:len(name)-4])
	}
	return name
}

// skip returns the index after the wrapper's options and operands.
func (w wrapper) skip(c *Command, args []word, i int) int {
	for i < len(args) {
		arg := args[i].text
		if arg == "--" {
			i++
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			break
		}
		i++
		if name, value, inline := strings.Cut(arg[2:], "="); strings.HasPrefix(arg, "--") {
			if !inline && slices.Contains(w.long, name) && i < len(args) {
				value = args[i].text
				i++
			}
			if name == "chdir" || name == "working-directory" {
				c.Dirs = append(c.Dirs, value)
			}
			continue
		}
		if at := strings.IndexAny(arg[1:], w.short); at >= 0 && w.short != "" {
			value := arg[at+2:]
			if value == "" && i < len(args) {
				value = args[i].text
				i++
			}
			if arg[at+1] == 'D' && w.root {
				c.Dirs = append(c.Dirs, value)
			}
		}
	}
	return min(i+w.operands, len(args))
}

// env reads env's options from args[i]. It returns the index after them, and the
// command line of -S, which env splits as a shell would.
func env(c *Command, args []word, i int) (int, string) {
	// value is what an option holds: the rest of its word, or the next word.
	next := func(inline string, has bool) string {
		if !has && i < len(args) {
			i++
			return args[i-1].text
		}
		return inline
	}
	for i < len(args) {
		arg := args[i].text
		switch {
		case arg == "--":
			return i + 1, ""
		case arg == "-":
			i++
			c.Cleared = true
		case strings.HasPrefix(arg, "--"):
			i++
			name, inline, has := strings.Cut(arg[2:], "=")
			is := func(option string) bool { return name != "" && strings.HasPrefix(option, name) }
			switch { // GNU takes any prefix that names one option
			case is("split-string"):
				return i, next(inline, has)
			case is("unset"):
				c.Unset = append(c.Unset, next(inline, has))
			case is("chdir"):
				c.Dirs = append(c.Dirs, next(inline, has))
			case is("argv0"):
				next(inline, has)
			case is("ignore-environment"):
				c.Cleared = true
			}
		case strings.HasPrefix(arg, "-"):
			i++
		cluster:
			for k := 1; k < len(arg); k++ {
				rest := arg[k+1:]
				switch arg[k] {
				case 'i':
					c.Cleared = true
				case 'S':
					// i already points past the word when the value is inline.
					value := next(rest, rest != "")
					return i, value
				case 'u':
					c.Unset = append(c.Unset, next(rest, rest != ""))
					break cluster
				case 'C':
					c.Dirs = append(c.Dirs, next(rest, rest != ""))
					break cluster
				case 'a', 'P':
					next(rest, rest != "")
					break cluster
				}
			}
		default:
			return i, ""
		}
	}
	return i, ""
}

// shellScript is the script a shell runs with -c.
func shellScript(args []string) (string, bool) {
	command, _, i := shellOptions(args)
	if !command || i >= len(args) {
		return "", false
	}
	return args[i], true
}

// readsInput reports whether a shell reads its script from standard input.
func readsInput(args []string) bool {
	command, stdin, i := shellOptions(args)
	return !command && (stdin || i >= len(args))
}

// shellOptions reads options as bash, sh and zsh do: -c and -s are flags anywhere in a
// cluster, and each o or O takes the next word. next is the index after the options.
func shellOptions(args []string) (command, stdin bool, next int) {
	i := 0
	for i < len(args) {
		arg := args[i]
		if arg == "--" || arg == "-" {
			i++
			break
		}
		if arg == "--rcfile" || arg == "--init-file" {
			i += 2
		} else if strings.HasPrefix(arg, "--") {
			i++
		} else if len(arg) > 1 && (arg[0] == '-' || arg[0] == '+') {
			command = command || arg[0] == '-' && strings.Contains(arg, "c")
			stdin = stdin || arg[0] == '-' && strings.Contains(arg, "s")
			i += 1 + strings.Count(arg, "o") + strings.Count(arg, "O")
		} else {
			break
		}
	}
	return command, stdin, i
}

// suScript is the command of `su [USER] -c COMMAND`.
func suScript(args []string) string {
	for i, arg := range args {
		if value, ok := strings.CutPrefix(arg, "--command="); ok {
			return value
		}
		short := len(arg) > 1 && arg[0] == '-' && arg[1] != '-' && strings.HasSuffix(arg, "c") // -c, -lc
		if (short || arg == "--command") && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func texts(in []word) []string {
	out := make([]string, len(in))
	for i, w := range in {
		out[i] = w.text
	}
	return out
}

// join quotes words for another parse.
func join(in []word) string {
	out := make([]string, 0, len(in))
	for _, w := range in {
		if q, err := syntax.Quote(w.text, syntax.LangBash); err == nil {
			out = append(out, q)
		}
	}
	return strings.Join(out, " ")
}
