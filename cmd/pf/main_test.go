package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/hook"
	"github.com/jzetterman/pathfinder/internal/setup"
)

// newHome is a home folder with Claude Code in it. ready puts the real pf in ~/.local/bin.
func newHome(t *testing.T, ready bool) string {
	home := t.TempDir()
	if ready { // before HOME changes, since Go keeps its modules there
		if out, err := exec.Command("go", "build", "-o", home+"/.local/bin/pf", ".").CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	t.Setenv("HOME", home)
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GROK_HOME", "PI_CODING_AGENT_DIR", "HERMES_HOME", "GROK_CLAUDE_HOOKS_ENABLED", "GROK_CLAUDE_AGENTS_ENABLED",
		"GROK_CLAUDE_SKILLS_ENABLED", "T3CODE_HOME"} {
		t.Setenv(name, "")
	}
	t.Setenv("PATH", "")
	os.Mkdir(home+"/.claude", 0o755)
	os.WriteFile(home+"/.claude/settings.json", []byte("{}\n"), 0o600)
	return home
}

// pf runs one command. answer is what a person types; with "" there is no terminal.
func pf(home, args, answer string) (out string, err error) {
	var b, log bytes.Buffer
	err = cli{home, strings.NewReader(answer), &b, &log, answer != ""}.run(strings.Fields(args))
	return log.String() + b.String(), err
}

type try struct{ args, answer, out, err string }

func tryAll(t *testing.T, home string, tries []try) {
	t.Helper()
	for _, c := range tries {
		out, err := pf(home, c.args, c.answer)
		if !strings.Contains(out, c.out) || c.out == "" && out != "" {
			t.Errorf("%s: printed %q", c.args, out)
		}
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s: %v", c.args, err)
		}
	}
}

func TestConfig(t *testing.T) {
	home := newHome(t, false)
	tryAll(t, home, []try{
		{"help", "", "usage: pf", ""},
		{"nonsense", "", "", "`pf nonsense`. To see what there is: pf help"},
		{"", "", short, ""},
		{"config get guard.root", "", "allow\n", ""},
		{"config set guard.root block", "", "", ""},
		{"config get guard.root", "", "block\n", ""},
		{"config set guard.root maybe", "", "", "allow, pkexec or block"},
		{"config set harnesses ,", "", "", ""},
		{"apply --dry-run", "", "none to set up", ""},
		{"config set harnesses claude", "", "", ""},
		{"config get", "", "harnesses = [\"claude\"]\n", ""},
	})
	// A file from a newer pf still gives the settings that the hooks use.
	os.WriteFile(home+"/.config/pathfinder/config.toml", []byte("new = 1\n[guard]\nroot = \"block\"\n"), 0o600)
	tryAll(t, home, []try{{"config get guard.root", "", "block\n", "no setting new"}, {"apply --yes", "", "", "no setting new"}})
}

