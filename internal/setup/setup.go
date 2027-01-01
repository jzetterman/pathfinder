// Package setup adds pf's hooks, instructions and skills to each harness, and takes them back.
//
// Plan, Remove, Resume and Undo each give a Job, which shows what it would do and then does it.
package setup

import (
	"cmp"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/wsl"
)

// tool is a coding agent and the files that pf adds to.
type tool struct {
	name, title string
	program     string
	folder      string // under the home folder
	folderVar   string // the variable with which the harness finds its folder elsewhere
	hooks       string // the file that makes it call the hooks, or "" for Pi, see pi.go
	extensions  string // the folder with extensions or plugins, for a harness that calls the hooks from one
	rules       string // the Markdown file that it reads in every session
	instead     string // a file that it reads in place of rules, when that one is there
}

// tools are in the order in which pf plans for them. Grok goes last, since what it needs depends on the others.
var tools = []tool{
	{"claude", "Claude Code", "claude", ".claude", "CLAUDE_CONFIG_DIR", "settings.json", "", "CLAUDE.md", ""},
	{"codex", "Codex", "codex", ".codex", "CODEX_HOME", "hooks.json", "", "AGENTS.md", "AGENTS.override.md"},
	{"pi", "Pi", "pi", ".pi/agent", "PI_CODING_AGENT_DIR", "", "extensions", "AGENTS.md", "AGENTS.override.md"},
	{"hermes", "Hermes", "hermes", ".hermes", "HERMES_HOME", "config.yaml", "plugins", "SOUL.md", ""}, // see hermes.go
	{"antigravity", "Antigravity", "agy", ".gemini/config", "", "", "plugins", "../GEMINI.md", ""},    // see antigravity.go
	{"grok", "Grok", "grok", ".grok", "GROK_HOME", "hooks/pathfinder.json", "", "AGENTS.md", ""},      // see grok.go
}

// root is the folder of the harness in its profile. An added profile has its name after that of the usual folder. For the
// default one the harness's variable counts, but in a session of another profile it names that one's folder.
func (h harness) root(home string) string {
	usual := filepath.Join(home, h.folder)
	if h.profile != "" {
		return usual + "-" + h.profile
	}
	dir := os.Getenv(h.folderVar)
	if rest, ok := strings.CutPrefix(dir, "~/"); ok && h.extensions != "" { // Pi and Hermes read the ~ themselves
		dir = filepath.Join(home, rest)
	}
	if filepath.IsAbs(dir) && !slices.ContainsFunc(h.others, func(name string) bool { return sameFolder(dir, usual+"-"+name) }) {
		return dir
	}
	return usual
}

// found reports whether this machine has the harness.
func (h harness) found(home string) bool {
	if info, err := os.Stat(h.root(home)); err == nil && info.IsDir() {
		return true
	}
	if h.name == "antigravity" { // it can run only in T3 Code, with a program that is not on PATH
		if on, _ := h.t3On(home); on || len(t3Accounts(home)) > 0 {
			return true
		}
	}
	if h.profile != "" && called(h.name, "", h.others...).found(home) { // the same program
		return true
	}
	_, err := wsl.LookPath(h.program)
	return err == nil
}

// chosen reports whether the settings name the harness, or leave it to pf and it is here.
func (h harness) chosen(home string, cfg config.Config) bool {
	return slices.Contains(cfg.Harnesses, h.name) || slices.Contains(cfg.Harnesses, config.Auto) && h.found(home)
}

// doc is one file of a harness: the one with its hooks, the one with its instructions, or the one with its settings.
type doc struct {
	harness
	block bool
	apart bool // the one with Grok's settings, see apart.go
}

// docs lists the files of these harnesses.
func docs(harnesses []harness) (all []doc) {
	for _, h := range harnesses {
		if h.hooks != "" {
			all = append(all, doc{harness: h})
		}
		if h.name == "grok" && h.profile != "" {
			all = append(all, doc{harness: h, apart: true})
		}
		all = append(all, doc{harness: h, block: true})
	}
	return all
}

