package main

import (
	"os"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/hook"
)

func readFile(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

func TestProfile(t *testing.T) {
	home := newHome(t, true)
	work := home + "/.claude-work/settings.json"
	tryAll(t, home, []try{
		{"profile", "", "default\n  Claude Code  ~/.claude\n\nFor a second account", ""},
		{"profile add Work --yes", "", "", "small letters"},
		{"profile add default --yes", "", "", "always there"},
		{"profile add", "", "", "pf profile add NAME"},
		{"profile remove work --yes", "", "", "no profile \"work\". The profiles are: default."},
		{"config get --profile work", "", "", "no profile \"work\""},
		{"profile add work --harness pi --yes", "", "", "can have more than one profile"},
		{"profile add work --t3 --yes", "", "", "not settings of one profile"},
		{"profile add work", "n\n", "Nothing changed.", ""},
	})
	if config, _ := os.Stat(home + "/.config"); config != nil || readFile(work) != "" {
		t.Fatal("a no changed something")
	}
	out, err := pf(home, "profile add work --guard root=block --name Ada", "y\n")
	for _, want := range []string{"Settings: ~/.config/pathfinder/config.toml (new file)\n  profiles = work\n", "Settings: ~/.config/pathfinder/profiles/work/config.toml (new file)\n  instructions.name = Ada\n  guard.root = block\n",
		"Profile work\n", "Done.\n", "  CLAUDE_CONFIG_DIR=~/.claude-work claude\n"} {
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s%v", want, out, err)
		}
	}
	if config := readFile(home + "/.config/pathfinder/config.toml"); config != "profiles = [\"work\"]\n" || !strings.Contains(readFile(work), "--profile work") {
		t.Error(config)
	}
	if text := readFile(home + "/.claude-work/CLAUDE.md"); !strings.Contains(text, "name is Ada") || strings.Contains(readFile(home+"/.claude/CLAUDE.md"), "Ada") {
		t.Error(text)
	}
	tryAll(t, home, []try{
		{"profile list", "", "default\n  Claude Code  ~/.claude\nwork\n  Claude Code  ~/.claude-work\n", ""},
		{"config get guard.root", "", "allow\n", ""},
		{"config get guard.root --profile work", "", "block\n", ""},
		{"config set --profile=work guard.root pkexec", "", "Run `pf apply` to update it", ""},
		{"config set --profile work t3 on", "", "", "not settings of one profile"},
		{"config set --profile", "", "", "needs the name"},
		{"instructions --profile work", "", "Use `pkexec`", ""},
		{"apply --yes", "", "Claude Code (work): ~/.claude-work/CLAUDE.md\n  instructions   update", ""},
		{"apply --yes --overwrite claude-work/stop", "", "nothing to do", ""},
		{"apply --yes --overwrite codex-play/stop", "", "", "claude-work/stop"},
		{"configure --profile work --no-skill all --yes", "", "Settings: ~/.config/pathfinder/profiles/work/config.toml\n  skills.enabled = off", ""},
		{"profile add work --yes", "", "nothing to do", ""},
		{"rollback --yes", "", "put back", ""},
		{"profile remove work --name x --yes", "", "", "takes no settings"},
		{"profile remove work --dry-run", "", "This was a preview", ""},
	})
	if _, err := os.Stat(home + "/.claude-work/skills/unslop"); err != nil {
		t.Error(err)
	}
	os.WriteFile(home+"/.claude-work/login", []byte("x"), 0o600)
	out, err = pf(home, "profile remove work --yes", "")
	if err != nil || !strings.Contains(out, "  profiles = (empty)\n") || !strings.Contains(out, "you can delete:\n  ~/.claude-work\n  ~/.config/pathfinder/profiles/work\n") {
		t.Error(out, err)
	}
	if left, _ := os.ReadDir(home + "/.claude-work"); len(left) != 1 || readFile(home+"/.local/state/pathfinder/models/work.md") != "" {
		t.Error(left)
	}

	// The folder is there now, and pf did not make what is in it.
	tryAll(t, home, []try{
		{"profile add work --yes", "", "", "add --existing"},
		{"profile list", "", "For a second account", ""},
		{"profile add work", "n\nn\n", "Nothing changed.", ""},
		{"profile add work", "y\nn\n", "Claude Code (work): ~/.claude-work/settings.json (new file)", ""},
		{"profile add work --dry-run", "", "this folder was there before the profile", ""},
		{"profile add work", "n\ny\n", "To use it: pf profile add work --existing", ""},
		{"apply --yes", "", "To use it: pf profile add work --existing", ""},
	})
	if readFile(work) != "" {
		t.Error("pf used the folder without a yes")
	}
	tryAll(t, home, []try{{"profile add work --existing --yes", "", "Done.", ""}, {"apply --yes", "", "nothing to do", ""}})
	if readFile(home+"/.claude-work/login") != "x" || !strings.Contains(readFile(work), "--profile work") {
		t.Error(readFile(work))
	}
	// The next one goes after it, and the models of each have a file.
	tryAll(t, home, []try{{"profile add play --yes", "", "profiles = work,play", ""}, {"config set models.hard none --profile play", "", "hard", ""}, {"models", "", "Profile play", ""}, {"models --profile play", "", "hard    none", ""}})
	if one, two := readFile(home+"/.local/state/pathfinder/models/work.md"), readFile(home+"/.local/state/pathfinder/models/play.md"); one == two || !strings.Contains(two, "pf config set --profile play") {
		t.Errorf("%s\n%s", one, two)
	}
	tryAll(t, home, []try{{"uninstall --yes", "", "Claude Code (play)", ""}})
	if left, _ := os.ReadDir(home + "/.local/state/pathfinder"); len(left) > 0 {
		t.Error(left)
	}
}

