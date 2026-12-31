package hook_test

import (
	"strings"
	"testing"
)

// TestT3Guard: an agent hands no work to an agent of another profile in T3 Code.
func TestT3Guard(t *testing.T) {
	const entries = `{"providerInstances": {
		"claudeAgent_work": {"driver": "claudeAgent", "config": {"binaryPath": "HOME/.local/state/pathfinder/t3/claude-work", "homePath": "HOME/.claude-work"}},
		"codex_work": {"driver": "codex", "config": {"binaryPath": "HOME/.local/state/pathfinder/t3/codex-work"}},
		"mine": {"driver": "codex", "config": {"homePath": "HOME/.codex-work"}},
		"shadow": {"driver": "codex", "config": {"homePath": "HOME/.codex-work", "shadowHomePath": "HOME/.codex"}},
		"variable": {"driver": "claudeAgent", "environment": [{"name": "CLAUDE_CONFIG_DIR", "value": "HOME/.claude-work"}]},
		"unknown": {"driver": "codex", "config": {"homePath": "HOME/other"}},
		"antigravity": {"driver": "antigravity", "enabled": true}}}`
	target := func(pairs ...string) obj {
		to := obj{}
		for i := 0; i < len(pairs); i += 2 {
			to[pairs[i]] = pairs[i+1]
		}
		return obj{"task": "x", "target": to}
	}
	id := func(name string) obj { return target("providerInstanceId", name) }
	pick := func(name string) obj { return obj{"modelSelection": obj{"instanceId": name, "model": "m"}} }
	start := func(config, file string) *machine {
		m := newMachine(t, config)
		m.write(m.home+"/.t3/userdata/settings.json", strings.ReplaceAll(file, "HOME", m.home))
		m.write(m.home+"/.t3/userdata/environment-id", "here\n")
		return m
	}
	check := func(m *machine, agent, profile, why string, inputs ...obj) {
		t.Helper()
		for _, input := range inputs {
			got := m.hook("guard", obj{"tool_name": "mcp__t3-code__x", "tool_input": input}, "--agent", agent, "--profile", profile)
			if got.code != exits[map[bool]string{true: "allow", false: "deny"}[why == ""]] || !strings.Contains(got.err, why) {
				t.Errorf("%v for %s in %s: %d %s", input, agent, profile, got.code, got.err)
			}
		}
	}
	const two = "profiles = [\"work\", \"play\"]\n"
	m := start(two, entries)
	check(m, "claude", "work", "is an agent of the profile default, with its account. Name one of your own profile: claudeAgent_work, codex_work, mine, variable.",
		id("claudeAgent"), id("codex"), id("shadow"), id("antigravity"), id("gone"), pick("codex"),
		obj{"threads": []any{obj{"title": "a"}, pick("claudeAgent")}}, target("providerInstanceId", "codex", "driverKind", "codex"), target("providerInstanceId", "codex", "environmentId", "here"))
	check(m, "claude", "work", "", obj{}, target(), obj{"target": "x", "threads": "y", "modelSelection": 1}, obj{"threads": []any{"x", pick("mine")}},
		id("claudeAgent_work"), id("codex_work"), id("mine"), id("variable"), id("unknown"), pick("codex_work"), target("model", "m"))
	check(m, "claude", "default", "is an agent of the profile work, with its account. Name one of your own profile: antigravity, claudeAgent, codex, shadow.",
		id("claudeAgent_work"), id("codex_work"), id("mine"), id("variable"), pick("mine"))
	check(m, "claude", "default", "", id("claudeAgent"), id("codex"), id("shadow"), id("antigravity"), id("unknown"), id("gone"))

	// Only the name of the agent: T3 takes the session's own entry if it is the same agent, and else any.
	check(m, "claude", "work", "with only driverKind", target("driverKind", "codex"))
	check(m, "codex", "work", "with only driverKind", target("driverKind", "claudeAgent"), target("driverKind", "antigravity"))
	check(m, "claude", "default", "with only driverKind", target("driverKind", "codex"))
	check(m, "claude", "work", "", target("driverKind", "claudeAgent"), target("driverKind", "none"))
	check(m, "claude", "default", "", target("driverKind", "claudeAgent"), target("driverKind", "antigravity"))

	// One that is off is no choice for T3, and none to name.
	m = start(two, strings.Replace(entries, `"mine": {`, `"codex": {"driver": "codex", "enabled": false}, "mine": {"enabled": false, `, 1))
	check(m, "claude", "work", "", target("driverKind", "claudeAgent"))
	check(m, "claude", "work", "own profile: claudeAgent_work, codex_work, variable.", id("codex"))
	check(m, "claude", "work", "with only driverKind", target("driverKind", "codex")) // shadow is still on
	m = start(two, strings.Replace(strings.Replace(entries, `"mine": {`, `"codex": {"driver": "codex", "enabled": false}, "mine": {`, 1), `"shadow": {`, `"shadow": {"enabled": false, `, 1))
	check(m, "claude", "work", "", target("driverKind", "codex"))

	// A tool of another server can have the same words. Grok puts the name of the tool next to what it gets.
	m = start(two, entries)
	for tool, code := range map[string]int{"mcp__other__run": 0, "mcp__t3_notes__add": 0, "mcp__t3-code__delegate_task": 2, "mcp__t3_code__delegate_task": 2, "mcp__t3_code_direct__delegate_task": 2, "delegate_task": 2} {
		for _, event := range []obj{{"tool_name": tool, "tool_input": id("codex_work")}, {"tool_name": "use_tool", "tool_input": obj{"tool_name": tool, "tool_input": id("codex_work")}}} {
			if got := m.hook("guard", event, "--agent", "claude", "--profile", "default"); got.code != code {
				t.Errorf("%v: %d %s", event, got.code, got.err)
			}
		}
	}

	// pf cannot see the entries of another machine, but it knows its own names.
	there := func(name string) obj { return target("providerInstanceId", name, "environmentId", "there") }
	check(m, "claude", "work", "of the profile default", there("codex"), there("mine"), obj{"environmentId": "there", "modelSelection": obj{"instanceId": "mine"}})
	check(m, "claude", "work", "of the profile play", there("codex_play"))
	check(m, "claude", "work", "", there("codex_work"))
	check(m, "claude", "default", "of the profile work", there("codex_work"))
	check(m, "claude", "default", "", there("codex"), there("mine"))

	// Without entries of its own profile, and with a file that pf cannot read.
	for _, file := range []string{"{}", "{broken", ""} {
		m = start(two, file)
		check(m, "claude", "work", "T3 Code has no entry of this profile. Ask the user.", id("codex"))
		check(m, "claude", "work", "", id("codex_work"))
		check(m, "claude", "default", "of the profile work", id("codex_work"))
	}
	m = start(two, `{"providerInstances": {"x": {"driver": "codex", "config": {"homePath": "/other"}}}}`)
	check(m, "claude", "default", "", target("driverKind", "codex"))
	// The rule can be off, and with one profile there is nothing to keep apart.
	for _, config := range []string{two + "[guard]\nprofiles = false\n", ""} {
		check(start(config, entries), "claude", "default", "", id("codex_work"), id("mine"))
	}
}