// TestInstructions: a setting that changes the text says so, once there is a text to change.
func TestInstructions(t *testing.T) {
	home := newHome(t, true)
	const hint = "Run `pf apply` to update it"
	read := func() string { data, _ := os.ReadFile(home + "/.claude/CLAUDE.md"); return string(data) }
	if out, err := pf(home, "config set guard.root block", ""); err != nil || out != "" {
		t.Errorf("before the first apply: %q %v", out, err)
	}
	tryAll(t, home, []try{{"instructions", "", "Never run anything as root", ""}, {"apply --yes", "", "Done.", ""}})
	if out, _ := pf(home, "instructions", ""); out != read() || out == "" {
		t.Errorf("pf shows\n%s\nand writes\n%s", out, read())
	}
	tryAll(t, home, []try{{"config set instructions.name Ada", "", hint, ""}, {"apply --yes", "", "instructions   update", ""}})
	if !strings.Contains(read(), "- My name is Ada.\n") {
		t.Error(read())
	}
	if out, err := pf(home, "config set guard.signing on", ""); err != nil || out != "" {
		t.Errorf("a setting that the text does not have: %q %v", out, err)
	}
	tryAll(t, home, []try{{"config set instructions.enabled off", "", hint, ""}, {"instructions", "", "turned off", ""},
		{"apply --yes", "", "take out", ""}, {"apply --yes", "", "nothing to do", ""}})
	if _, err := os.Stat(home + "/.claude/CLAUDE.md"); err == nil {
		t.Error("the file that pf made stayed")
	}
	// The text calls no program, so it needs no pf in its place.
	tryAll(t, home, []try{{"config set instructions.enabled on", "", hint, ""}, {"apply --yes", "", "Done.", ""}})
	program, _ := os.ReadFile(home + "/.local/bin/pf")
	os.Remove(home + "/.local/bin/pf")
	os.WriteFile(home+"/.claude/CLAUDE.md", []byte(strings.Replace(read(), "Ada", "Bob", 1)), 0o600)
	tryAll(t, home, []try{{"apply --yes", "", "you changed it", "not there yet"}, {"apply --yes --overwrite claude/instructions", "", "Done.", ""},
		{"rollback --yes", "", "put back", ""}, {"rollback --yes", "", "no run to undo", ""}})
	os.WriteFile(home+"/.local/bin/pf", program, 0o755)
	tryAll(t, home, []try{{"apply --yes --overwrite claude/instructions", "", "Done.", ""},
		{"config set instructions.enabled off", "", hint, ""}, {"apply --yes", "", "take out", ""}})
	os.Remove(home + "/.local/bin/pf")
	tryAll(t, home, []try{{"rollback --yes", "", "put back", ""}})
	os.WriteFile(home+"/.local/bin/pf", program, 0o755)

	os.WriteFile(home+"/.config/pathfinder/AGENTS.md", []byte("<!-- pathfinder:end -->\n"), 0o600)
	tryAll(t, home, []try{{"instructions", "", "", "marks pf's own block"}, {"config set instructions.enabled on", "", "", ""},
		{"apply --yes", "", "skipped: pf cannot use your rules", "cannot change every file"}})
}

func TestSkills(t *testing.T) {
	home := newHome(t, true)
	hint := "Run `pf apply` to add skills"
	tryAll(t, home, []try{
		{"config set skills.context7 on", "", "", ""},
		{"apply --yes", "", "context7", ""},
		{"config set skills.unslop off", "", hint, ""},
		{"apply --yes", "", "unslop         take out\n  8 others stay as they are\n\nNo change:\n  Claude Code: ~/.claude/settings.json\n", ""},
		{"apply --yes --overwrite claude/unslop", "", "", "by your settings, pf does not add claude/unslop"},
		{"apply --yes --overwrite claude/correct", "", "nothing to do", ""},
		{"config set skills.nope on", "", "", "there is no setting"},
	})
	if data, _ := os.ReadFile(home + "/.claude/skills/context7/SKILL.md"); !strings.Contains(string(data), "ctx7@latest") {
		t.Errorf("got %s", data)
	}
}

func TestApply(t *testing.T) {
	home := newHome(t, true)
	file := func() string { data, _ := os.ReadFile(home + "/.claude/settings.json"); return string(data) }
	unchanged := func(when string) {
		t.Helper()
		if file() != "{}\n" {
			t.Fatalf("%s: got %s", when, file())
		}
	}
	tryAll(t, home, []try{
		{"rollback --yes", "", "no run to undo", ""},
		{"apply --dry-run", "", "write like a person\n\nThis was a preview", ""},
		{"apply", "", "add  ", "needs --yes"},
		{"apply", "n\n", "Nothing changed", ""},
		{"apply", "\n", "Nothing changed", ""},
		{"apply --overwrite claude/nope", "", "", "claude/stop"},
		{"apply now", "", "", "pf help"},
	})
	unchanged("before the yes")
	if _, err := os.Stat(home + "/.local/state/pathfinder"); err == nil {
		t.Error("a preview made pf's folder")
	}
	tryAll(t, home, []try{{"apply", "y\n", "Go on? [y/N] Done.", ""}, {"apply", "", "nothing to do", ""}})
	if strings.Count(file(), "pf hook") != 6 {
		t.Errorf("got %s", file())
	}
	tryAll(t, home, []try{{"rollback --dry-run", "", "take out", ""}, {"rollback --yes", "", "Done.", ""}})
	unchanged("after the rollback")

	// A file that pf cannot change makes the command fail, and the rollback can go on later.
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	ours := file()
	os.WriteFile(home+"/.claude/settings.json", []byte("{"), 0o600)
	tryAll(t, home, []try{{"apply --yes", "", "nothing to do", "cannot change every file"},
		{"rollback --yes", "", "keeps the record", "cannot change every file"}})
	os.WriteFile(home+"/.claude/settings.json", []byte(ours), 0o600)
	tryAll(t, home, []try{{"rollback --yes", "", "Done.", ""}})
	unchanged("after the second rollback")

	// Any other program in pf's place stops an apply, and not a rollback.
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	os.WriteFile(home+"/.local/bin/pf", []byte("#!/bin/sh\nexit 2\n"), 0o755)
	tryAll(t, home, []try{{"apply --yes", "", "No change:\n  Claude Code: ~/.claude/settings.json\n", "another program"},
		{"apply --dry-run", "", "No change:", "another program"}, {"rollback --yes", "", "Done.", ""}, {"apply --yes", "", "add", "another program"},
		{"apply --dry-run", "", "preview", "another program"}})
	unchanged("with another program")
}

