package main

import (
	"fmt"
	"io"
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
		{"install --dry-run", "", "hard    none", ""},
		{"install --skill nope", "", "", `there is no skill "nope"`},
		{"install --guard root", "", "", "write it as NAME=VALUE"},
		{"install --guard root=maybe --yes", "", "", "allow, pkexec or block"},
		{"install --model review=sol --yes", "", "", "use auto, none"},
		{"install --set nope=1", "", "", "there is no setting"},
		{"install --harness pi --yes", "", "", "harnesses has \"pi\""},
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
	var b strings.Builder
	err := cli{home, &lines{left: strings.Split(typed, " ")}, &b, &b, true}.run([]string{"install"})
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
	out, err := wizard(home, "2 2 0 2 0 1 3 0 2 1 2 1 b 2 0 2 0 0 2 1 2 1 y")
	if err != nil || !strings.Contains(out, "Done.") {
		t.Fatalf("%v\n%s", err, out)
	}
	want := config.Default()
	want.Harnesses = config.Names{"claude"}
	want.Guard.ForcePush, want.Guard.Signing, want.Guard.Root = false, true, config.RootPkexec
	want.Models.Review = config.NoModel
	if cfg, err := config.Load(home); err != nil || cfg.String() != want.String() {
		t.Errorf("%v\n%s", config.Diff(want, cfg), out)
	}
	if command := "pf install --guard force-push=off,root=pkexec,signing=on --harness claude --model review=none --yes"; !strings.Contains(out, command) {
		t.Errorf("no %s in\n%s", command, out)
	}
	if out, _ := wizard(home, "1"); !strings.Contains(out, "Keep your settings") || !strings.Contains(out, "nothing to do") ||
		!strings.Contains(out, "pf install --guard") {
		t.Error(out)
	}
	os.Remove(home + "/.local/bin/pf")
	if out, err := wizard(home, "1 y"); err == nil || out != "" {
		t.Errorf("it asked, and then could not go on: %v %s", err, out)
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
		if err == nil || !strings.Contains(err.Error(), c.err) || setup.Applied(home) || models.Picked(home) || strings.Contains(settingsOf(home), "signing") {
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
	if models.Picked(home) {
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
	err = cli{home, &lines{strings.Fields("2 0 0 0 1 1 1 1 n"), func() { os.MkdirAll(home+"/.codex", 0o700) }}, &b, &b, true}.
		run([]string{"install"})
	if err != nil || strings.Contains(b.String(), "harnesses =") || !strings.Contains(b.String(), "Nothing changed.") {
		t.Errorf("%v\n%s", err, b.String())
	}
	os.Remove(home + "/.codex")
	const undo = "again: pf rollback"
	if out, err := wizard(home, "1 y"); err != nil || !strings.Contains(out, undo) {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := wizard(home, "2 0 0 0 1 1 1 2 y"); err != nil || !strings.Contains(out, "Done.") || strings.Contains(out, undo) {
		t.Errorf("only a model changed, so a rollback would undo the run before: %v\n%s", err, out)
	}
}

// TestEveryAnswerHasAnOption: the options can say all that the wizard asks.
func TestEveryAnswerHasAnOption(t *testing.T) {
	home := newHome(t, false)
	all := config.SkillNames()
	for i := range skillLines {
		if !slices.Contains(all, skillLines[i].name) {
			t.Errorf("%s is no skill", skillLines[i].name)
		}
	}
	if len(all) != len(skillLines) {
		t.Errorf("the wizard shows %d of %d skills", len(skillLines), len(all))
	}
	start := newAnswers(home, config.Default())
	if got := (&answers{each: true, harnesses: start.harnesses, skills: start.skills, rules: start.rules, root: start.root,
		models: start.models}).settings(config.Default(), start); got.String() != config.Default().String() {
		t.Errorf("no change changed %v", config.Diff(config.Default(), got))
	}
	for _, a := range []answers{
		{},
		{each: true},
		{each: true, harnesses: []string{"codex", "claude"}, skills: all, rules: []int{0, 1, 2, 3, 4, 5, 6}, root: config.RootBlock,
			models: config.Models{Hard: "claude/opus high", Review: "codex/gpt-6.1-sol", Quick: config.NoModel}},
		{each: true, harnesses: []string{"claude"}, skills: []string{"context7"}, rules: []int{2}, root: config.RootPkexec, models: start.models},
	} {
		if a.root == "" {
			a.root, a.models = start.root, start.models
		}
		want := a.settings(config.Default(), start)
		words, err := shell.Fields(asOptions(want), nil)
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
			t.Errorf("%s\ngives %v, %v", asOptions(want), config.Diff(want, got), err)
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
	words, _ := shell.Fields(asOptions(odd), nil)
	chosen, err := installOptions(words[2:], true, new(request))
	if want := config.Diff(config.Default(), odd); err != nil || !slices.Equal(chosen, want) {
		t.Errorf("%s\ngives %v, %v, not %v", asOptions(odd), chosen, err, want)
	}
	odd = config.Default()
	odd.Guard.Paths = config.Names{"/a,b"} // an option would split it
	if text := asOptions(odd); text != "pf install --yes" {
		t.Error(text)
	}
}
