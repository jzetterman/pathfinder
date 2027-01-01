package setup

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
)

const (
	piHooks = "/.pi/agent/extensions/pathfinder/index.ts"
	piRules = "/.pi/agent/AGENTS.md"
)

func piOnly() config.Config {
	cfg := only("pi", "unslop")
	cfg.Instructions.Enabled = true
	return cfg
}

// TestPiCallsEachHook: the extension has its own list of the hooks, since Pi has other events.
func TestPiCallsEachHook(t *testing.T) {
	var calls, want []string
	for _, m := range regexp.MustCompile(`call\("([a-z-]+)", (\d+), ctx`).FindAllStringSubmatch(piExtension, -1) {
		calls = append(calls, m[1]+" "+m[2])
	}
	for _, hook := range hooks {
		want = append(want, fmt.Sprint(hook.name, " ", hook.timeout))
	}
	slices.Sort(calls)
	calls = slices.Compact(calls)
	slices.Sort(want)
	if !slices.Equal(calls, want) {
		t.Errorf("the extension calls %v, not %v", calls, want)
	}
}

func TestPi(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a new Pi":  nil,
		"Pi in use": {piRules[1:]: "# Mine\n", ".pi/agent/extensions/mine.ts": "x", ".pi/agent/skills/mine/SKILL.md": "x"},
	} {
		start := func() string { return home(t, files) }
		dir := start()
		before := tree(t, dir)
		j := apply(t, dir, piOnly(), "")
		if j.has(t, "Pi: ~/.pi/agent/extensions\n  pathfinder     add  calls the hooks\n"); !j.Calls || text(dir+piHooks) != piExtension ||
			!strings.Contains(text(dir+piRules), "pathfinder:begin") || text(dir+"/.agents/skills/unslop/SKILL.md") == "" {
			t.Errorf("%s: calls: %v\n%s", name, j.Calls, j.Text)
		}
		after := tree(t, dir)
		if j := apply(t, dir, piOnly(), ""); j.Changes != 0 || !j.Calls {
			t.Errorf("%s: a second run: %d changes, calls: %v\n%s", name, j.Changes, j.Calls, j.Text)
		}
		undo(t, dir)
		same(t, name+", undone", tree(t, dir), before)
		apply(t, dir, piOnly(), "")
		if j := uninstall(t, dir); len(j.Left()) > 0 || j.Calls {
			t.Errorf("%s: left %v, calls: %v", name, j.Left(), j.Calls)
		}
		same(t, name+", uninstalled", tree(t, dir), before)

		apply(t, dir, piOnly(), "")
		apply(t, dir, only("claude"), "").has(t, "~/.pi/agent/extensions\n  pathfinder     take out")
		if _, err := os.Stat(dir + piHooks); err == nil {
			t.Errorf("%s: Pi is out of the settings, and the extension stayed", name)
		}

		steps := 0
		for n := 1; ; n++ {
			dir := start()
			if !cut(t, n, func() (*Job, error) { return Plan(dir, piOnly(), "") }) {
				break
			}
			steps++
			if open(t, dir) == "" {
				continue
			}
			if j := resume(t, dir); !j.Calls {
				t.Errorf("%s: stopped at %d: the rest calls nothing", name, n)
			}
			same(t, fmt.Sprintf("%s: stopped at %d", name, n), tree(t, dir), after)
			undo(t, dir)
			same(t, fmt.Sprintf("%s: stopped at %d, undone", name, n), tree(t, dir), before)
		}
		if steps < 5 {
			t.Errorf("%s: only %d steps", name, steps)
		}
	}
}

// TestPiWithoutSkills: the extension is no skill, so it does not go with them. A machine can have it without a note.
func TestPiWithoutSkills(t *testing.T) {
	dir := home(t, nil)
	apply(t, dir, piOnly(), "")
	bare := only("pi")
	bare.Skills.Enabled = false
	apply(t, dir, bare, "")
	if text(dir+piHooks) != piExtension || text(dir+"/.agents/skills/unslop/SKILL.md") != "" {
		t.Error("the extension went, or the skill stayed")
	}
	os.RemoveAll(state(dir, ""))
	if uninstall(t, dir); text(dir+piHooks) != "" {
		t.Error("the extension stayed")
	}
}