// reader is a person who takes time to answer, while something else happens.
type reader func()

func (r reader) Read(p []byte) (int, error) { r(); return copy(p, "y\n"), nil }

// TestChangeWhileAsking: the yes is for the plan that the user saw.
func TestChangeWhileAsking(t *testing.T) {
	home := newHome(t, true)
	for content, want := range map[string]string{
		`{"theme": "dark"}`: "",
		`{"hooks": {"Stop": [{"hooks": [{"command": "pf hook stop"}]}]}}`: "changed since the plan",
	} {
		path := home + "/.claude/settings.json"
		os.WriteFile(path, []byte("{}\n"), 0o600)
		save := reader(func() { os.WriteFile(path, []byte(content), 0o600) })
		err := cli{home, save, &bytes.Buffer{}, &bytes.Buffer{}, true}.run([]string{"apply"})
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v", content, err)
		}
		if data, _ := os.ReadFile(path); want != "" && string(data) != content || !strings.HasPrefix(string(data), content[:10]) {
			t.Errorf("got %s", data)
		}
		if _, err := pf(home, "rollback --yes", ""); err != nil {
			t.Error(err)
		}
	}
	// Another program takes pf's place in the meantime.
	program, _ := os.ReadFile(home + "/.local/bin/pf")
	swap := reader(func() { os.WriteFile(home+"/.local/bin/pf", []byte("#!/bin/sh\nexit 2\n"), 0o755) })
	err := cli{home, swap, &bytes.Buffer{}, &bytes.Buffer{}, true}.run([]string{"apply"})
	if err == nil || !strings.Contains(err.Error(), "another program") {
		t.Errorf("another program: %v", err)
	}
	os.WriteFile(home+"/.local/bin/pf", program, 0o755)

	// Another pf starts a run in the meantime, and is cut off.
	other := reader(func() {
		os.MkdirAll(home+"/.local/state/pathfinder", 0o700)
		os.WriteFile(home+"/.local/state/pathfinder/run.json", []byte(`{"version": 1, "kind": "apply"}`), 0o600)
	})
	err = cli{home, other, &bytes.Buffer{}, &bytes.Buffer{}, true}.run([]string{"apply", "--overwrite", "claude/guard"})
	if err == nil || !strings.Contains(err.Error(), "another pf ran") {
		t.Errorf("another run: %v", err)
	}
}

// TestRunWhileAsking: another pf does a whole run in the meantime, and a rollback would undo that one.
func TestRunWhileAsking(t *testing.T) {
	home := newHome(t, true)
	name := func(name string) {
		if out, err := pf(home, "install --yes --harness claude --name "+name, ""); err != nil {
			t.Error(out, err)
		}
	}
	name("Ada")
	name("Bob")
	err := cli{home, reader(func() { name("Carol") }), &bytes.Buffer{}, &bytes.Buffer{}, true}.run([]string{"rollback"})
	if data, _ := os.ReadFile(home + "/.claude/CLAUDE.md"); err == nil || !strings.Contains(err.Error(), "changed since the plan") || !strings.Contains(string(data), "Carol") {
		t.Errorf("%v\n%s", err, data)
	}
}

