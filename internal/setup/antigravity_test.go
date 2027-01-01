package setup

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
)

const (
	agyFolder = "/.gemini/config/plugins/pathfinder"
	agyRules  = "/.gemini/GEMINI.md"
)

func agyOnly() config.Config {
	cfg := only("antigravity", "unslop")
	cfg.Instructions.Enabled = true
	return cfg
}

// TestAntigravityCallsEachHook: the plugin has its own list, since Antigravity has other events and tools.
func TestAntigravityCallsEachHook(t *testing.T) {
	var file map[string]map[string][]struct {
		Hooks   []command `json:"hooks"`
		Command string    `json:"command"`
		Timeout int       `json:"timeout"`
	}
	if err := json.Unmarshal([]byte(antigravityHooks), &file); err != nil || !json.Valid([]byte(antigravityManifest)) {
		t.Fatal(err)
	}
	var calls, want []string
	for event, entries := range file[extension] {
		for _, entry := range entries {
			for _, c := range append(entry.Hooks, command{Command: entry.Command, Timeout: entry.Timeout}) {
				if c.Command != "" {
					calls = append(calls, fmt.Sprint(event, " ", c.Command, " ", c.Timeout))
				}
			}
		}
	}
	events := map[string]string{"UserPromptSubmit": "PreInvocation"}
	for _, hook := range hooks {
		event := hook.event
		if other := events[event]; other != "" {
			event = other
		}
		want = append(want, fmt.Sprint(event, " ", hookCommand(hook.name, "antigravity"), " ", hook.timeout))
	}
	slices.Sort(calls)
	slices.Sort(want)
	if !slices.Equal(calls, want) {
		t.Errorf("the plugin calls\n%s\nnot\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestAntigravity(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a new one": nil,
		"one in use": {agyRules[1:]: "# Mine\n", ".gemini/config/hooks.json": "{\"mine\": 3}", ".gemini/config/plugins/mine/plugin.json": "{}",
			".gemini/config/config.json": `{"plugins": {"pathfinder": {"enabled": true}}}`},
	} {
		start := func() string { return home(t, files) }
		dir := start()
		before := tree(t, dir)
		j := apply(t, dir, agyOnly(), "")
		if j.has(t, "Antigravity: ~/.gemini/config/plugins\n  pathfinder     add  calls the hooks\n"); !j.Calls || text(dir+agyFolder+"/hooks.json") != antigravityHooks ||
			text(dir+agyFolder+"/plugin.json") != antigravityManifest || !strings.Contains(text(dir+agyRules), "pathfinder:begin") ||
			text(dir+"/.agents/skills/unslop/SKILL.md") == "" || strings.Contains(j.Text, "turned") {
			t.Errorf("%s: calls: %v\n%s", name, j.Calls, j.Text)
		}
		after := tree(t, dir)
		if j := apply(t, dir, agyOnly(), ""); j.Changes != 0 || !j.Calls {
			t.Errorf("%s: a second run: %d changes, calls: %v\n%s", name, j.Changes, j.Calls, j.Text)
		}
		undo(t, dir)
		same(t, name+", undone", tree(t, dir), before)
		apply(t, dir, agyOnly(), "")
		if j := uninstall(t, dir); len(j.Left()) > 0 || j.Calls {
			t.Errorf("%s: left %v, calls: %v", name, j.Left(), j.Calls)
		}
		same(t, name+", uninstalled", tree(t, dir), before)

		for n := 1; ; n++ {
			dir := start()
			if !cut(t, n, func() (*Job, error) { return Plan(dir, agyOnly(), "") }) {
				break
			}
			if open(t, dir) == "" {
				continue
			}
			resume(t, dir)
			same(t, fmt.Sprintf("%s: stopped at %d", name, n), tree(t, dir), after)
			undo(t, dir)
			same(t, fmt.Sprintf("%s: stopped at %d, undone", name, n), tree(t, dir), before)
		}
	}
}

func TestAntigravityFound(t *testing.T) {
	auto := config.Default()
	dir := home(t, map[string]string{".gemini/settings.json": "{}"}) // the Gemini CLI has that folder too
	apply(t, dir, auto, "")
	if _, err := os.Stat(dir + agyFolder); err == nil {
		t.Error("it is not on this machine")
	}
	write(t, dir+"/.gemini/config/config.json", "{}")
	apply(t, dir, auto, "").has(t, "Antigravity: ~/.gemini/config/plugins")
}

// TestAntigravityTurnedOff: a user turns the plugin off with Antigravity, which keeps that outside of the plugin.
func TestAntigravityTurnedOff(t *testing.T) {
	dir := home(t, nil)
	apply(t, dir, agyOnly(), "")
	settings := dir + "/.gemini/config/config.json"
	write(t, settings, `{"plugins": {"pathfinder": {"enabled": false}}}`)
	j := apply(t, dir, agyOnly(), "")
	if j.has(t, "agy plugin enable pathfinder"); j.Changes != 0 {
		t.Errorf("%d changes", j.Changes)
	}
	uninstall(t, dir)
	apply(t, dir, agyOnly(), "").has(t, "pathfinder     add", "agy plugin enable pathfinder")
	write(t, settings, "[")
	if j := apply(t, dir, agyOnly(), ""); strings.Contains(j.Text, "agy plugin") {
		t.Error(j.Text)
	}
}

// TestAntigravityPluginOfYours: one that the user changed is theirs, and still calls pf after an uninstall.
func TestAntigravityPluginOfYours(t *testing.T) {
	dir := home(t, nil)
	apply(t, dir, agyOnly(), "")
	mine := strings.Replace(antigravityHooks, "600", "60", 1)
	write(t, dir+agyFolder+"/hooks.json", mine)
	apply(t, dir, agyOnly(), "").has(t, "pf apply --overwrite antigravity/pathfinder")
	if j := uninstall(t, dir); text(dir+agyFolder+"/hooks.json") != mine || !slices.Equal(j.Left(), []string{dir + agyFolder}) {
		t.Errorf("left %v", j.Left())
	}
}
