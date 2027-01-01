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
		"Profile work\n", "Done.\n", "  pf claude work\n"} {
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
		{"profile add work", "n\ny\n", "Use it? [y/N] Nothing changed.\n", ""},
		{"profile list", "", "For a second account", ""},
		{"profile add work", "y\nn\n", "Claude Code (work): ~/.claude-work/settings.json (new file)", ""},
		{"profile add work --dry-run", "", "this folder was there before the profile", ""},
		{"config set profiles work", "", "set up these profiles", ""},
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
	tryAll(t, home, []try{{"profile add play --yes", "", "profiles = work,play", ""}, {"config set models.hard none --profile play", "", "hard", ""}, {"models", "", "Profile play", ""}, {"models --profile play", "", "hard    none", ""},
		{"config add models.review claude/nova", "", "Profile play\n", ""}, {"config set models.review auto", "", "Profile play\n", ""}})
	if one, two := readFile(home+"/.local/state/pathfinder/models/work.md"), readFile(home+"/.local/state/pathfinder/models/play.md"); one == two || !strings.Contains(two, "pf config set --profile play") {
		t.Errorf("%s\n%s", one, two)
	}
	tryAll(t, home, []try{{"uninstall --yes", "", "Claude Code (play)", ""}})
	if left, _ := os.ReadDir(home + "/.local/state/pathfinder"); len(left) > 0 {
		t.Error(left)
	}
}

// TestProfileBack: a rollback puts the list of profiles back too.
func TestProfileBack(t *testing.T) {
	home := newHome(t, true)
	work, shared := home+"/.claude-work/settings.json", config.Path(home)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}, {"config set hooks.check off", "", "", ""}, {"profile add work --yes", "", "Done.", ""}})
	with := readFile(shared)
	tryAll(t, home, []try{{"rollback --yes", "", "Settings: ~/.config/pathfinder/config.toml\n  profiles = (empty)\n", ""}, {"config get profiles", "", "", ""}, {"apply --yes", "", "nothing to do", ""},
		{"profile add work --yes", "", "Done.", ""}, {"profile remove work --yes", "", "Done.", ""}, {"rollback --yes", "", "  profiles = work\n", ""}})
	if readFile(shared) != with || !strings.Contains(readFile(work), "--profile work") || readFile(home+"/.local/state/pathfinder/models/work.md") == "" {
		t.Error(readFile(shared), readFile(work))
	}
	// Also when the run changes no file of an agent, and only once the settings can be read.
	tryAll(t, home, []try{{"profile add home --harness , --yes", "", "Done.", ""}})
	list := readFile(shared)
	os.WriteFile(shared, []byte(list+"[unfinished"), 0o600)
	tryAll(t, home, []try{{"rollback --yes", "", "", "Fix it and try again"}})
	os.WriteFile(shared, []byte(list), 0o600)
	tryAll(t, home, []try{{"rollback --yes", "", "  profiles = work\n", ""}})
	if readFile(shared) != with || !strings.Contains(readFile(work), "--profile work") {
		t.Error(readFile(shared))
	}
	// A later change of the list is the user's.
	tryAll(t, home, []try{{"profile remove work --yes", "", "Done.", ""}, {"config set profiles play", "", "set up", ""}, {"rollback --yes", "", "put back", ""}, {"config get profiles", "", "play\n", ""}})
}

// TestProfileBackKeeps: a rollback leaves the other settings that the same run saved.
func TestProfileBackKeeps(t *testing.T) {
	home := newHome(t, true)
	tryAll(t, home, []try{{"configure --set profiles=work --harness claude --name Ada --yes", "", "Done.", ""}, {"rollback --yes", "", "  profiles = (empty)\n", ""},
		{"config get instructions.name", "", "Ada\n", ""}, {"config get profiles", "", "", ""}})
}

