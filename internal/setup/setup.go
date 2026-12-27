// Package setup adds pf's hooks to each harness, and takes them back.
//
// Plan, Resume and Undo each give a Job, which shows what it would do and then does it.
package setup

import (
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jzetterman/pathfinder/internal/edit"
)

// harness is a coding agent and the JSON file that holds its hooks.
type harness struct {
	name, title string
	program     string
	folder      string // under the home folder
	folderVar   string // the variable with which the harness finds its folder elsewhere
	file        string
	after       string // what is left for the user to do
}

var harnesses = []harness{
	{"claude", "Claude Code", "claude", ".claude", "CLAUDE_CONFIG_DIR", "settings.json", ""},
	{"codex", "Codex", "codex", ".codex", "CODEX_HOME", "hooks.json",
		"Codex runs a new hook only after you approve it: open Codex and type /hooks."},
}

func (h harness) root(home string) string {
	if dir := os.Getenv(h.folderVar); filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(home, h.folder)
}

// found reports whether this machine has the harness.
func (h harness) found(home string) bool {
	if info, err := os.Stat(h.root(home)); err == nil && info.IsDir() {
		return true
	}
	_, err := exec.LookPath(h.program)
	return err == nil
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
	Status  string `json:"statusMessage"`
}

// Program is where pf lives. The hooks name it with a ~, which every shell expands, so
// one settings file works in two home folders.
const Program = "~/.local/bin/pf"

// Ready reports why the hooks cannot use the program at Program, or nil. Other tools have a
// pf too. Many programs exit 2 on a command they do not know, and a harness reads that as
// "block", so such a pf would block every call. Go keeps the module's name in each program
// it builds, so Ready can tell without running it.
func Ready(home string) error {
	path := filepath.Join(home, strings.TrimPrefix(Program, "~/"))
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
}

// State says what a job does with a part, or why it does nothing.
type State string

const (
	Add      State = "add"
	Update   State = "update"
	TakeOut  State = "take out"
	PutBack  State = "put back as it was"
	Present  State = "already there"
	Changed  State = "you changed it, so pf leaves it"
	Gone     State = "you took it out, so pf leaves it"
	Multiple State = "there more than once, so pf leaves it"
)

// Part is one hook in a file.
type Part struct {
	Name  string
	State State
}

// File is what a job does with one file.
type File struct {
	Harness, Title string
	Path           string
	Target         string // the real file, when Path is a link or goes through one
	New            bool
	Remove         bool // the run made the file, so its rollback deletes it
	Parts          []Part
	Err            error  // why pf leaves the file alone
	Next           string // what is left for the user to do
}

// Installed is what pf has put in each file, by the file's path and the hook's name.
type Installed map[string]map[string]*Hook

// plan works out the changes to one harness's file. only is the one part to put back, or "".
func (h harness) plan(home, only string, has map[string]*Hook) (f File, c change) {
	f = File{Harness: h.name, Title: h.title, Path: filepath.Join(h.root(home), h.file)}
	before, target, exists, err := edit.Read(f.Path)
	if err == nil {
		err = valid(before)
	}
	f.Target, f.New, f.Err = target, !exists && err == nil, err
	if err != nil {
		return f, c
	}
	after := before
	c.found = map[string]*Hook{}
	for _, hook := range hooks {
		group, _ := json.Marshal(hookGroup{hook.matcher, []command{{"command",
			Program + " hook " + hook.name + " --agent " + h.name, hook.timeout, "pathfinder: " + hook.status}}})
		want := &Hook{hook.event, group}
		var now *Hook
		spots := find(before, hook.name)
		if len(spots) > 0 {
			now = spots[0].hook
		}
		wrote := has[hook.name]
		state := Changed
		switch {
		case len(spots) > 1:
			state = Multiple
		case want.same(now):
			state = Present
			c.found[hook.name] = now
		case only == h.name+"/"+hook.name && now != nil:
			state = Update
		case only == h.name+"/"+hook.name:
			state = Add
		case now == nil && (wrote == nil || !exists):
			state = Add
		case now == nil:
			state = Gone
		case now.same(wrote):
			state = Update
		}
		if only != "" && only != h.name+"/"+hook.name && (state == Add || state == Update) {
			continue // --overwrite does nothing else
		}
		if state == Add || state == Update {
			if after, f.Err = put(after, hook.name, want, before); f.Err != nil {
				return f, change{}
			}
			c.Parts = append(c.Parts, partChange{hook.name, now, want})
			f.Next = h.after
		}
		f.Parts = append(f.Parts, Part{hook.name, state})
	}
	c.Harness, c.Path, c.Target, c.After = h.name, f.Path, f.Target, &after
	if exists {
		c.Before = &before
	}
	if _, err := os.Stat(filepath.Dir(f.Target)); errors.Is(err, fs.ErrNotExist) {
		c.NewFolder = true
	}
	return f, c
}

// show writes the files of a job for a person.
// hint tells how to put back a hook that the user changed.
func show(home string, files []File, hint bool) string {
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
	var b strings.Builder
	for _, f := range files {
		fmt.Fprintf(&b, "%s: %s", f.Title, short(f.Path))
		if f.New {
			b.WriteString(" (new file)")
		}
		if f.Remove {
			b.WriteString(" (pf made this file and deletes it)")
		}
		if f.Err == nil && short(f.Target) != short(f.Path) {
			fmt.Fprintf(&b, " (the real file is %s)", short(f.Target))
		}
		b.WriteString("\n")
		if f.Err != nil {
			fmt.Fprintf(&b, "  skipped: %v\n\n", f.Err)
			continue
		}
		for _, p := range f.Parts {
			fmt.Fprintf(&b, "  %-10s  %s\n", p.Name, p.State)
			if hint && (p.State == Changed || p.State == Gone) {
				fmt.Fprintf(&b, "  %-10s  (pf apply --overwrite %s/%s puts pf's back)\n", "", f.Harness, p.Name)
			}
		}
		if f.Next != "" {
			fmt.Fprintf(&b, "  %s\n", f.Next)
		}
		b.WriteString("\n")
	}
	return b.String()
}