func (d doc) path(home string) string {
	if d.block {
		return d.rulesPath(home)
	}
	if d.apart {
		return filepath.Join(d.root(home), grokSettings)
	}
	return filepath.Join(d.root(home), d.hooks)
}

// chosen reports whether pf adds to the file.
func (d doc) chosen(home string, cfg config.Config) bool {
	return d.harness.chosen(home, cfg) && (cfg.Instructions.Enabled || !d.block)
}

// of gives the file of the same kind that belongs to the note's harness.
func (d doc) of(note *Note) doc {
	d.harness = called(note.Harness, note.Profile, d.others...)
	return d
}

// Place is where a harness lives on this machine.
type Place struct {
	Name, Title string
	Program     string
	Folder      string
	Variable    string // it names the folder for the program, or is ""
	Found       bool   // it is on this machine
	Chosen      bool   // pf sets it up
}

// Places gives every harness that the profile of these settings can have.
func Places(home string, cfg config.Config) (all []Place) {
	for _, h := range in(cfg) {
		all = append(all, Place{h.name, h.title, h.program, h.root(home), h.folderVar, h.found(home), h.chosen(home, cfg)})
	}
	return all
}

// hookGroup and command are a harness's own format for hooks.
type hookGroup struct {
	Matcher string    `json:"matcher,omitempty"`
	Hooks   []command `json:"hooks"`
}

type command struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"` // seconds
	Status  string `json:"statusMessage,omitempty"`
}

// Program is where pf lives. The hooks name it with a ~, which every shell expands, so
// one settings file works in two home folders.
const Program = "~/.local/bin/pf"

// Ready reports why the hooks cannot use the program at Program, or nil. Other tools have a
// pf too. Many programs exit 2 on a command they do not know, and a harness reads that as
// "block", so such a pf would block every call. Go keeps the module's name in each program
// it builds, so Ready can tell without running it.
func Ready(home string) error {
	path := programPath(home)
	file, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the hooks call %s, which is not there yet", Program)
	}
	if info, err := buildinfo.ReadFile(path); err != nil || info.Main.Path != module {
		return fmt.Errorf("%s is another program. The hooks call it, and it could block every command of your agents. "+
			"Move it away first", Program)
	}
	if file.Mode()&0o111 == 0 {
		return fmt.Errorf("%s has no permission to run. Fix it with: chmod +x %s", Program, Program)
	}
	return nil
}

const module = "github.com/jzetterman/pathfinder"

// hooks are the parts that pf adds. Each is always there, and the settings switch what it
// does. So a changed setting works at once, in open sessions too.
var hooks = []struct {
	name, event, matcher string
	timeout              int // longer than the hook's own limits, so a harness never cuts it off
	status               string
}{
	{"guard", "PreToolUse", "", 10, "check the call"}, // every tool: a path or a model can be in any
	{"post-edit", "PostToolUse", "Edit|Write|NotebookEdit|apply_patch", 90, "check the edited files"},
	{"post-merge", "PostToolUse", "Bash", 300, "sync main after a merge"},
	{"turn-start", "UserPromptSubmit", "", 30, "record the files"},
	{"stop", "Stop", "", 600, "run bin/check"},
	{"session-start", "SessionStart", "", 30, "look for newer models"},
}

// does says in a few words what a part is for. The plan shows it next to a part that is new.
var does = map[string]string{
	"guard":         "blocks tool calls that break a guard rule",
	"post-edit":     "runs the repo's bin/check-file on edited files",
	"post-merge":    "can update local main after a merge",
	"turn-start":    "records the files, so stop sees what changed",
	"stop":          "runs the repo's bin/check before a turn ends",
	"session-start": "looks for newer models, and can update local main",
	block:           "working rules; to read them: pf instructions",
	extension:       "calls the hooks",
}