// TestProfileWizard: "pf configure" can add a profile, and change the settings of one.
func TestProfileWizard(t *testing.T) {
	home := newHome(t, true)
	t.Setenv("ACCESSIBLE", "1")
	if out, err := asked(home, []string{"No Good", "work", "y"}, "configure", "profiles"); err != nil || !strings.Contains(out, "small letters") ||
		!strings.Contains(out, "pf configure --set profiles=work --yes") || !strings.Contains(out, "Done.") {
		t.Errorf("%v\n%s", err, out)
	}
	out, err := asked(home, []string{"1", "1", "0", "n"}, "configure", "--profile", "work")
	if err != nil || strings.Contains(out, "T3 Code") || strings.Contains(out, "Profiles ") || strings.Contains(out, "Hermes") {
		t.Errorf("%v\n%s", err, out)
	}
	out, err = asked(home, []string{"2", "", "", "y"}, "configure", "models", "--profile", "work")
	if err != nil || !strings.Contains(out, "pf configure --profile work --model hard=") || !strings.Contains(readFile(config.ProfilePath(home, "work")), "hard = ") ||
		strings.Contains(settingsOf(home), "hard") {
		t.Errorf("%v\n%s", err, out)
	}
}

// TestProfileHook: the hook of a profile uses that one's settings.
func TestProfileHook(t *testing.T) {
	home := newHome(t, false)
	os.MkdirAll(config.ProfileFolder(home, "work"), 0o755)
	os.MkdirAll(config.ProfileFolder(home, config.DefaultProfile), 0o755)
	os.WriteFile(config.Path(home), []byte("profiles = [\"work\"]\n[guard]\nroot = \"block\"\n"), 0o600)
	os.WriteFile(config.ProfilePath(home, "work"), []byte("[guard]\nroot = \"allow\"\n"), 0o600)
	for args, code := range map[string]int{"--agent claude": 2, "--agent claude --profile work": 0, "--profile default": 2, "--profile ../work": 2, "--profile gone": 2, "--profile": 2} {
		event := strings.NewReader(`{"tool_input": {"command": "sudo ls"}}`)
		if got := hook.Run("guard", strings.Fields(args), event); got.Exit != code {
			t.Errorf("%s: %+v", args, got)
		}
	}
}

// TestProfileCodex: Codex approves the hooks of each profile in that one's folder.
func TestProfileCodex(t *testing.T) {
	home := codexHome(t)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	expect(t, approved...)
	out, err := pf(home, "profile add work --yes", "")
	if err != nil || strings.Count(out, "runs a hook only after you approve it") != 1 || !strings.Contains(out, "Codex (work) runs a hook only after you approve it. pf approves these") {
		t.Error(out, err)
	}
	expect(t, approved...)
	t.Setenv("CODEX_HOME", home+"/.codex-work")
	var work []string
	for _, line := range approved {
		name, state, _ := strings.Cut(line, " ")
		work = append(work, name+" --agent codex --profile work "+state)
	}
	expect(t, work...)
	// From a session of the profile, the default one is still the default one.
	tryAll(t, home, []try{{"apply --yes", "", "nothing to do", ""}, {"apply --yes --overwrite codex/stop", "", "nothing to do", ""}, {"profile remove work --yes", "", "Done.", ""}})
	expect(t)
	if trust := readFile(home + "/.codex-work/trust.json"); trust != "{}" {
		t.Errorf("Codex still has %s", trust)
	}
	t.Setenv("CODEX_HOME", "")
	expect(t, approved...)

	// Codex makes folders when pf asks it something for the plan. That is not a change of the plan.
	os.MkdirAll(home+"/.codex-play", 0o755)
	os.WriteFile(home+"/.codex-play/auth.json", nil, 0o600)
	tryAll(t, home, []try{{"profile add play --skill context7 --existing --yes", "", "Done.", ""}, {"profile remove play --yes", "", "Done.", ""}})
	if left, _ := os.ReadDir(home + "/.codex-play/skills"); len(left) != 1 {
		t.Error(left)
	}
}