// TestPiExtensionOfYours: one that the user changed is theirs, and still calls pf after an uninstall.
func TestPiExtensionOfYours(t *testing.T) {
	dir := home(t, nil)
	mine := piExtension + "// mine\n"
	apply(t, dir, piOnly(), "")
	write(t, dir+piHooks, mine)
	apply(t, dir, piOnly(), "").has(t, "pathfinder     "+string(Changed), "pf apply --overwrite pi/pathfinder")
	if j := apply(t, dir, piOnly(), "pi/pathfinder"); text(dir+piHooks) != piExtension || j.Changes != 1 {
		t.Errorf("not overwritten:\n%s", j.Text)
	}
	undo(t, dir)
	if text(dir+piHooks) != mine {
		t.Error("the user's own did not come back")
	}
	left := []string{dir + "/.pi/agent/extensions/pathfinder"}
	apply(t, dir, only("claude"), "") // pf forgets it
	if j := uninstall(t, dir); text(dir+piHooks) != mine || !slices.Equal(j.Left(), left) {
		t.Errorf("left %v", j.Left())
	}
	apply(t, dir, piOnly(), "")
	if j := uninstall(t, dir); !slices.Equal(j.Left(), left) {
		t.Errorf("left %v", j.Left())
	}
	write(t, dir+piHooks, "something else")
	if j := uninstall(t, dir); len(j.Left()) > 0 {
		t.Errorf("left %v", j.Left())
	}
	for _, part := range []string{"pi/pathfinder", "pi/instructions", "pi/unslop"} {
		if !slices.Contains(Parts(""), part) {
			t.Errorf("no part %s", part)
		}
	}
	if slices.Contains(Parts(""), "pi/guard") || slices.Contains(Parts(""), "codex/pathfinder") {
		t.Error(Parts(""))
	}
}

// TestPiRules: Pi reads one file, the first that is there.
func TestPiRules(t *testing.T) {
	for name, c := range map[string]struct {
		files []string
		want  string
	}{
		"none":            {nil, "AGENTS.md"},
		"CLAUDE.md":       {[]string{"CLAUDE.md"}, "CLAUDE.md"},
		"both":            {[]string{"CLAUDE.md", "AGENTS.md"}, "AGENTS.md"},
		"in capitals":     {[]string{"CLAUDE.md", "AGENTS.MD"}, "AGENTS.MD"},
		"with a stand-in": {[]string{"AGENTS.override.md"}, "AGENTS.md"},
	} {
		files := map[string]string{}
		for _, file := range c.files {
			files[".pi/agent/"+file] = "" // Pi counts an empty one too
		}
		dir := home(t, files)
		before := tree(t, dir)
		j := apply(t, dir, piOnly(), "")
		if !strings.Contains(text(dir+"/.pi/agent/"+c.want), "pathfinder:begin") {
			t.Errorf("%s: not in %s\n%s", name, c.want, j.Text)
		}
		if got := strings.Contains(j.Text, "in place of this file"); got != (name == "with a stand-in") {
			t.Errorf("%s: a word about the other file: %v", name, got)
		}
		uninstall(t, dir)
		same(t, name, tree(t, dir), before)
	}
}

// TestPiNextToGrok: Grok gets the skills from Claude Code, and Pi does not.
func TestPiNextToGrok(t *testing.T) {
	for _, harnesses := range []string{"claude,grok,pi", "claude,pi,grok", "claude,grok"} {
		dir := home(t, nil)
		for range 2 {
			apply(t, dir, only(harnesses, "unslop"), "")
			if got := text(dir+"/.agents/skills/unslop/SKILL.md") != ""; got != strings.Contains(harnesses, "pi") {
				t.Errorf("%s: the shared folder has the skill: %v", harnesses, got)
			}
		}
	}
}

// TestTwoPis: each folder of Pi has its own extension, and an uninstall finds both.
func TestTwoPis(t *testing.T) {
	dir := home(t, nil)
	before := tree(t, dir)
	apply(t, dir, piOnly(), "")
	t.Setenv("PI_CODING_AGENT_DIR", dir+"/other")
	apply(t, dir, piOnly(), "")
	if text(dir+piHooks) != piExtension || text(dir+"/other/extensions/pathfinder/index.ts") != piExtension {
		t.Error("one of them has no extension")
	}
	t.Setenv("PI_CODING_AGENT_DIR", "~/other") // Pi reads that too
	if j := apply(t, dir, piOnly(), ""); j.Changes != 0 {
		t.Errorf("another folder:\n%s", j.Text)
	}
	uninstall(t, dir)
	same(t, "both", tree(t, dir), before)
}