// TestProfileModelsGo: a rollback of a profile takes its models too, also when pf has added nothing to a harness.
func TestProfileModelsGo(t *testing.T) {
	home := newHome(t, true)
	tryAll(t, home, []try{{"config set harnesses ,", "", "", ""}, {"profile add work --yes", "", "Done.", ""}})
	file := home + "/.local/state/pathfinder/models/work.md"
	if readFile(file) == "" {
		t.Error("no models")
	}
	if tryAll(t, home, []try{{"rollback --yes", "", "Done.", ""}}); readFile(file) != "" {
		t.Error("the models are still there")
	}
}

// TestProfileNoStart: an add that cannot save its record leaves nothing, so a rollback cannot take back an older run in its place.
func TestProfileNoStart(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write everywhere")
	}
	home := newHome(t, true)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	state := home + "/.local/state/pathfinder"
	os.Chmod(state, 0o500)
	defer os.Chmod(state, 0o700)
	if out, err := pf(home, "profile add work --name Ada --yes", ""); err == nil || readFile(config.Path(home))+readFile(config.ProfilePath(home, "work"))+readFile(home+"/.claude-work/settings.json") != "" {
		t.Error(out, err)
	}
}

// TestProfileExisting: a yes counts for the profile that it names.
func TestProfileExisting(t *testing.T) {
	home := newHome(t, true)
	for _, name := range []string{"work", "play"} {
		os.MkdirAll(home+"/.claude-"+name, 0o755)
		os.WriteFile(home+"/.claude-"+name+"/login", nil, 0o600)
	}
	tryAll(t, home, []try{{"config set profiles play,home", "", "", ""}, {"profile add home --yes", "", "Done.", ""}, {"profile add work --existing --yes", "", "pf profile add play --existing", ""}})
	if readFile(home+"/.claude-play/settings.json") != "" || readFile(home+"/.claude-work/settings.json") == "" {
		t.Error("the yes was for work only")
	}
	tryAll(t, home, []try{{"apply --existing --yes", "", "Claude Code (play): ~/.claude-play/settings.json", ""}})
}

// TestProfileFiles: the file of a profile is not the shared one, and a change of any settings file stops the run.
func TestProfileFiles(t *testing.T) {
	home := codexHome(t)
	tryAll(t, home, []try{{"profile add work --yes", "", "Done.", ""}, {"config set --profile work t3 off", "", "", "not settings of one profile"}})
	t.Setenv("FAKE_CODEX", "someone types")
	before := readFile(home + "/.codex-work/AGENTS.md")
	tryAll(t, home, []try{{"configure --profile work --name Ada --yes", "", "instructions.name = Ada", "your settings changed since the plan"}})
	if readFile(config.ProfilePath(home, "work")) != "" || readFile(home+"/.codex-work/AGENTS.md") != before {
		t.Error("pf did not stop")
	}
	os.MkdirAll(config.ProfileFolder(home, "work"), 0o755)
	os.Symlink(config.Path(home), config.ProfilePath(home, "work"))
	if err := os.Remove(config.ProfilePath(home, "work")); err != nil {
		t.Error(err)
	}
	os.MkdirAll(config.ProfileFolder(home, "play"), 0o755)
	os.WriteFile(config.ProfilePath(home, "play"), nil, 0o600)
	os.Symlink(config.ProfilePath(home, "play"), config.ProfilePath(home, "work"))
	tryAll(t, home, []try{{"config set profiles work,play", "", "set up these", ""}, {"configure --profile work --name Ada --yes", "", "", "are one file, through a link"}})
	os.Remove(config.ProfilePath(home, "work"))
	os.Symlink(config.Path(home), config.ProfilePath(home, "work"))
	tryAll(t, home, []try{{"config set --profile work guard.root block", "", "", "Remove that link"}, {"profile add work --name Ada --yes", "", "", "Remove that link"}})
	if text := readFile(config.Path(home)); strings.Contains(text, "Ada") || strings.Contains(text, "block") {
		t.Error(text)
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
	out, err = asked(home, []string{"2", "", "0", "", "y"}, "configure", "models", "--profile", "work")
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