// explained gives what each part is for, by name. One that the user made themselves is not in it.
func explained(home string) map[string]string {
	all := maps.Clone(does)
	for _, skill := range SkillLines {
		all[skill.Name] = skill.Line
	}
	own, _ := ownSkills(ownFolders(home, ""))
	for _, name := range own {
		delete(all, name)
	}
	return all
}

// State says what a job does with a part, or why it does nothing.
type State string

const (
	Add      State = "add"
	Update   State = "update"
	TakeOut  State = "take out"
	Out      State = "out already"
	PutBack  State = "put back as it was"
	Present  State = "already there"
	Changed  State = "you changed it, so pf leaves it"
	Gone     State = "you took it out, so pf leaves it"
	Multiple State = "there more than once, so pf leaves it"
	Shared   State = "there already, since another harness reads the same file"
	Taken    State = "you have your own with this name, so pf leaves it"
	Covered  State = "Grok gets it from Claude Code"
	Yours    State = "this is your folder for your own skills, so pf leaves it"
	Odd      State = "it has files that pf cannot keep a copy of, so pf leaves it"
)

// Part is one hook in a file, the block with the instructions, a skill, an extension, or its name in a list.
type Part struct {
	Name  string
	State State
}

// File is what a job does with one file, or with the skills or extensions in one folder.
type File struct {
	Harness, Title string
	Profile        string // "" is the default one
	Path           string
	Target         string // the real file, when Path is a link or goes through one
	New            bool
	Remove         bool // pf made the file, so it goes when the hooks go
	Out            bool // the settings no longer name the harness
	Twice          bool // the harness gets these parts from another one now
	Parts          []Part
	Hint           string // what else the user should know
	Err            error  // why pf leaves the file alone
}

// id is the name of the harness in its profile, for a part such as claude-work/stop.
func (f File) id() string { return called(f.Harness, f.Profile).id() }

// empty is what stays of a file that held only parts of ours, and that pf did not make.
func empty(block bool) *string {
	text := "{}\n"
	if block {
		text = ""
	}
	return &text
}

// blank reports whether a file has nothing in it but what every such file has.
func blank(text string, block bool) bool {
	text = strings.Join(strings.Fields(text), "")
	return text == "" || !block && text == "{}"
}

// want is a part as this pf writes it.
type want struct {
	name string
	hook *Hook
}

// wants gives the parts that belong in the file. text is the block with the instructions.
func (d doc) wants(text string) (all []want) {
	if d.block {
		return []want{{block, blockHook(text)}}
	}
	if d.apart {
		return []want{{apart, apartHook()}}
	}
	if d.name == "hermes" {
		return []want{{listed, listedHook()}}
	}
	for i, hook := range hooks {
		all = append(all, want{hook.name, d.want(i)})
	}
	return all
}

func hookCommand(hook, harness string) string {
	return Program + " hook " + hook + " --agent " + harness
}

// call is the command with which the harness runs a hook. That of an added profile names it, so the hook uses its settings.
func (h harness) call(hook string) string {
	if h.profile != "" {
		return hookCommand(hook, h.name) + " --profile " + h.profile
	}
	return hookCommand(hook, h.name)
}

// want is a hook as this pf writes it: the one at place i in hooks.
func (h harness) want(i int) *Hook {
	hook := hooks[i]
	status := ""
	if h.name == "codex" { // Grok also reads Claude Code's hooks, and reports this field as an error in each session
		status = "pathfinder: " + hook.status
	}
	group, _ := json.Marshal(hookGroup{hook.matcher, []command{{"command", h.call(hook.name), hook.timeout, status}}})
	return &Hook{hook.event, group}
}