// TestCutOff: the next command says that a run is not finished, and what to do.
func TestCutOff(t *testing.T) {
	home := newHome(t, true)
	state := home + "/.local/state/pathfinder/"
	settings := home + "/.claude/settings.json"
	// The last step of an apply is the rename to last.json.
	reopen := func() { os.Rename(state+"last.json", state+"run.json") }
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	reopen()
	tryAll(t, home, []try{
		{"config get hooks.check", "", "`pf apply` finishes it, and `pf rollback` undoes it", ""},
		{"apply --overwrite claude/stop", "", "", "not finished"},
		{"uninstall --yes", "", "", "the last apply is not finished"},
		{"apply", "", "This finishes it", "needs --yes"},
		{"rollback --dry-run", "", "The last apply is not finished. This undoes it", ""},
		{"apply --yes", "", "Done.", ""},
		{"apply", "", "nothing to do", ""},
	})
	ours, _ := os.ReadFile(settings)
	os.WriteFile(settings, []byte("{"), 0o600)
	tryAll(t, home, []try{
		{"rollback --yes", "", "pf keeps the record", "cannot change every file"},
		{"apply --yes", "", "", "`pf rollback --forget`"},
		{"rollback --yes", "", "This finishes it", "cannot change every file"},
		{"rollback --yes --forget", "", "Done, except", "cannot change every file"},
		{"rollback --yes", "", "no run to undo", ""},
	})
	os.WriteFile(settings, ours, 0o600)
	tryAll(t, home, []try{{"apply --yes", "", "No change:\n  Claude Code: ~/.claude/settings.json\n", ""}, {"apply --forget", "", "", "do not know those options"}})
	// Another program takes pf's place before the run is finished.
	os.WriteFile(settings, []byte("{}"), 0o600)
	tryAll(t, home, []try{{"uninstall --yes", "", "guard          out already", ""}, {"apply --yes", "", "Done.", ""}})
	reopen()
	os.WriteFile(home+"/.local/bin/pf", []byte("#!/bin/sh\nexit 2\n"), 0o755)
	tryAll(t, home, []try{{"apply --yes", "", "This finishes it", "another program"}, {"rollback --yes", "", "Done.", ""}})
}

