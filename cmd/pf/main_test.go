package main

import (
	"os"
	"strings"
	"testing"
)

// TestCommands runs the commands one after another, as a user would.
func TestCommands(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	os.Mkdir(home+"/.claude", 0o755)
	os.WriteFile(home+"/.claude/settings.json", []byte("{}\n"), 0o600)
	for _, c := range []struct{ args, out, err string }{
		{"help", "usage: pf", ""},
		{"nonsense", "", "usage: pf"},
		{"config get guard.root", "allow\n", ""},
		{"config set guard.root block", "", ""},
		{"config get guard.root", "block\n", ""},
		{"config set guard.root maybe", "", "allow, pkexec or block"},
		{"config set harnesses claude", "", ""},
		{"config get", "harnesses = [\"claude\"]\n", ""},
		{"apply", "", "--dry-run"},
		{"apply --dry-run", "Claude Code: ~/.claude/settings.json\n  guard       add\n", "not there yet"},
		{"config set harnesses ,", "", ""},
		{"apply --dry-run", "No harness", ""},
	} {
		out, err := run(strings.Fields(c.args))
		if !strings.HasPrefix(out, c.out) || c.out == "" && out != "" {
			t.Errorf("%s: printed %q", c.args, out)
		}
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s: %v", c.args, err)
		}
	}
	if data, _ := os.ReadFile(home + "/.claude/settings.json"); string(data) != "{}\n" {
		t.Errorf("the preview wrote %s", data)
	}
	// A file from a newer pf still gives the settings that the hooks use.
	os.WriteFile(home+"/.config/pathfinder/config.toml", []byte("new = 1\n[guard]\nroot = \"block\"\n"), 0o600)
	if out, err := run([]string{"config", "get", "guard.root"}); out != "block\n" || err == nil {
		t.Errorf("got %q, %v", out, err)
	}
}