// plan works out the changes that give one file our parts. only is the one part to put
// back, or "". notes are those from the last run.
func (h doc) plan(home, only string, wants []want, notes Notes) (f File, c change) {
	f = File{Harness: h.name, Title: h.title, Profile: h.profile, Path: h.path(home)}
	before, target, exists, err := edit.Read(f.Path)
	if err == nil {
		err = valid(before, h.name, h.block, h.apart)
	}
	if err == nil {
		err = h.unmade(before)
	}
	f.Target, f.New, f.Err = target, !exists && err == nil, err
	if err != nil {
		return f, c
	}
	if h.block && h.replaced(home) {
		f.Hint = fmt.Sprintf("%s reads %s in place of this file, for as long as you have it", h.title, h.instead)
	}
	old := notes.at(home, h, f.Path, target)
	if old == nil {
		if old = (&Note{Harness: h.name, Profile: h.profile, Block: h.block, Apart: h.apart}); exists { // pf did not make this file, so it stays when the hooks go
			old.Without = empty(h.block || h.apart)
		}
	}
	after := before
	note := &Note{Harness: h.name, Profile: h.profile, Block: h.block, Apart: h.apart, Target: target, With: &after, Hooks: map[string]*Hook{}}
	maps.Copy(note.Hooks, old.Hooks)
	_, folderErr := os.Stat(filepath.Dir(target))
	var theirs []string // hooks that the user changed, and that --overwrite replaces
	for _, hook := range wants {
		want := hook.hook
		var now *Hook
		spots := find(before, hook.name)
		if len(spots) > 0 {
			now = spots[0].hook
		}
		wrote := old.Hooks[hook.name]
		state := Changed
		switch {
		case len(spots) > 1:
			state = Multiple
		case want.same(now):
			state = Present
			note.Hooks[hook.name] = now
		case only == h.id()+"/"+hook.name && now != nil:
			state = Update
		case only == h.id()+"/"+hook.name:
			state = Add
		// To take the text out, a user can delete the file. Without the folder, the harness starts anew.
		case now == nil && (wrote == nil || !exists && (!h.block || folderErr != nil) || old.Unsure):
			state = Add
		case now == nil:
			state = Gone
		case now.same(wrote):
			state = Update
		}
		if only != "" && only != h.id()+"/"+hook.name && (state == Add || state == Update) {
			continue // --overwrite does nothing else
		}
		if state == Add || state == Update {
			if after, f.Err = put(after, hook.name, want, before); f.Err != nil {
				return f, change{}
			}
			if state == Update && !now.same(wrote) && !h.apart {
				theirs = append(theirs, hook.name)
			}
			note.Hooks[hook.name] = want
			c.Parts = append(c.Parts, partChange{hook.name, now, want})
		}
		f.Parts = append(f.Parts, Part{hook.name, state})
	}
	c.Harness, c.Profile, c.Block, c.Apart, c.Path, c.Target, c.After = h.name, h.profile, h.block, h.apart, f.Path, target, &after
	if exists {
		c.Before = &before
	}
	now, err := old.now(wants, c.Before)
	if err == nil {
		note.Without = now.Without
		err = note.drop(theirs, old.Without)
	}
	if err != nil {
		f.Err = err
		return f, change{}
	}
	c.NewFolder = errors.Is(folderErr, fs.ErrNotExist)
	f.New = f.New && len(c.Parts) > 0
	if h.name == "grok" && !h.block && len(c.Parts) > 0 {
		f.Hint = grokTrust
		if h.apart {
			f.Hint = apartHint
		}
	}
	if !h.block {
		f.Hint = cmp.Or(f.Hint, h.otherProfile(home))
	}
	note.NewFolder = c.NewFolder || old.NewFolder || notes.made(filepath.Dir(target))
	if old.Hooks != nil {
		c.NoteBefore = old
	}
	if len(note.Hooks) > 0 {
		c.NoteAfter = note
	}
	return f, c
}