func TestUninstall(t *testing.T) {
	home := newHome(t, true)
	tryAll(t, home, []try{
		{"config set skills.enabled off", "", "", ""},
		{"uninstall --yes", "", "nothing to do", ""},
		{"apply --yes", "", "Done.", ""},
		{"uninstall --dry-run", "", "take out", ""},
		{"uninstall", "", "take out", "needs --yes"},
		{"uninstall", "y\n", "Done.\nThe program itself is still here. To delete it: rm ~/.local/bin/pf\nYour settings and your own skills are still in ~/.config/pathfinder.", ""},
		{"rollback --yes", "", "no run to undo", ""},
	})
	if data, _ := os.ReadFile(home + "/.claude/settings.json"); string(data) != "{}\n" {
		t.Errorf("got %s", data)
	}
	if _, err := os.Stat(home + "/.local/state/pathfinder"); err == nil {
		t.Error("pf's folder stayed")
	}
	// It names no folder that is not there.
	os.RemoveAll(home + "/.config")
	if out, err := pf(home, "uninstall --yes", ""); err != nil || !strings.Contains(out, "rm ~/.local/bin/pf") || strings.Contains(out, ".config") {
		t.Errorf("%v\n%s", err, out)
	}
	tryAll(t, home, []try{{"config set skills.enabled off", "", "", ""}})
	// With no hook left, the records still go, and pf asks first.
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	os.WriteFile(home+"/.claude/settings.json", []byte("{}\n"), 0o600)
	tryAll(t, home, []try{{"uninstall", "", "there is no rollback", "needs --yes"}, {"uninstall --yes", "", "Done.", ""},
		{"uninstall", "", "nothing to do", ""}})
	// One file has no hook left, and pf cannot read the other one. Then the last run stays.
	os.Mkdir(home+"/.codex", 0o755)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	ours, _ := os.ReadFile(home + "/.claude/settings.json")
	os.WriteFile(home+"/.claude/settings.json", []byte("{}\n"), 0o600)
	os.WriteFile(home+"/.codex/hooks.json", []byte("{"), 0o600)
	os.Remove(home + "/.claude/CLAUDE.md")
	os.Remove(home + "/.codex/AGENTS.md")
	tryAll(t, home, []try{{"uninstall", "", "nothing to do", "cannot change every file"}})
	if _, err := os.Stat(home + "/.local/state/pathfinder/last.json"); err != nil {
		t.Error(err)
	}
	os.WriteFile(home+"/.claude/settings.json", ours, 0o600)
	tryAll(t, home, []try{{"uninstall", "", "The record of the last run goes too", "needs --yes"}})
	os.RemoveAll(home + "/.codex")
	tryAll(t, home, []try{{"uninstall --yes", "", "Done.", ""}})
	// A rollback gives up on a file in a folder that is read-only by now, and says so.
	if os.Getuid() != 0 {
		tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
		os.Chmod(home+"/.claude", 0o500)
		tryAll(t, home, []try{{"rollback --yes", "", "take out", "not finished"},
			{"rollback --yes --forget", "", "take out", "pf gave up on a file"}, {"rollback --yes", "", "no run to undo", ""}})
		os.Chmod(home+"/.claude", 0o700)
		tryAll(t, home, []try{{"uninstall --yes", "", "Done.", ""}})
		// An uninstall skips a file and then stops at another one. The rest does not have the first.
		os.Mkdir(home+"/.codex", 0o755)
		tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
		codex, _ := os.ReadFile(home + "/.codex/hooks.json")
		os.WriteFile(home+"/.codex/hooks.json", []byte("{"), 0o600)
		os.Chmod(home+"/.claude", 0o500)
		tryAll(t, home, []try{{"uninstall --yes", "", "skipped", "not finished"}})
		os.Chmod(home+"/.claude", 0o700)
		os.WriteFile(home+"/.codex/hooks.json", codex, 0o600)
		tryAll(t, home, []try{{"uninstall --yes", "", "Done.", "Run `pf uninstall` again"}, {"uninstall --yes", "", "Done.", ""}})
		os.RemoveAll(home + "/.codex")
	}
	// The user changed a hook, and another program took pf's place. The rest still goes.
	program, _ := os.ReadFile(home + "/.local/bin/pf")
	os.WriteFile(home+"/.local/bin/pf.old", program, 0o755)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	data, _ := os.ReadFile(home + "/.claude/settings.json")
	os.WriteFile(home+"/.claude/settings.json", bytes.Replace(data, []byte("600"), []byte("601"), 1), 0o600)
	os.WriteFile(home+"/.local/bin/pf", []byte("#!/bin/sh\nexit 2\n"), 0o755)
	tryAll(t, home, []try{{"uninstall --yes", "", "Some hooks still call pf", ""},
		{"uninstall --yes", "", "Some hooks still call pf", ""}})
	os.WriteFile(home+"/.local/bin/pf", program, 0o755)
	if out, err := pf(home, "uninstall --yes", ""); err != nil || !strings.Contains(out, "Some hooks still call pf") || strings.Contains(out, "rm ") {
		t.Errorf("pf says to delete a program that hooks still call: %v\n%s", err, out)
	}
	// A rollback that brings hooks back needs pf in its place.
	os.WriteFile(home+"/.claude/settings.json", []byte("{}\n"), 0o600)
	ours, _ = os.ReadFile(home + "/.local/bin/pf.old")
	os.WriteFile(home+"/.local/bin/pf", ours, 0o755)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}, {"config set harnesses ,", "", "Run `pf apply`", ""},
		{"apply --yes", "", "not in your settings any more", ""}})
	os.WriteFile(home+"/.local/bin/pf", []byte("#!/bin/sh\nexit 2\n"), 0o755)
	tryAll(t, home, []try{{"rollback --yes", "", "put back as it was", "another program"}})
	// Without a harness, an apply takes the hooks out, and also needs no pf.
	tryAll(t, home, []try{{"config set harnesses ,", "", "", ""}, {"apply", "", "none to set up", ""}})
}

