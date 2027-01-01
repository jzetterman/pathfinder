package main

import (
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/huh/v2"
	"mvdan.cc/sh/v3/shell"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/models"
	"github.com/jzetterman/pathfinder/internal/setup"
)

func settingsOf(home string) string {
	data, _ := os.ReadFile(config.Path(home))
	return string(data)
}

func TestInstall(t *testing.T) {
	home := newHome(t, true)
	tryAll(t, home, []try{
		{"install", "", "unslop                     add", "Without a terminal, pf needs --yes"},
		{"install --dry-run", "", "none yet. First use Claude Code once", ""},
		{"install --skill nope", "", "", `there is no skill "nope"`},
		{"install --guard root", "", "", "write it as NAME=VALUE"},
		{"install --guard root=maybe --yes", "", "", "allow, pkexec or block"},
		{"install --model review=sol --yes", "", "", "use auto, none"},
		{"install --set nope=1", "", "", "there is no setting"},
		{"install --harness nope --yes", "", "", "harnesses has \"nope\""},
		{"install --harness pi --dry-run", "", "Pi: ~/.pi/agent/extensions\n  pathfinder", ""},
		{"install --model hard=pi/opus --yes", "", "", "use auto, none"},
		{"install now", "", "", `I do not know "now"`},
		{"install --what", "", "", "-what"},
		{"install --guard root=block", "n\n", "guard.root = block", ""},
	})
	if _, err := os.Stat(home + "/.config"); err == nil || setup.Applied(home) {
		t.Fatal("pf wrote something without a yes")
	}
	tryAll(t, home, []try{{"install --yes", "", "Done.", ""}, {"install --yes", "", "nothing to do", ""},
		{"install --guard root=allow --skill unslop --yes", "", "nothing to do", ""}}) // it is so already
	if text := settingsOf(home); text != "" {
		t.Errorf("without a choice there is nothing to save, but pf wrote %q", text)
	}
	// Only a setting changes, and no file of a harness.
	tryAll(t, home, []try{
		{"install --set hooks.sync-main=on", "", "hooks.sync-main = on", "needs --yes"},
		{"install --set hooks.sync-main=on", "y\n", "Done.", ""},
		{"install --set hooks.sync-main=on", "", "nothing to do", ""},
		{"install --guard root=pkexec,signing=on --model quick=none --no-skill all --skill unslop,correct --yes", "", "take out", ""},
	})
	cfg, err := config.Load(home)
	if err != nil || cfg.Guard.Root != config.RootPkexec || !cfg.Guard.Signing || cfg.Models.Quick != config.NoModel ||
		!cfg.Hooks.SyncMain || !slices.Equal(cfg.Skills.On(), []string{"correct", "unslop"}) {
		t.Errorf("%v\n%s", err, cfg)
	}
	tryAll(t, home, []try{{"rollback --yes", "", "Done.", ""}}) // of the files; the settings stay
	if now, _ := config.Load(home); now.String() != cfg.String() {
		t.Error("the rollback changed the settings")
	}
	os.WriteFile(config.Path(home), []byte("nope = 1\n"), 0o600)
	tryAll(t, home, []try{{"install --yes", "", "", "there is no setting nope"}})
}