// takeOut works out the change that takes our parts out of a file. note is nil when pf has
// none for it. Then pf cannot know whether it made the file, so the file stays.
func (h doc) takeOut(path string, wants []want, note *Note) (f File, c change) {
	f = File{Harness: h.name, Title: h.title, Profile: h.profile, Path: path}
	before, target, exists, err := edit.Read(path)
	f.Target, f.Err = target, err
	if err != nil {
		return f, c
	}
	c = change{Harness: h.name, Profile: h.profile, Block: h.block, Apart: h.apart, Path: path, Target: target, NoteBefore: note}
	if exists {
		c.Before = &before
	}
	if note == nil {
		note = &Note{Harness: h.name, Profile: h.profile, Block: h.block, Apart: h.apart, Without: empty(h.block || h.apart)}
	}
	now, err := note.now(wants, c.Before)
	if err != nil {
		f.Err = err
		return f, change{}
	}
	for name, hook := range note.Hooks { // those that the user changed or took out, for the plan
		if now.Hooks[name] == nil {
			now.Hooks[name] = hook
		}
	}
	if f.Parts, c.After, f.Err = now.without(c.Before); f.Err != nil {
		return f, change{}
	}
	c.NewFolder = note.NewFolder
	f.Remove = exists && c.After == nil
	for _, p := range f.Parts {
		if p.State == TakeOut || p.State == PutBack {
			c.Parts = append(c.Parts, partChange{p.Name, now.Hooks[p.Name], now.was(p.Name)})
		}
	}
	return f, c
}

// show writes the files of a job for a person: what changes, and what is not as pf would have it. It only counts the
// parts that are there already. A file with nothing else goes in unchanged. The first time that it adds a part, it says
// what that is for.
// hint tells how to put back a hook that the user changed.
func show(home string, files []File, hint bool) (text, unchanged string) {
	real, err := filepath.EvalSymlinks(home) // the home folder can be a link too
	if err != nil {
		real = home
	}
	short := func(path string) string {
		for _, folder := range []string{home, real} {
			if rest, ok := strings.CutPrefix(path, folder+"/"); ok {
				return "~/" + rest
			}
		}
		return path
	}
	about := explained(home)
	var b, same strings.Builder
	for _, f := range files {
		head := f.Title + ": " + short(f.Path)
		if f.Out {
			head += " (not in your settings any more)"
		}
		if f.Twice {
			head += " (Grok gets this from Claude Code now)"
		}
		if f.New {
			head += " (new file)"
		}
		if f.Remove {
			head += " (pf made this file and deletes it)"
		}
		if f.Err == nil && short(f.Target) != short(f.Path) {
			head += fmt.Sprintf(" (the real file is %s)", short(f.Target))
		}
		if f.Err != nil {
			fmt.Fprintf(&b, "%s\n  skipped: %v\n\n", head, f.Err)
			continue
		}
		width, others := 13, 0
		for _, p := range f.Parts {
			if p.State == Present {
				others++
			} else {
				width = max(width, len(p.Name))
			}
		}
		if others == len(f.Parts) && f.Hint == "" && !f.New && !f.Remove {
			fmt.Fprintf(&same, "  %s\n", head)
			continue
		}
		fmt.Fprintln(&b, head)
		for _, p := range f.Parts {
			if p.State == Present {
				continue
			}
			line := fmt.Sprintf("  %-*s  %s", width, p.Name, p.State)
			if p.State == Add && about[p.Name] != "" {
				line += "  " + about[p.Name]
				delete(about, p.Name)
			}
			fmt.Fprintln(&b, line)
			if hint && !f.Out && !f.Twice && (p.State == Changed || p.State == Gone) {
				fmt.Fprintf(&b, "  %-*s  (pf apply --overwrite %s/%s puts pf's back)\n", width, "", f.id(), p.Name)
			}
		}
		switch {
		case len(f.Parts) == 0:
		case others == len(f.Parts):
			b.WriteString("  nothing changes\n")
		case others == 1:
			b.WriteString("  1 other stays as it is\n")
		case others > 1:
			fmt.Fprintf(&b, "  %d others stay as they are\n", others)
		}
		if f.Hint != "" {
			fmt.Fprintf(&b, "  note: %s\n", f.Hint)
		}
		b.WriteString("\n")
	}
	if same.Len() > 0 {
		unchanged = fmt.Sprintf("No change:\n%s\n", &same)
	}
	return b.String(), unchanged
}
