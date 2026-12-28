package main

import (
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/shell"

	"github.com/jzetterman/pathfinder/internal/config"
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

// lines gives a reader that hands out one line at a time, as a terminal does.
type lines struct{ left []string }

func (l *lines) Read(p []byte) (int, error) {
	if len(l.left) == 0 {
		return 0, io.EOF
	}
	n := copy(p, l.left[0]+"\n")
	l.left = l.left[1:]
	return n, nil
}

// wizard types answers into the plain wizard for screen readers.
func wizard(home, typed string) (string, error) {
	var b strings.Builder
	err := cli{home, &lines{strings.Split(typed, " ")}, &b, &b, true}.run([]string{"install"})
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
	if out, _ := wizard(home, "1"); !strings.Contains(out, "Keep your settings") || !strings.Contains(out, "nothing to do") {
		t.Error(out)
	}
	os.Remove(home + "/.local/bin/pf")
	if out, err := wizard(home, "1 y"); err == nil || out != "" {
		t.Errorf("it asked, and then could not go on: %v %s", err, out)
	}
}

// meddler answers yes, after it changed the settings.
type meddler struct{ path string }

func (m meddler) Read(p []byte) (int, error) {
	os.WriteFile(m.path, []byte("[guard]\nroot = \"block\"\n"), 0o600)
	return copy(p, "y\n"), nil
}

func TestInstallKeepsAnotherChange(t *testing.T) {
	home := newHome(t, true)
	os.MkdirAll(home+"/.config/pathfinder", 0o755)
	var b strings.Builder
	err := cli{home, meddler{config.Path(home)}, &b, &b, true}.run([]string{"install", "--guard", "signing=on"})
	if err == nil || !strings.Contains(err.Error(), "settings changed") || setup.Applied(home) || strings.Contains(settingsOf(home), "signing") {
		t.Errorf("%v\n%s", err, settingsOf(home))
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
		models: start.models}).settings(home, config.Default()); got.String() != config.Default().String() {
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
		want := a.settings(home, config.Default())
		words, err := shell.Fields(asOptions(want), nil)
		if err != nil {
			t.Fatal(err)
		}
		var run request
		chosen, err := installOptions(words[2:], &run)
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
	if got := some.settings(home, config.Default()).Skills.On(); !slices.Equal(got, []string{"unslop", "context7"}) {
		t.Errorf("two skills give %v", got)
	}
	some.skills = nil
	if got := some.settings(home, config.Default()); got.Skills.Enabled {
		t.Error("with no skill chosen, a new one in a later version would come in")
	}
	if some.each = false; len(config.Diff(config.Default(), some.settings(home, config.Default()))) > 0 {
		t.Error("the recommended setup has choices from the other pages in it")
	}
	if chosen, _ := installOptions([]string{"--no-skill", "all"}, new(request)); !slices.Contains(chosen, config.Setting{Key: "skills.enabled", Value: "off"}) {
		t.Error("--no-skill all leaves out later ones")
	}
	odd := config.Default()
	odd.Instructions.Name, odd.Instructions.Style, odd.Guard.Paths = "Ada O'Neil", "British \"English\", $short", config.Names{"/a b", "~/c"}
	words, _ := shell.Fields(asOptions(odd), nil)
	chosen, err := installOptions(words[2:], new(request))
	if want := config.Diff(config.Default(), odd); err != nil || !slices.Equal(chosen, want) {
		t.Errorf("%s\ngives %v, %v, not %v", asOptions(odd), chosen, err, want)
	}
}
