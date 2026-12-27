package setup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/hook"
)

// home is a new home folder with these files, and no harness on PATH.
func home(t *testing.T, files map[string]string) string {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+"/bin")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	for name, text := range files {
		os.MkdirAll(filepath.Dir(dir+"/"+name), 0o755)
		if err := os.WriteFile(dir+"/"+name, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func states(f File) (out string) {
	for _, p := range f.Parts {
		out += p.Name + ": " + string(p.State) + "; "
	}
	return out
}

const all = "guard: add; post-edit: add; post-merge: add; turn-start: add; stop: add; "

func TestPlan(t *testing.T) {
	mine := "{\n  \"model\": \"opus\",\n  \"hooks\": {\n    \"Stop\": [\n      {\"hooks\": [{\"type\": \"command\", \"command\": \"say done\"}]}\n    ]\n  },\n  \"theme\": \"dark\"\n}\n"
	dir := home(t, map[string]string{".claude/settings.json": mine, "bin/codex": "#!/bin/sh\n"})
	files := Plan(dir, config.Default())
	if len(files) != 2 || files[0].New || !files[1].New || files[1].Next == "" {
		t.Fatalf("got %+v", files)
	}
	for _, f := range files {
		if states(f) != all || f.Err != nil || !f.Changes() {
			t.Errorf("%s: %s %v", f.Title, states(f), f.Err)
		}
	}
	// The user's hook stays first, and each line of the file is still there, in order.
	rest := files[0].After
	for line := range strings.SplitSeq(strings.TrimSpace(mine), "\n") {
		_, after, ok := strings.Cut(rest, strings.TrimSuffix(line, ","))
		if !ok {
			t.Fatalf("lost %q in\n%s", line, files[0].After)
		}
		rest = after
	}
	// A second run finds all of it.
	os.WriteFile(dir+"/.claude/settings.json", []byte(files[0].After), 0o600)
	again := Plan(dir, config.Default())[0]
	if again.Changes() || again.Next != "" || states(again) != strings.ReplaceAll(all, "add", "already there") {
		t.Errorf("again: %+v", again.Parts)
	}
	if _, err := os.Stat(dir + "/.codex"); err == nil {
		t.Error("the plan made a folder")
	}
}

func TestPlanLeavesYourChange(t *testing.T) {
	first := Plan(home(t, map[string]string{".claude/x": ""}), config.Default())[0].After
	for name, c := range map[string]struct{ old, new, hook string }{
		"a longer limit":  {`"timeout": 600`, `"timeout": 900`, "stop"},
		"another matcher": {`"matcher": "Bash"`, `"matcher": "Bash|Zsh"`, "post-merge"},
		"another path":    {`~/.local/bin/pf hook guard`, `\"/opt/my tools/pf\" hook guard`, "guard"},
	} {
		t.Run(name, func(t *testing.T) {
			text := strings.Replace(first, c.old, c.new, 1)
			f := Plan(home(t, map[string]string{".claude/settings.json": text}), config.Default())[0]
			if f.Changes() {
				t.Error("the file would change")
			}
			for _, p := range f.Parts {
				if want := map[bool]State{true: Changed, false: Present}[p.Name == c.hook]; p.State != want {
					t.Errorf("%s: %s", p.Name, p.State)
				}
			}
		})
	}
	// Another tool that puts its own hook in our group does not count as your change.
	var file map[string]map[string][]map[string]any
	json.Unmarshal([]byte(first), &file)
	g := file["hooks"]["Stop"][0]
	g["hooks"] = append([]any{map[string]any{"type": "command", "command": "other"}}, g["hooks"].([]any)...)
	text, _ := json.Marshal(file)
	if f := Plan(home(t, map[string]string{".claude/settings.json": string(text)}), config.Default())[0]; f.Changes() || f.Parts[4].State != Present {
		t.Errorf("a shared group: %+v", f.Parts)
	}
}

func TestPlanChoosesHarnesses(t *testing.T) {
	dir := home(t, map[string]string{".claude/x": "", "elsewhere/x": ""})
	titles := func(cfg config.Config) (out string) {
		for _, f := range Plan(dir, cfg) {
			out += f.Title + " "
		}
		return out
	}
	for want, names := range map[string][]string{"Claude Code ": {"auto"}, "": {}, "Codex ": {"codex"}, "Claude Code Codex ": {"auto", "codex"}} {
		if got := titles(config.Config{Harnesses: names}); got != want {
			t.Errorf("%v: got %q", names, got)
		}
	}
	t.Setenv("CODEX_HOME", dir+"/elsewhere")
	if files := Plan(dir, config.Default()); len(files) != 2 || files[1].Path != dir+"/elsewhere/hooks.json" {
		t.Errorf("got %+v", files)
	}
}

func TestPlanSkips(t *testing.T) {
	dir := home(t, map[string]string{".claude/settings.json": "{ // mine\n}", "dotfiles/hooks.json": "{}\n", ".codex/x": ""})
	os.Symlink("../dotfiles/hooks.json", dir+"/.codex/hooks.json")
	files := Plan(dir, config.Default())
	if files[0].Err == nil || files[0].Changes() || files[1].Target != dir+"/dotfiles/hooks.json" {
		t.Errorf("got %+v", files)
	}
	for _, want := range []string{"skipped: it is not valid JSON", "~/.codex/hooks.json (the real file is ~/dotfiles/hooks.json)", "/hooks"} {
		if text := Text(dir, files); !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	os.Remove(dir + "/dotfiles/hooks.json")
	if f := Plan(dir, config.Default())[1]; f.Err == nil {
		t.Error("a broken link has a plan")
	}
	os.RemoveAll(dir + "/.codex")
	os.Symlink("dotfiles", dir+"/.codex") // a new file behind a linked folder
	files = Plan(dir, config.Default())
	if want := "~/.codex/hooks.json (new file) (the real file is ~/dotfiles/hooks.json)"; !strings.Contains(Text(dir, files), want) {
		t.Errorf("no %q in\n%s", want, Text(dir, files))
	}
}

// TestLinkedHome: a home folder behind a link is no news, as macOS has for temporary folders.
func TestLinkedHome(t *testing.T) {
	dir := home(t, map[string]string{"real/.claude/settings.json": "{}\n"})
	os.Symlink("real", dir+"/link")
	if text := Text(dir+"/link", Plan(dir+"/link", config.Default())); !strings.HasPrefix(text, "Claude Code: ~/.claude/settings.json\n") {
		t.Errorf("got\n%s", text)
	}
}

func TestReady(t *testing.T) {
	pf := t.TempDir() + "/pf"
	if out, err := exec.Command("go", "build", "-ldflags=-s -w", "-trimpath", "-o", pf, "../../cmd/pf").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	built, _ := os.ReadFile(pf)
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	another, err := os.ReadFile(strings.TrimSpace(string(root)) + "/bin/gofmt")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ program, want string }{
		"none":  {"", "not there yet"},
		"other": {"#!/bin/sh\ntouch \"$0.ran\"\n", "another program"},
		"in Go": {string(another), "another program"},
		"ours":  {string(built), ""},
	} {
		files := map[string]string{".local/bin/pf": c.program}
		if c.program == "" {
			files = nil
		}
		dir := home(t, files)
		err := Ready(dir)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(dir + "/.local/bin/pf.ran"); err == nil {
			t.Error("Ready ran the program")
		}
		if name == "ours" {
			os.Chmod(dir+"/.local/bin/pf", 0o644)
			if err := Ready(dir); err == nil || !strings.Contains(err.Error(), "chmod") {
				t.Errorf("no permission to run: %v", err)
			}
		}
	}
}

// TestNewFiles compares a first setup with testdata. A mistake there is silent: a harness
// ignores an event it does not know, and pf allows a call for a hook it does not know.
func TestNewFiles(t *testing.T) {
	for _, f := range Plan(home(t, nil), config.Config{Harnesses: []string{"claude", "codex"}}) {
		want, err := os.ReadFile("testdata/" + filepath.Base(f.Path))
		if err != nil || f.After != string(want) {
			t.Errorf("%s: %v\n%s", f.Path, err, f.After)
		}
	}
	for _, h := range hooks {
		if !hook.Known(h.name) {
			t.Errorf("pf has no hook %s", h.name)
		}
	}
}
