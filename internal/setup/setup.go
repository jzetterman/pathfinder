// Package setup works out what pf would add to each harness. It writes nothing.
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
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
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

// group and command are a harness's own format for hooks.
type group struct {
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

// ours finds the name in a command that runs one of our hooks, wherever pf is.
var ours = regexp.MustCompile(`(?:^|[\s/])pf["']?\s+hook\s+([a-z-]+)`)

// State says what pf would do with a part.
type State string

const (
	Add     State = "add"
	Present State = "already there"
	Changed State = "changed, so pf leaves it"
)

// Part is one thing that pf owns in a file.
type Part struct {
	Name  string
	State State
}

// File is the plan for one file.
type File struct {
	Title  string // the harness
	Path   string
	Target string // the real file, when Path is a link or goes through one
	New    bool
	Before string
	After  string
	Parts  []Part
	Err    error  // why pf leaves the file alone
	Next   string // what is left for the user to do
}

// Changes reports whether the plan writes the file.
func (f File) Changes() bool { return f.Err == nil && f.After != f.Before }

// Plan works out each file for the harnesses in the settings.
func Plan(home string, cfg config.Config) (files []File) {
	for _, h := range harnesses {
		if slices.Contains(cfg.Harnesses, h.name) || slices.Contains(cfg.Harnesses, config.Auto) && h.found(home) {
			files = append(files, h.plan(home))
		}
	}
	return files
}

func (h harness) plan(home string) File {
	f := File{Title: h.title, Path: filepath.Join(h.root(home), h.file)}
	var exists bool
	f.Before, f.Target, exists, f.Err = edit.Read(f.Path)
	f.New = !exists && f.Err == nil
	if f.Err != nil {
		return f
	}
	f.After = f.Before
	for _, hook := range hooks {
		want := group{hook.matcher, []command{{"command", Program + " hook " + hook.name + " --agent " + h.name,
			hook.timeout, "pathfinder: " + hook.status}}}
		state := look(f.Before, hook.event, hook.name, want)
		if state == Add {
			f.After, f.Err = edit.AppendJSON(f.After, []string{"hooks", hook.event}, want)
			if f.Err != nil {
				f.After, f.Parts = f.Before, nil
				return f
			}
			f.Next = h.after
		}
		f.Parts = append(f.Parts, Part{hook.name, state})
	}
	return f
}

// look finds our hook called name in the text of a file.
func look(text, event, name string, want group) State {
	var file struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	_ = json.Unmarshal([]byte(text), &file) // AppendJSON reports a file that is not valid
	state := Add
	for in, raw := range file.Hooks {
		var groups []map[string]any
		_ = json.Unmarshal(raw, &groups)
		for _, g := range groups {
			list, _ := g["hooks"].([]any)
			for _, item := range list {
				entry, _ := item.(map[string]any)
				line, _ := entry["command"].(string)
				if m := ours.FindStringSubmatch(line); m == nil || m[1] != name {
					continue
				}
				// Another tool's hook can share the group, so compare without it.
				g["hooks"] = []any{entry}
				if in == event && reflect.DeepEqual(g, plain(want)) {
					return Present
				}
				state = Changed
			}
		}
	}
	return state
}

// plain gives a group as json.Unmarshal would.
func plain(g group) (out map[string]any) {
	data, _ := json.Marshal(g)
	_ = json.Unmarshal(data, &out)
	return out
}

// Text shows the plan to a person.
func Text(home string, files []File) string {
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
		}
		if f.Next != "" {
			fmt.Fprintf(&b, "  %s\n", f.Next)
		}
		b.WriteString("\n")
	}
	return b.String()
}
