package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
)

// TestLaunch starts a stand-in for each agent through the program itself.
func TestLaunch(t *testing.T) {
	home := newHome(t, true)
	for _, name := range []string{"claude", "codex"} {
		script := "#!/bin/sh\n[ \"$1\" = fail ] && exit 7\necho \"$0 $# $*|$CLAUDE_CONFIG_DIR|$CODEX_HOME|$ANTHROPIC_API_KEY|$KEPT\"\n"
		if err := os.WriteFile(home+"/.local/bin/"+name, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	start := func(folder string, args ...string) (string, int) {
		t.Helper()
		cmd := exec.Command(home+"/.local/bin/pf", args...)
		cmd.Dir, cmd.Env = folder, append(os.Environ(), "PATH="+home+"/.local/bin", "ANTHROPIC_API_KEY=secret", "KEPT=yes")
		out, _ := cmd.CombinedOutput()
		return strings.ReplaceAll(string(out), home, "~"), cmd.ProcessState.ExitCode()
	}
	elsewhere := home + "/.local"
	expect := func(want string, args ...string) {
		t.Helper()
		if out, code := start(elsewhere, args...); out != want+"\n" || code != 0 {
			t.Errorf("%q: %d %s", args, code, out)
		}
	}
	refuse := func(want string, args ...string) {
		t.Helper()
		if out, code := start(elsewhere, args...); !strings.Contains(out, want) || code != 1 || strings.Contains(out, "|") {
			t.Errorf("%q: %d %s", args, code, out)
		}
	}
	expect("~/.local/bin/claude 0 ||||yes", "claude")
	expect("~/.local/bin/claude 2 work a b||||yes", "claude", "work", "a b") // there is no such profile
	refuse("grok is not on your PATH", "grok")

	tryAll(t, home, []try{{"config set harnesses claude,codex", "", "", ""}, {"profile add work --yes", "", "in this profile. It asks you to sign in the first time:\n  pf claude work\n  pf codex work\n", ""}})
	expect("~/.local/bin/claude 0 |~/.claude-work|~/.codex-work||yes", "claude", "work")
	expect("~/.local/bin/codex 3 exec -m a b|~/.claude-work|~/.codex-work||yes", "codex", "work", "exec", "-m", "a b")
	expect("~/.local/bin/claude 1 work||||yes", "claude", "default", "work")
	expect("~/.local/bin/claude 2 -p work||||yes", "claude", "-p", "work")
	refuse("the settings of the profile work leave Grok out. To add it: pf configure harnesses --profile work", "grok", "work")
	if _, code := start(elsewhere, "claude", "work", "fail"); code != 7 {
		t.Errorf("the agent's own exit code became %d", code)
	}

	// Without the guard in its file, the agent starts, and pf says so.
	hooks := readFile(home + "/.claude-work/settings.json")
	os.WriteFile(home+"/.claude-work/settings.json", []byte("{}"), 0o600)
	if out, code := start(elsewhere, "claude", "work"); code != 0 || !strings.Contains(out, "|~/.claude-work|") || !strings.HasPrefix(out, "pf: the guard is not in ~/.claude-work/settings.json any more") {
		t.Error(code, out)
	}
	expect("~/.local/bin/claude 0 ||||yes", "claude")
	os.WriteFile(home+"/.claude-work/settings.json", []byte(hooks), 0o600)

	// In the home folder, an agent takes the folder of the default profile for the project's.
	os.MkdirAll(home+"/plain/sub", 0o755)
	os.MkdirAll(home+"/repo/.git", 0o755)
	const no = "the project here is your home folder, so Claude Code would also use ~/.claude,"
	check := func(folder, args string, stops bool) {
		t.Helper()
		out, code := start(home+folder, strings.Fields(args)...)
		if stops != strings.Contains(out, no) || stops != (code == 1) || stops == strings.Contains(out, "|yes") {
			t.Errorf("%s in ~%s: %d %s", args, folder, code, out)
		}
	}
	check("", "claude work", true)
	check("", "claude work -p x", true)
	check("", "claude work auth login", false)
	check("", "claude", false)
	check("/plain/sub", "claude work", false)
	os.Mkdir(home+"/.git", 0o755) // as for dotfiles
	check("/plain/sub", "claude work", true)
	check("/repo", "claude work", false)
	os.Remove(home + "/.git")

	// With a mistake in the settings, pf cannot tell a profile from another word.
	good := readFile(config.Path(home))
	os.WriteFile(config.Path(home), []byte("profiles = [\"work\"\n"), 0o600)
	refuse("config.toml", "claude", "work")
	if out, code := start(elsewhere, "claude", "-p", "x"); code != 0 || !strings.Contains(out, "config.toml") || !strings.Contains(out, "2 -p x|||") {
		t.Error(code, out)
	}
	os.WriteFile(config.Path(home), []byte(good+"[guard]\nnope = 1\n"), 0o600)
	if out, code := start(elsewhere, "claude", "work"); code != 0 || !strings.Contains(out, "|~/.claude-work|") {
		t.Error(code, out)
	}
	os.WriteFile(config.Path(home), []byte(good), 0o600)

	// A profile that pf has not set up yet has no guard, and one that is gone is not the default one.
	tryAll(t, home, []try{{"config set profiles work,play", "", "set up these", ""}})
	refuse("pf has not set up Claude Code in the profile play yet. To do that: pf profile add play", "claude", "play")
	tryAll(t, home, []try{{"config set harnesses auto", "", "set up these", ""}})
	refuse("pf has not set up Grok in the profile play yet", "grok", "play")
	os.WriteFile(home+"/.claude-work/login", nil, 0o600)
	tryAll(t, home, []try{{"config set profiles work", "", "set up these", ""}, {"profile remove work --yes", "", "Done.", ""}})
	refuse("there is no profile \"work\"", "claude", "work", "x")
	refuse("pf claude default work x", "claude", "work", "x")
}

// TestLaunchTells names the variables that stay behind, and not what is in them.
func TestLaunchTells(t *testing.T) {
	home := newHome(t, false)
	t.Setenv("ANTHROPIC_API_KEY", "secret")
	os.Mkdir(home+"/bin", 0o755)
	os.WriteFile(home+"/bin/claude", []byte("no program"), 0o755)
	t.Setenv("PATH", home+"/bin")
	out, err := pf(home, "claude", "a person is there")
	if err == nil || !strings.Contains(err.Error(), "could not start") || !strings.Contains(out, "ANTHROPIC_API_KEY") || strings.Contains(out, "secret") {
		t.Error(out, err)
	}
	if out, _ := pf(home, "claude", ""); strings.Contains(out, "ANTHROPIC_API_KEY") {
		t.Error("a script gets a message")
	}
}