// TestLockHeld: a second pf waits for the first, and does nothing when that takes too long.
func TestLockHeld(t *testing.T) {
	home := newHome(t, true)
	unlock, err := edit.Lock(home, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func(old time.Duration) { lockLimit = old }(lockLimit)
	lockLimit = 50 * time.Millisecond
	tryAll(t, home, []try{{"apply --yes", "", "add", "another pf is changing files"},
		{"config set guard.root block", "", "", "another pf is changing files"}})
	unlock()
	if unlock, err = edit.Lock(home, time.Second); err != nil {
		t.Error(err)
	} else {
		// An uninstall removes the file while others wait. Of those, still one at a time goes on.
		held := make(chan func())
		go func() { second, _ := edit.Lock(home, 5*time.Second); held <- second }()
		time.Sleep(50 * time.Millisecond)
		os.Remove(home + "/.local/state/pathfinder/lock")
		unlock()
		second := <-held
		if _, err := edit.Lock(home, 50*time.Millisecond); err == nil {
			t.Error("two locks at one time after an uninstall")
		}
		second()
	}
}

// TestSetTogether: two commands at one time must not lose a change.
func TestSetTogether(t *testing.T) {
	home := newHome(t, false)
	os.MkdirAll(home+"/.config/pathfinder", 0o755)
	os.WriteFile(home+"/.config/pathfinder/config.toml", []byte(strings.Repeat("# a long file\n", 20000)), 0o600)
	keys := []string{"guard.signing", "guard.checkouts", "guard.commit-text", "hooks.sync-main"}
	var wait sync.WaitGroup
	for _, key := range keys {
		wait.Go(func() {
			if _, err := pf(home, "config set "+key+" on", ""); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	out, _ := pf(home, "config get", "")
	for _, key := range keys {
		if want := fmt.Sprintf("%s = true\n", key); !strings.Contains(out, want) {
			t.Errorf("lost %q", want)
		}
	}
}

// TestReviewsInProject: a choice for a project counts in its worktrees and subfolders, and nowhere else.
func TestReviewsInProject(t *testing.T) {
	path, err := exec.LookPath("git")
	if err != nil {
		t.Skip(err)
	}
	tools := "PATH=" + os.Getenv("PATH")
	home, bin := newHome(t, true), t.TempDir()
	os.Symlink(path, bin+"/git")
	t.Setenv("PATH", bin) // no agents of this machine
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command(path, append([]string{"-c", "user.name=a", "-c", "user.email=a@b", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), tools) // git submodule is a shell script
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	app, tree, bare := home+"/code/app", home+"/trees/one", home+"/bare"
	git("init", "-q", app)
	git("-C", app, "commit", "-q", "--allow-empty", "-m", "x")
	git("-C", app, "worktree", "add", "-q", tree)
	git("clone", "-q", "--bare", app, bare+".git")
	git("-C", bare+".git", "worktree", "add", "-q", "-b", "two", bare)
	git("-C", app, "-c", "protocol.file.allow=always", "submodule", "add", "-q", bare+".git", "sub")
	os.MkdirAll(app+"/deep/er", 0o755)
	in := func(folder, want string) {
		t.Helper()
		t.Chdir(folder)
		tryAll(t, home, []try{{"config get --project reviews.start", "", want + "\n", ""}})
	}
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	in(app, "ask")
	t.Chdir(tree)
	tryAll(t, home, []try{{"config set --project reviews.start always", "", "Run `pf apply` to update it.\nreviews.start is always in ~/code/app, also in its worktrees.\n", ""}})
	for folder, want := range map[string]string{app: "always", tree: "always", app + "/deep/er": "always", home: "ask", bare: "ask"} {
		in(folder, want)
	}
	in(app+"/sub", "ask") // a repo of its own
	os.MkdirAll(home+"/plain", 0o755)
	in(home+"/plain", "ask")
	tryAll(t, home, []try{{"config set --project reviews.start always", "", "", "pf config add reviews.always-in ~/plain"}})
	// A home folder can be a link, and Git gives the real path.
	link := t.TempDir() + "/home"
	os.Symlink(home, link)
	t.Chdir(app)
	if out, err := pf(link, "config set --project reviews.start always", ""); err != nil || !strings.Contains(out, "always in ~/code/app,") {
		t.Errorf("%v\n%s", err, out)
	}
	t.Chdir(bare)
	tryAll(t, home, []try{{"config set reviews.start always --project", "", "is always in ~/bare.git", ""}})
	in(bare, "always")
	const nobody = "models.review is none, so no agent starts a review."
	tryAll(t, home, []try{{"config set models.review none", "", "you turned it off", ""}, {"config set --project reviews.start always", "", nobody, ""},
		{"config set reviews.start always", "", nobody, ""}, {"config set reviews.start ask", "", "", ""}, {"config set models.review auto", "", "none yet", ""}})
	tryAll(t, home, []try{
		{"config set --project guard.root block", "", "", "Only that setting"}, {"config set --project reviews.start never", "", "", "use ask or always"},
		{"config get --project", "", "", "pf config get --project reviews.start"}, {"config remove reviews.always-in ~/bare.git", "", "", ""},
	})
	in(bare, "ask")
	// A profile with a start of its own follows the choice for a project. One with lists of its own does not, and pf says so.
	tryAll(t, home, []try{{"profile add work --yes", "", "Done.", ""}, {"config set --profile work reviews.start always", "", "", ""},
		{"config set --profile default reviews.start always", "", "", ""}, {"config get --project reviews.start --profile work", "", "always\n", ""}})
	in(bare, "always")
	tryAll(t, home, []try{{"config set --project reviews.start ask", "", "is ask in ~/bare.git", ""}, {"config get --project reviews.start --profile work", "", "ask\n", ""}})
	in(bare, "ask")
	tryAll(t, home, []try{{"config set --profile work reviews.ask-in ~/other", "", "", ""}, {"config set --project reviews.start ask", "",
		"In the profile work it is still always, since that has projects of its own. To change it there: pf config set --profile work --project reviews.start ask\n", ""},
		{"config set --profile work --project reviews.start ask", "", "is ask in ~/bare.git", ""}, {"config get --project reviews.start --profile work", "", "ask\n", ""}})
}

// TestModels runs the commands that pick a model.
func TestModels(t *testing.T) {
	home := newHome(t, true)
	folder := home + "/.claude/cache/model-catalog"
	offer := func(ids ...string) {
		var list []string
		for _, id := range ids {
			list = append(list, `{"id": "`+id+`", "runtime": {"effort_levels": ["high"]}}`)
		}
		os.MkdirAll(folder, 0o755)
		os.WriteFile(folder+"/a-cc.json", []byte(`{"fetchedAt": 1, "catalog": {"surface": "cc", "config": {"models": [`+strings.Join(list, ",")+`]}}}`), 0o600)
	}
	offer("claude-opus-5-5")
	file := home + "/.local/state/pathfinder/models.md"
	tryAll(t, home, []try{{"apply --dry-run", "", "This was a preview", ""}})
	if _, err := os.Stat(file); err == nil {
		t.Error("a preview wrote the models")
	}
	tryAll(t, home, []try{{"apply --yes", "", "hard    claude  claude-opus-5-5  high", ""}})
	offer("claude-opus-5-5", "claude-opus-5-6")
	tryAll(t, home, []try{
		{"apply --yes", "", "claude-opus-5-6  high  was claude-opus-5-5", ""},
		{"models", "", "claude: opus 5.6 (list of", ""},
		{"config set models.review claude/claude-opus-5-5", "", "review  claude  claude-opus-5-5  default", ""},
		{"config set models.review claude//opus", "", "", `such as "codex/sol high"`},
		{"config set models.review opus", "", "", `such as "codex/sol high"`},
		{"config get models.review", "", "claude/claude-opus-5-5", ""},
		{"config add models.review claude/opus high", "", "default  was claude-opus-5-6\nreview  claude  claude-opus-5-6  high\n", ""},
		{"config remove models.review claude/opus", "", "review  claude  claude-opus-5-5  default", ""},
		{"config remove models.review claude/opus", "", "", "It has: claude/claude-opus-5-5"},
		{"config add models.review", "", "", "pf help"},
		{"config add guard.paths ~/a ~/b", "", "", "pf help"},
		{"config add guard.paths ~/a", "", "", ""},
		{"config set hooks.check off", "", "", ""},
		{"config set guard.banned-models opus", "", "hard    none", ""},
		{"config set guard.banned-models ,", "", "hard    claude  claude-opus-5-6", ""},
	})
	if text, _ := os.ReadFile(file); !strings.Contains(string(text), "| review | claude | `claude-opus-5-5` | default |") {
		t.Errorf("got %s", text)
	}

	settings := home + "/.config/pathfinder/config.toml"
	good, _ := os.ReadFile(settings)
	os.WriteFile(settings, []byte(strings.Replace(string(good), "claude/claude-opus-5-5", "opus", 1)), 0o600)
	before, _ := os.ReadFile(file)
	tryAll(t, home, []try{{"models", "", "", `models.review is "opus"`}})
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("a mistake in the settings changed a job: %s", after)
	}
	os.WriteFile(settings, good, 0o600)

	tryAll(t, home, []try{{"uninstall --yes", "", "Done.", ""}, {"models", "", "claude-opus-5-6", ""},
		{"uninstall", "", "pf's own records go too", "needs --yes"}, {"uninstall --yes", "", "Done.", ""}})
	if _, err := os.Stat(home + "/.local/state/pathfinder"); err == nil {
		t.Error("the uninstall left something")
	}
	os.MkdirAll(home+"/.local/state/pathfinder", 0o700) // a first update that was cut off
	os.WriteFile(file, nil, 0o600)
	tryAll(t, home, []try{{"uninstall", "", "pf's own records go too", "needs --yes"}})
}

// TestHookNames: pf allows a call for a hook that it does not know, so a wrong name is silent.
func TestHookNames(t *testing.T) {
	for _, part := range setup.Parts("") {
		if _, name, _ := strings.Cut(part, "/"); name != "instructions" && name != "pathfinder" && part != "hermes/plugins.enabled" && !slices.Contains(config.SkillNames(), name) && !hook.Known(name) {
			t.Errorf("pf has no hook %s", name)
		}
	}
}

// TestSessionStart runs the hook as a harness does.
func TestSessionStart(t *testing.T) {
	home := newHome(t, true)
	offer := func(models string) {
		os.MkdirAll(home+"/.codex", 0o755)
		os.WriteFile(home+"/.codex/models_cache.json", []byte(`{"models": [`+models+`]}`), 0o600)
	}
	one := func(id string) string {
		return `{"slug": "` + id + `", "visibility": "list", "supported_reasoning_levels": [{"effort": "high"}]}`
	}
	start := func() string {
		t.Helper()
		cmd := exec.Command(home+"/.local/bin/pf", "hook", "session-start", "--agent", "claude")
		cmd.Stdin = strings.NewReader(`{"hook_event_name": "SessionStart", "source": "startup"}`)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%v: %s", err, out)
		}
		if len(out) == 0 {
			return ""
		}
		var got map[string]string
		if err := json.Unmarshal(out, &got); err != nil || len(got) != 1 {
			t.Errorf("%v: %s", err, out)
		}
		return got["systemMessage"]
	}
	want := func(parts ...string) {
		t.Helper()
		got := start()
		for _, part := range parts {
			if !strings.Contains(got, part) {
				t.Errorf("no %q in %q", part, got)
			}
		}
		if len(parts) == 0 && got != "" {
			t.Errorf("got %q", got)
		}
	}
	state := home + "/.local/state/pathfinder"

	offer(one("gpt-6.1-sol"))
	want() // pf is not in use yet, or not any more
	if _, err := os.Stat(state); err == nil {
		t.Error("the hook made pf's folder")
	}
	tryAll(t, home, []try{{"config set harnesses codex", "", "", ""}, {"config set models.quick none", "", "gpt-6.1-sol", ""}})
	want()
	offer(one("gpt-6.1-sol") + "," + one("gpt-6.2-sol"))
	tryAll(t, home, []try{{"config get hooks.models", "", "true\n", ""}, {"config set hooks.models off", "", "", ""}})
	want()
	tryAll(t, home, []try{{"config set hooks.models on", "", "", ""}})
	unlock, err := edit.Lock(home, 0)
	if err != nil {
		t.Fatal(err)
	}
	want() // another pf is busy
	unlock()
	want("pathfinder: hard now uses gpt-6.2-sol (was gpt-6.1-sol). To go back: pf config set models.hard \"codex/gpt-6.1-sol high\"\nreview now")
	want() // once is enough
	if text, _ := os.ReadFile(state + "/models.md"); !strings.Contains(string(text), "`gpt-6.2-sol`") {
		t.Errorf("got %s", text)
	}

	offer(one("gpt-6.2-sol") + "," + one("gpt-7-nova"))
	want("Codex has a new family, nova 7. To use it for a job: pf config set models.hard codex/nova")
	want()

	// A mistake in the settings shows, and moves no job.
	offer(one("gpt-6.3-sol"))
	file := home + "/.config/pathfinder/config.toml"
	good, _ := os.ReadFile(file)
	os.WriteFile(file, append([]byte("nonsense = 1\n"), good...), 0o600)
	cmd := exec.Command(home+"/.local/bin/pf", "hook", "session-start")
	if out, _ := cmd.CombinedOutput(); cmd.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), "nonsense") {
		t.Errorf("got %s", out)
	}
	os.WriteFile(file, good, 0o600)
	want("hard now uses gpt-6.3-sol")

	// Antigravity shows nothing at the start of a session, so the turn that starts right after it has the message.
	offer(one("gpt-6.4-sol"))
	var out []byte
	for _, name := range []string{"session-start", "turn-start"} {
		cmd := exec.Command(home+"/.local/bin/pf", "hook", name, "--agent", "antigravity")
		cmd.Stdin = strings.NewReader(`{"conversationId": "s", "rootConversationId": "s", "cwd": "` + home + `"}`)
		if out, err = cmd.CombinedOutput(); err != nil || (len(out) > 0) != (name == "turn-start") {
			t.Errorf("%s: %v: %s", name, err, out)
		}
	}
	if !strings.Contains(string(out), "hard now uses gpt-6.4-sol") {
		t.Errorf("got %s", out)
	}
}