// TestNoAgent: without a coding agent, pf says what to do first. It does not ask about a setup that would do nothing.
func TestNoAgent(t *testing.T) {
	home := newHome(t, true)
	os.RemoveAll(home + "/.claude")
	t.Setenv("ACCESSIBLE", "1")
	if out, err := wizard(home, "1 y"); err != nil || out != noAgent {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := pf(home, "install --yes", ""); err != nil || !strings.HasPrefix(out, noAgent) || strings.Contains(out, "Models") {
		t.Errorf("%v\n%s", err, out)
	}
	tryAll(t, home, []try{{"install --guard root=block --yes", "", "guard.root = block", ""}})
	// A person can choose an agent before it is here.
	tryAll(t, home, []try{{"config set harnesses claude", "", "", ""}})
	if out, err := wizard(home, "1 y"); err != nil || !strings.Contains(out, "Done.") || !setup.Applied(home) {
		t.Errorf("with an agent in the settings: %v\n%s", err, out)
	}
}

// TestFirstSteps: the first install says what to do next, and a later one does not.
func TestFirstSteps(t *testing.T) {
	home := newHome(t, true)
	const next, see = "Start a new session", "git push --force --dry-run"
	if out, err := pf(home, "install --yes", ""); err != nil || !strings.Contains(out, next) || !strings.Contains(out, see) {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := pf(home, "install --no-skill unslop --yes", ""); err != nil || strings.Contains(out, next) {
		t.Errorf("%v\n%s", err, out)
	}
	tryAll(t, home, []try{{"uninstall --yes", "", "Done.", ""}})
	if out, err := pf(home, "install --guard force-push=off --yes", ""); err != nil || !strings.Contains(out, next) || strings.Contains(out, see) {
		t.Errorf("without that rule: %v\n%s", err, out)
	}
}

// lines gives a reader that hands out one line at a time, as a terminal does. Something else can happen before each.
type lines struct {
	left  []string
	event func()
}

func (l *lines) Read(p []byte) (int, error) {
	if len(l.left) == 0 {
		return 0, io.EOF
	}
	if l.event != nil {
		l.event()
	}
	n := copy(p, l.left[0]+"\n")
	l.left = l.left[1:]
	return n, nil
}

// wizard types answers into the plain wizard for screen readers.
func wizard(home, typed string) (string, error) {
	return asked(home, strings.Split(typed, " "), "install")
}

func asked(home string, typed []string, args ...string) (string, error) {
	var b strings.Builder
	err := cli{home, &lines{left: typed}, &b, &b, true}.run(args)
	return b.String(), err
}

func TestWizard(t *testing.T) {
	home := newHome(t, true)
	os.Mkdir(home+"/.codex", 0o755)
	t.Setenv("ACCESSIBLE", "1")
	if out, err := wizard(home, "1 n"); err != nil || !strings.Contains(out, "Nothing changed") || strings.Contains(out, "Settings:") {
		t.Errorf("%v\n%s", err, out)
	}
	// Choose each part: no Codex; no babysit-pr; no force-push rule, but signing; root; the models. Then go back, and
	// put babysit-pr on again.
	out, err := wizard(home, "2 2 0 2 0 1 3 0 2 1 1 1 0 2 b 2 0 2 0 0 2 1 1 0 2 y")
	if err != nil || !strings.Contains(out, "Done.") {
		t.Fatalf("%v\n%s", err, out)
	}
	want := config.Default()
	want.Harnesses = config.Names{"claude"}
	want.Guard.ForcePush, want.Guard.Signing, want.Guard.Root = false, true, config.RootPkexec
	want.Models.Review, want.Reviews.Start = config.Reviewers{config.NoModel}, config.StartAlways
	if cfg, err := config.Load(home); err != nil || cfg.String() != want.String() {
		t.Errorf("%v\n%s", config.Diff(want, cfg), out)
	}
	if command := "| sh -s -- --guard force-push=off,root=pkexec,signing=on --harness claude --model review=none --set reviews.start=always --yes"; !strings.Contains(out, command) {
		t.Errorf("no %s in\n%s", command, out)
	}
	if out, _ := wizard(home, "1"); !strings.Contains(out, "Keep your settings") || !strings.Contains(out, "nothing to do") ||
		!strings.Contains(out, "sh -s -- --guard") {
		t.Error(out)
	}
	os.Remove(home + "/.local/bin/pf")
	if out, err := wizard(home, "1 y"); err == nil || out != "" {
		t.Errorf("it asked, and then could not go on: %v %s", err, out)
	}
}

// TestWizardAsksAboutT3: also after the recommended setup, and only where T3 Code gives Antigravity a folder of its own.
func TestWizardAsksAboutT3(t *testing.T) {
	const question, plugin = "Also set up T3 Code?", "Antigravity in T3 Code: ~/.t3"
	home := newHome(t, true)
	t.Setenv("ACCESSIBLE", "1")
	os.MkdirAll(home+"/.t3/userdata", 0o755)
	if out, err := wizard(home, "1 n"); err != nil || strings.Contains(out, question) {
		t.Errorf("without Antigravity: %v\n%s", err, out)
	}
	os.MkdirAll(home+"/.gemini/config", 0o755)
	os.WriteFile(home+"/.gemini/config/config.json", []byte("{}"), 0o600)
	if out, err := wizard(home, "1 2 n"); err != nil || !strings.Contains(out, question) || strings.Contains(out, plugin) {
		t.Errorf("no: %v\n%s", err, out)
	}
	if out, err := wizard(home, "2 5 0 0 0 1 1 1 0 1 n"); err != nil || strings.Contains(out, question) {
		t.Errorf("each part, without Antigravity: %v\n%s", err, out)
	}
	if out, err := wizard(home, "2 5 0 0 0 1 1 1 0 1 b 1 2 n"); err != nil || strings.Count(out, question) != 1 {
		t.Errorf("back, and then the recommended setup: %v\n%s", err, out)
	}
	if out, err := wizard(home, "2 0 0 0 1 1 1 0 1 1 b 2 5 0 0 0 1 1 1 0 1 n"); err != nil || strings.Count(out, "t3 = on\n") != 1 {
		t.Errorf("yes, back, and then without Antigravity: %v\n%s", err, out)
	}
	out, err := wizard(home, "1 1 y")
	if err != nil || !strings.Contains(out, plugin) || !strings.Contains(out, "sh -s -- --t3 --yes") || !mustLoad(t, home).T3 {
		t.Errorf("yes: %v\n%s", err, out)
	}
	if out, err := asked(home, []string{"2", "y"}, "configure", "t3"); err != nil || !strings.Contains(out, "pf configure --no-t3 --yes") || mustLoad(t, home).T3 {
		t.Errorf("configure: %v\n%s", err, out)
	}
	tryAll(t, home, []try{{"install --t3 --yes", "", plugin, ""}, {"install --no-t3 --yes", "", plugin, ""},
		{"install --t3=perhaps --yes", "", "", "perhaps"}, {"install --no-t3=perhaps --yes", "", "", "perhaps"}})
	for _, c := range []struct {
		option string
		want   bool
	}{{"--t3=true", true}, {"--t3=false", false}, {"--no-t3=false", true}, {"--no-t3=true", false}} {
		if tryAll(t, home, []try{{"install --yes " + c.option, "", "Done.", ""}}); mustLoad(t, home).T3 != c.want {
			t.Errorf("%s gives %v", c.option, !c.want)
		}
	}
	os.RemoveAll(home + "/.t3")
	if out, err := wizard(home, "1"); err != nil || strings.Contains(out, question) {
		t.Errorf("without T3 Code: %v\n%s", err, out)
	}
}

// TestWizardAsksAboutProfilesInT3: also without Antigravity, for an agent that gets an entry there.
func TestWizardAsksAboutProfilesInT3(t *testing.T) {
	const question, entries = "Also set up T3 Code?", "T3 Code: ~/.t3/userdata/settings.json"
	home := newHome(t, true)
	t.Setenv("ACCESSIBLE", "1")
	os.MkdirAll(home+"/.t3/userdata", 0o755)
	os.Mkdir(home+"/.grok", 0o755)
	tryAll(t, home, []try{{"install --harness claude,grok --yes", "", "Done.", ""},
		{"profile add work --yes", "", "  pf claude work\n  pf grok work\nTo choose it in T3 Code too: pf configure --t3\n", ""}})
	tryAll(t, home, []try{{"profile add solo --yes", "", "Done.", ""}, {"config set harnesses grok --profile solo", "", "to set up these", ""}})
	if out, err := pf(home, "profile add solo --yes", ""); err != nil || !strings.Contains(out, "pf grok solo") || strings.Contains(out, "To choose it in T3") {
		t.Errorf("only Grok in the profile: %v\n%s", err, out)
	}
	tryAll(t, home, []try{{"profile remove solo --yes", "", "Done.", ""}})
	if out, err := wizard(home, "1 1 n"); err != nil || !strings.Contains(out, question) || !strings.Contains(out, entries) {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := wizard(home, "2 1 0 0 0 1 1 1 0 1 n"); err != nil || strings.Contains(out, question) {
		t.Errorf("only Grok: %v\n%s", err, out)
	}
	if out, err := wizard(home, "1 1 y"); err != nil || !strings.Contains(out, entries) || !strings.Contains(out, "Done.") || strings.Contains(out, "pf rollback") {
		t.Errorf("a rollback would undo the run before: %v\n%s", err, out)
	}
	tryAll(t, home, []try{{"configure --no-t3 --yes", "", entries, ""}, {"configure --t3 --yes", "", entries, ""}, {"profile add play --yes", "", "claude-play", ""}})
	if out, err := pf(home, "profile add last --yes", ""); err != nil || strings.Contains(out, "To choose it in T3") {
		t.Errorf("%v\n%s", err, out)
	}
	// The plan of each way back tells about the entry too.
	entry := func(state string) string { return entries + "\n  claude-last    " + state }
	tryAll(t, home, []try{{"profile remove last --yes", "", entry("take out"), ""}, {"rollback --yes", "", entry("add"), ""}})
	if file := readFile(home + "/.t3/userdata/settings.json"); strings.Count(file, `"driver": "claudeAgent"`) != 3 || strings.Contains(file, "grok") {
		t.Error(file)
	}
}

const catalog = `{"fetched_at": "2026-01-02T03:04:05Z", "models": [{"slug": "gpt-6.%d-sol", "visibility": "list",
	"supported_reasoning_levels": [{"effort": "high"}]}]}`

func TestInstallKeepsToThePlan(t *testing.T) {
	home := newHome(t, true)
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(home+path), 0o755)
		os.WriteFile(home+path, []byte(text), 0o600)
	}
	const settings, list = "/.config/pathfinder/config.toml", "/.codex/models_cache.json"
	write(list, fmt.Sprintf(catalog, 1))
	for _, c := range []struct {
		args, err string
		change    func()
	}{
		{"--guard signing=on", "settings changed", func() { write(settings, "[guard]\nroot = \"block\"\n") }},
		{"--harness auto", "settings changed", func() { write(settings, "harnesses = []\n") }},
		{"--harness auto", "other models", func() { write(list, fmt.Sprintf(catalog, 2)) }},
	} {
		os.Remove(home + settings)
		var b strings.Builder
		err := cli{home, reader(c.change), &b, &b, true}.run(append([]string{"install"}, strings.Fields(c.args)...))
		if err == nil || !strings.Contains(err.Error(), c.err) || setup.Applied(home) || models.Picked(home, "") || strings.Contains(settingsOf(home), "signing") {
			t.Errorf("%s: %v\n%s", c.args, err, settingsOf(home))
		}
	}
	// A link that points to another file now, with the same text.
	write("/a.toml", "[hooks]\n")
	write("/b.toml", "[hooks]\n")
	os.Remove(home + settings)
	os.Symlink(home+"/a.toml", home+settings)
	var b strings.Builder
	err := cli{home, reader(func() { os.Remove(home + settings); os.Symlink(home+"/b.toml", home+settings) }), &b, &b, true}.
		run([]string{"install", "--guard", "signing=on"})
	if err == nil || !strings.Contains(err.Error(), "settings changed") || strings.Contains(settingsOf(home), "signing") {
		t.Errorf("%v\n%s", err, settingsOf(home))
	}
	// A save while pf asks Codex for its version, which is the last thing before the write.
	write("/a.toml", "[hooks]\n")
	write(list, strings.Replace(fmt.Sprintf(catalog, 1), `"list"`, `"list", "minimal_client_version": "1.0.0"`, 1))
	write("/bin/codex", "#!/bin/sh\n[ ! -f ~/asked ] || echo 'harnesses = []' > ~/a.toml\n: > ~/asked\necho codex-cli 1.2.0\n")
	os.Chmod(home+"/bin/codex", 0o700)
	os.Remove(home + settings)
	os.Symlink(home+"/a.toml", home+settings)
	path := os.Getenv("PATH")
	t.Setenv("PATH", home+"/bin:"+path)
	err = cli{home, strings.NewReader("y\n"), &b, &b, true}.
		run([]string{"install", "--harness", "claude", "--model", "review=codex/sol high"})
	if err == nil || !strings.Contains(err.Error(), "settings changed") || settingsOf(home) != "harnesses = []\n" {
		t.Errorf("%v\n%s", err, settingsOf(home))
	}
	t.Setenv("PATH", path)
	os.Remove(home + "/bin/codex")
	os.Remove(home + settings)
	write(settings, "harnesses = []\n")
	tryAll(t, home, []try{{"install", "", "nothing to do", ""}})
	if models.Picked(home, "") {
		t.Error("it saved the picks without a yes")
	}
	// A newer model alone is a change to ask about.
	os.Remove(home + settings)
	write(list, fmt.Sprintf(catalog, 1))
	tryAll(t, home, []try{{"install --yes", "", "Done.", ""}, {"install", "", "nothing to do", ""}})
	write(list, fmt.Sprintf(catalog, 2))
	tryAll(t, home, []try{{"install", "", "gpt-6.2-sol", "needs --yes"}, {"install", "", "gpt-6.2-sol", "needs --yes"},
		{"install --harness auto", "y\n", "Done.", ""}, {"install", "", "nothing to do", ""}})
	// So is an effort that the user changed in the file, and a list that is gone.
	const picked = "/.local/state/pathfinder/models.md"
	read := func() string { data, _ := os.ReadFile(home + picked); return string(data) }
	write(settings, "[models]\nreview = \"codex/sol\"\n")
	tryAll(t, home, []try{{"install --yes", "", "Done.", ""}})
	low := read()
	write(settings, "[models]\nreview = \"codex/sol high\"\n")
	tryAll(t, home, []try{{"install", "", "high", "needs --yes"}, {"install --yes", "", "Done.", ""}})
	if high := read(); high == low || !strings.Contains(high, "| review | codex | `gpt-6.2-sol` | high |") {
		t.Error(high)
	}
	os.Remove(home + picked)
	tryAll(t, home, []try{{"install --yes", "", "Done.", ""}})
	if read() == "" {
		t.Error("the list of models did not come back")
	}
	// The list also comes back when no job has a model.
	os.Remove(home + list)
	write(settings, "")
	tryAll(t, home, []try{{"install --yes", "", "Done.", ""}})
	os.Remove(home + picked)
	tryAll(t, home, []try{{"install --yes", "", "Done.", ""}, {"install", "", "nothing to do", ""}})
	if read() == "" {
		t.Error("the list without models did not come back")
	}
	// With the skills off, the option turns on one skill, not all that were on before.
	for _, c := range []struct{ enabled, args, want string }{
		{"false", "--skill context7", "context7"},
		{"false", "--skill unslop --skill context7", "unslop context7"},
		{"true", "--set skills.enabled=off --skill context7", "context7"},
	} {
		write(settings, "[skills]\nenabled = "+c.enabled+"\n")
		tryAll(t, home, []try{{"install --yes " + c.args, "", "Done.", ""}})
		if cfg, _ := config.Load(home); strings.Join(cfg.Skills.On(), " ") != c.want {
			t.Errorf("%s: %v", c.args, cfg.Skills.On())
		}
	}
	// Options that cancel each other leave no trace.
	os.Remove(home + settings)
	tryAll(t, home, []try{{"install --guard root=block --guard root=allow,signing=on --yes", "", "Done.", ""}})
	if text := settingsOf(home); text != "[guard]\nsigning = true\n" {
		t.Errorf("it saved %q", text)
	}
}

// TestWizardLeavesNextKey: an older Bubble Tea left a reader behind now and then, and that took the next key.
func TestWizardLeavesNextKey(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	for range 500 {
		w.WriteString("\r")
		if err := (cli{in: r, out: io.Discard}).show(huh.NewGroup(huh.NewSelect[int]().Options(huh.NewOption("one", 1)))); err != nil {
			t.Fatal(err)
		}
		w.WriteString("y")
		time.Sleep(2 * time.Millisecond) // the time that such a reader needs
		key := make(chan bool)
		go func() { r.Read(make([]byte, 1)); close(key) }()
		select {
		case <-key:
		case <-time.After(5 * time.Second):
			t.Fatal("the next key is gone")
		}
	}
}

func TestConfigure(t *testing.T) {
	home := newHome(t, true)
	t.Setenv("ACCESSIBLE", "1")
	tryAll(t, home, []try{
		{"configure", "", "", "no terminal to ask in"},
		{"configure models", "", "", "no terminal to ask in"},
		{"configure nope", "", "", `no part "nope". The parts are: harnesses, skills, guard, instructions, models, t3`},
		{"configure models --yes", "", "", "not both"},
		{"install models", "", "", `I do not know "models"`},
		{"install --yes", "", "Done.", ""},
		{"configure --dry-run", "", "This was a preview", ""},
	})
	// The menu, then the instructions. From the plan, go back and change the models too.
	out, err := asked(home, []string{"4", "", " Ada O'Neil ", "Europe/Paris", "", "b", "5", "", "2", "0", "", "y"}, "configure")
	if err != nil || !strings.Contains(out, "Done.") {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"What do you want to change?", "Skills              8 of 12", "on, without your name or timezone",
		"Agent instructions  Ada O'Neil, Europe/Paris", "instructions.name = Ada O'Neil",
		"To make this change without questions:", `pf configure --name 'Ada O'\''Neil' --timezone Europe/Paris --model quick=none --yes`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	want := config.Default()
	want.Instructions.Name, want.Instructions.Timezone, want.Models.Quick = "Ada O'Neil", "Europe/Paris", config.NoModel
	if cfg, err := config.Load(home); err != nil || len(config.Diff(want, cfg)) > 0 {
		t.Errorf("%v %v", config.Diff(want, cfg), err)
	}
	if text, _ := os.ReadFile(home + "/.claude/CLAUDE.md"); !strings.Contains(string(text), "My name is Ada O'Neil.") {
		t.Errorf("the agents do not read it:\n%s", text)
	}
	// One part without the menu. An answer that stays the same changes nothing.
	if out, err := asked(home, []string{"", "", "0", ""}, "configure", "models"); err != nil || strings.Contains(out, "What do you want") ||
		!strings.Contains(out, "nothing to do") || strings.Contains(out, "without questions") {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := asked(home, []string{"2", "", "", ""}, "configure", "instructions"); err != nil || !strings.Contains(out, "Nothing changed.") ||
		!strings.Contains(out, "instructions.enabled = off") {
		t.Errorf("%v\n%s", err, out)
	}
	if out, _ := asked(home, []string{"", "", "Ada", "", "", "n"}, "configure", "instructions"); !strings.Contains(out, "Your name (now Ada O'Neil; Enter keeps it)") {
		t.Errorf("it does not say what the name is:\n%s", out)
	}
	// From the plan of one part, "b" leads to the menu.
	if out, err := asked(home, []string{"2", "", "0", "", "b", "2", "0", "n"}, "configure", "models"); err != nil ||
		!strings.Contains(out, "What do you want to change?") || !strings.Contains(out, "Models              hard none") || strings.Contains(out, "\x1b") {
		t.Errorf("%v\n%q", err, out)
	}
	// The field shows a tab as a space. That is no change.
	old := config.Default()
	old.Instructions.Name, old.Instructions.Style = "Ada", "Use\tshort sentences."
	start := newAnswers(home, old)
	a := *start
	a.each, a.instructions.Name, a.instructions.Style = true, "", "Use short sentences."
	if got := a.settings(old, start).Instructions; got.Style != old.Instructions.Style || got.Name != "" {
		t.Errorf("%+v", got)
	}
	// The options do the same.
	if _, err := asked(home, nil, "configure", "--name", " Ada ", "--yes"); err != nil || mustLoad(t, home).Instructions.Name != "Ada" {
		t.Errorf("spaces around a name: %v", err)
	}
	tryAll(t, home, []try{{"configure --name= --timezone UTC --style Short. --yes", "", "Done.", ""}})
	if got := mustLoad(t, home).Instructions; got != (config.Instructions{Enabled: true, Timezone: "UTC", Style: "Short."}) {
		t.Errorf("%+v", got)
	}
}

func mustLoad(t *testing.T, home string) config.Config {
	t.Helper()
	cfg, err := config.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// TestSameChangeWithOptions: the command after a configure makes the same change, whatever the settings were.
func TestSameChangeWithOptions(t *testing.T) {
	home := newHome(t, false)
	r := rand.New(rand.NewPCG(1, 2))
	pick := func(words ...string) string { return words[r.IntN(len(words))] }
	some := func(all []string) (out []string) {
		for _, one := range all {
			if r.IntN(2) == 0 {
				out = append(out, one)
			}
		}
		return out
	}
	random := func() *answers {
		a := &answers{each: true, t3: r.IntN(2) == 0, profiles: pick("", "work", "work, a-1"), harnesses: some([]string{"claude", "codex"}), root: config.Root(pick("allow", "pkexec", "block")), start: config.Start(pick("ask", "always"))}
		if a.skills = some(config.SkillNames()); r.IntN(4) == 0 {
			a.skills = nil
		}
		for i := range rules {
			if r.IntN(2) == 0 {
				a.rules = append(a.rules, i)
			}
		}
		text := func() string { return pick("", "Ada O'Neil", "-x", "a=b, \"c\" $d", "Zoë") }
		a.instructions = config.Instructions{Enabled: r.IntN(2) == 0, Name: text(), Timezone: text(), Style: text()}
		for _, model := range []*config.Model{&a.models.Hard, &a.models.Quick} {
			*model = config.Model(pick("auto", "none", "codex/sol high"))
		}
		for _, model := range some([]string{"auto", "codex/sol high", "claude/opus"}) {
			a.models.Review = append(a.models.Review, config.Model(model))
		}
		return a
	}
	for range 500 {
		from := random().settings(config.Default(), newAnswers(home, config.Default()))
		if r.IntN(3) == 0 { // off, with a choice of skills left from before
			from.Skills.Choose(some(config.SkillNames()))
			from.Skills.Enabled = false
		}
		to := random().settings(from, newAnswers(home, from))
		text, err := setAll("", config.Diff(config.Default(), from))
		if err != nil {
			t.Fatal(err)
		}
		line := asOptions(configure, from, to)
		if line != "" {
			words, err := shell.Fields(line, nil)
			if err != nil {
				t.Fatal(err)
			}
			chosen, err := installOptions(words[2:], from.Skills.Enabled, new(request))
			if err != nil {
				t.Fatal(line, err)
			}
			if text, err = setAll(text, chosen); err != nil {
				t.Fatal(line, err)
			}
		}
		if got, err := config.Parse(text); err != nil || len(config.Diff(to, got)) > 0 {
			t.Fatalf("%s\ngives %v, %v", line, config.Diff(to, got), err)
		}
	}
}

func TestWizardEnds(t *testing.T) {
	home := newHome(t, true)
	t.Setenv("ACCESSIBLE", "1")
	if out, err := wizard(home, "9"); err != nil || !strings.HasSuffix(out, "Nothing changed.\n") {
		t.Errorf("the input ends after a wrong answer: %v\n%s", err, out)
	}
	// Another pf is cut off while the wizard is open. Its run must not go on in the place of these choices.
	run := home + "/.local/state/pathfinder/run.json"
	var b strings.Builder
	err := cli{home, &lines{[]string{"1", "y"}, func() {
		os.MkdirAll(filepath.Dir(run), 0o700)
		os.WriteFile(run, []byte(`{"version": 1, "kind": "apply"}`), 0o600)
	}}, &b, &b, true}.run([]string{"install"})
	if err == nil || !strings.Contains(err.Error(), "not finished") || strings.Contains(b.String(), "This finishes it") {
		t.Errorf("%v\n%s", err, b.String())
	}
	os.Remove(run)
	// Codex comes while the wizard is open. Nobody chose a list of harnesses, so it stays "auto".
	b.Reset()
	err = cli{home, &lines{strings.Fields("2 0 0 0 1 1 1 0 1 n"), func() { os.MkdirAll(home+"/.codex", 0o700) }}, &b, &b, true}.
		run([]string{"install"})
	if err != nil || strings.Contains(b.String(), "harnesses =") || !strings.Contains(b.String(), "Nothing changed.") {
		t.Errorf("%v\n%s", err, b.String())
	}
	os.Remove(home + "/.codex")
	const undo = "again: pf rollback"
	if out, err := wizard(home, "1 y"); err != nil || !strings.Contains(out, undo) {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := wizard(home, "2 0 0 0 1 1 2 0 1 y"); err != nil || !strings.Contains(out, "Done.") || strings.Contains(out, undo) {
		t.Errorf("only a model changed, so a rollback would undo the run before: %v\n%s", err, out)
	}
}

// TestEveryAnswerHasAnOption: the options can say all that the wizard asks.
func TestEveryAnswerHasAnOption(t *testing.T) {
	home := newHome(t, false)
	all := config.SkillNames()
	for i := range setup.SkillLines {
		if !slices.Contains(all, setup.SkillLines[i].Name) {
			t.Errorf("%s is no skill", setup.SkillLines[i].Name)
		}
	}
	if len(all) != len(setup.SkillLines) {
		t.Errorf("the wizard shows %d of %d skills", len(setup.SkillLines), len(all))
	}
	start := newAnswers(home, config.Default())
	every := *start
	every.each = true
	if got := every.settings(config.Default(), start); got.String() != config.Default().String() {
		t.Errorf("no change changed %v", config.Diff(config.Default(), got))
	}
	for _, a := range []answers{
		{},
		{t3: true},
		{each: true, profiles: "work, play"},
		{each: true},
		{each: true, harnesses: []string{"codex", "claude"}, skills: all, rules: []int{0, 1, 2, 3, 4, 5, 6}, root: config.RootBlock,
			models: config.Models{Hard: "claude/opus high", Review: config.Reviewers{"codex/gpt-6.1-sol", "claude/opus high"}, Quick: config.NoModel}, start: config.StartAlways},
		{each: true, harnesses: []string{"claude"}, skills: []string{"context7"}, rules: []int{2}, root: config.RootPkexec, models: start.models, start: start.start},
	} {
		a.instructions = start.instructions // "pf configure" asks for these
		if a.root == "" {
			a.root, a.models, a.start = start.root, start.models, start.start
		}
		want := a.settings(config.Default(), start)
		words, err := shell.Fields(asOptions("install", config.Default(), want), nil)
		if err != nil {
			t.Fatal(err)
		}
		var run request
		chosen, err := installOptions(words[2:], true, &run)
		text := ""
		for _, s := range chosen {
			if text, err = config.Set(text, s.Key, s.Value); err != nil {
				t.Fatal(err)
			}
		}
		if got, _ := config.Parse(text); err != nil || !run.yes || len(config.Diff(want, got)) > 0 {
			t.Errorf("%s\ngives %v, %v", asOptions("install", config.Default(), want), config.Diff(want, got), err)
		}
	}
	some := *start
	some.each, some.skills = true, []string{"context7", "unslop"}
	if got := some.settings(config.Default(), start).Skills.On(); !slices.Equal(got, []string{"unslop", "context7"}) {
		t.Errorf("two skills give %v", got)
	}
	some.skills = nil
	if got := some.settings(config.Default(), start); got.Skills.Enabled {
		t.Error("with no skill chosen, a new one in a later version would come in")
	}
	if some.each = false; len(config.Diff(config.Default(), some.settings(config.Default(), start))) > 0 {
		t.Error("the recommended setup has choices from the other pages in it")
	}
	if chosen, _ := installOptions([]string{"--no-skill", "all"}, true, new(request)); !slices.Contains(chosen, config.Setting{Key: "skills.enabled", Value: "off"}) {
		t.Error("--no-skill all leaves out later ones")
	}
	odd := config.Default()
	odd.Instructions.Name, odd.Instructions.Style, odd.Guard.Paths = "Ada O'Neil", "British \"English\", $short", config.Names{"/a b", "~/c"}
	words, _ := shell.Fields(asOptions("install", config.Default(), odd), nil)
	chosen, err := installOptions(words[2:], true, new(request))
	if want := config.Diff(config.Default(), odd); err != nil || !slices.Equal(chosen, want) {
		t.Errorf("%s\ngives %v, %v, not %v", asOptions("install", config.Default(), odd), chosen, err, want)
	}
	odd = config.Default()
	odd.Guard.Paths = config.Names{"/a,b"} // an option would split it
	if text := asOptions("install", config.Default(), odd); text != "pf install --yes" {
		t.Error(text)
	}
}

// TestPlanOrder: all that changes comes first, and what stays comes last.
func TestPlanOrder(t *testing.T) {
	home := newHome(t, true)
	if out, err := pf(home, "install --yes", ""); err != nil {
		t.Fatal(out, err)
	}
	out, err := pf(home, "configure --name Ada --dry-run", "")
	last := -1
	for _, part := range []string{"instructions   update", "instructions.name = Ada", "Models for work", "No change:\n  Claude Code: ~/.claude/settings.json\n", "This was a preview."} {
		at := strings.Index(out, part)
		if at <= last {
			t.Errorf("%q is not there, or too early", part)
		}
		last = at
	}
	if err != nil || t.Failed() {
		t.Errorf("%v\n%s", err, out)
	}
}
