package hook_test

import (
	"strings"
	"testing"
)

// TestProfileGuard: an agent stays in the profile of its session.
func TestProfileGuard(t *testing.T) {
	const two = "profiles = [\"work\", \"play\"]\n"
	inWork := func(m *machine) {
		for name, folder := range map[string]string{"CLAUDE_CONFIG_DIR": "/.claude", "CODEX_HOME": "/.codex", "GROK_HOME": "/.grok", "PI_CODING_AGENT_DIR": "/.pi/agent", "HERMES_HOME": "/.hermes"} {
			m.env[name] = m.home + folder + "-work"
		}
	}
	check := func(m *machine, profile, want, why string, commands ...string) {
		t.Helper()
		for _, command := range commands {
			got := m.guard(strings.ReplaceAll(command, "HERE", m.home), "--agent", "claude", "--profile", profile)
			if got.code != exits[want] || !strings.Contains(got.err, why) {
				t.Errorf("%s in %s: want %s, got %d %s", command, profile, want, got.code, got.err)
			}
		}
	}
	m := newMachine(t, two)
	inWork(m)
	check(m, "work", "deny", "ask them to run: pf claude default", "pf claude", "pf claude default", "~/.local/bin/pf claude -p x", "cd x && pf claude mcp list")
	check(m, "work", "deny", "ask them to run: pf codex play", "pf codex play exec x", "env A=1 pf codex play")
	check(m, "work", "deny", "is the folder of the profile default", "CLAUDE_CONFIG_DIR=~/.claude claude", "export CODEX_HOME=HERE/.codex", "CLAUDE_CONFIG_DIR= claude", "env GROK_HOME=$HOME/.grok/ ls",
		"X=~/.claude; CLAUDE_CONFIG_DIR=$X claude", "cd ~; CLAUDE_CONFIG_DIR=HERE/x/../.claude claude")
	check(m, "work", "deny", "is the folder of the profile play", "CODEX_HOME=~/.codex-play codex")
	check(m, "work", "deny", "Without CLAUDE_CONFIG_DIR", "unset CLAUDE_CONFIG_DIR", "env -u CLAUDE_CONFIG_DIR claude", "export -n CLAUDE_CONFIG_DIR")
	check(m, "work", "deny", "Run it as: pf codex work", "env -i codex exec x")
	check(m, "work", "deny", "Antigravity has only the default one", "agy -p x")
	check(m, "work", "deny", "Hermes has only the default one", "env -i hermes-acp")
	check(m, "work", "allow", "", "claude -p x", "codex exec x", "pf claude work -p x", "pi x", "agy --version", "CODEX_HOME=~/.codex-work codex", "CODEX_HOME=$CODEX_HOME codex", "CODEX_HOME=/tmp/x codex",
		"pf apply --dry-run", "pf profile list", "echo pf claude", "env -i ls", "unset FOO", "A=~/.claude ls", "ls ~/.claude", "grep CLAUDE_CONFIG_DIR= x")
	if got := m.hook("guard", obj{"tool_input": obj{"command": "CODEX_HOME=../.codex codex"}}, "--profile", "work"); got.code != 2 {
		t.Error("a folder from here", got)
	}

	// Without the launcher, only one of the variables is there.
	delete(m.env, "CODEX_HOME")
	check(m, "work", "deny", "Run it as: pf codex work", "codex exec x")
	check(m, "work", "allow", "", "claude -p x", "codex --version", "CODEX_HOME=/tmp/x codex exec x")

	// The default profile has no variables.
	m = newMachine(t, two)
	check(m, "default", "deny", "ask them to run: pf claude work", "pf claude work", "pf claude work -p x")
	check(m, "default", "deny", "is the folder of the profile work", "CLAUDE_CONFIG_DIR=~/.claude-work claude", "export GROK_HOME=$HOME/.grok-work")
	check(m, "default", "allow", "", "claude", "pf claude", "pf claude default", "pf claude worker", "agy -p x", "env -i claude", "unset CODEX_HOME", "CODEX_HOME=/tmp/x codex", "CODEX_HOME=~/.codex codex", "CODEX_HOME= codex")
	m.env["CODEX_HOME"] = m.home + "/.codex-work"
	check(m, "default", "deny", "Run it as: pf codex default", "codex exec x")

	// In the home folder, Claude Code in work also calls the hooks of the default profile.
	inWork(m)
	if got := m.guard("codex exec x", "--agent", "claude"); got.code != 0 {
		t.Error(got.err)
	}
	if got := m.guard("pf claude", "--agent", "claude"); got.code != 2 {
		t.Error("the hook does not know its profile")
	}

	// The rule can be off, and with one profile there is nothing to keep apart.
	m = newMachine(t, two+"[guard]\nprofiles = false\n")
	check(m, "default", "allow", "", "pf claude work", "CLAUDE_CONFIG_DIR=~/.claude-work claude")
	m = newMachine(t, "")
	check(m, "default", "allow", "", "pf claude work", "CLAUDE_CONFIG_DIR=~/.claude-work claude")
	// A session goes on after its profile is gone.
	inWork(m)
	check(m, "work", "deny", "of the profile default", "pf claude", "CLAUDE_CONFIG_DIR=~/.claude claude")
	check(m, "work", "allow", "", "claude -p x", "pf claude work")
}
