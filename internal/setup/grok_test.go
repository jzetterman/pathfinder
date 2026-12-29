package setup

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestGrokGetsEachPartOnce: Grok reads the parts in ~/.claude too, unless the user turned that off.
func TestGrokGetsEachPartOnce(t *testing.T) {
	const all = "hooks instructions skills"
	off := func(cells ...string) string {
		return "[compat.claude]\n" + strings.Join(cells, " = false\n") + " = false\n"
	}
	for name, c := range map[string]struct {
		harnesses, grok string
		env             [2]string
		own             string // what Grok gets for itself
	}{
		"alone":                 {harnesses: "grok", own: all},
		"with Codex":            {harnesses: "codex,grok", own: all},
		"with Claude Code":      {harnesses: "claude,grok"},
		"all three":             {harnesses: "claude,codex,grok"},
		"auto":                  {harnesses: "auto"},
		"hooks off":             {harnesses: "claude,grok", grok: off("hooks"), own: "hooks"},
		"instructions off":      {harnesses: "claude,grok", grok: off("agents"), own: "instructions"},
		"skills off":            {harnesses: "claude,grok", grok: off("skills"), own: "skills"},
		"all off":               {harnesses: "claude,grok", grok: off("skills", "hooks", "agents"), own: all},
		"another folder off":    {harnesses: "claude,grok", grok: off("rules", "mcps")},
		"off in the session":    {harnesses: "claude,grok", env: [2]string{"GROK_CLAUDE_HOOKS_ENABLED", "0"}, own: "hooks"},
		"on in the session":     {harnesses: "claude,grok", grok: off("hooks"), env: [2]string{"GROK_CLAUDE_HOOKS_ENABLED", "true"}},
		"Claude Code elsewhere": {harnesses: "claude,grok", env: [2]string{"CLAUDE_CONFIG_DIR", "elsewhere"}, own: all},
		"Claude Code there":     {harnesses: "claude,grok", env: [2]string{"CLAUDE_CONFIG_DIR", "link"}},
		"broken, alone":         {harnesses: "grok", grok: "[", own: all},
	} {
		t.Run(name, func(t *testing.T) {
			dir := home(t, map[string]string{claudeFile: mine, ".grok/config.toml": c.grok})
			os.Symlink(".claude", dir+"/link")
			if c.env[0] == "CLAUDE_CONFIG_DIR" {
				c.env[1] = dir + "/" + c.env[1]
			}
			if c.env[0] != "" {
				t.Setenv(c.env[0], c.env[1])
			}
			before := tree(t, dir)
			cfg := only(c.harnesses, "unslop")
			cfg.Instructions.Enabled = true
			j := apply(t, dir, cfg, "")
			var own []string
			for _, part := range []struct {
				name string
				is   bool
			}{
				{"hooks", strings.Count(text(dir+"/"+grokFile), "--agent grok") == len(hooks)},
				{"instructions", strings.Contains(text(dir+"/"+grokRules), "pathfinder:begin")},
				{"skills", text(dir+"/.agents/skills/unslop/SKILL.md") != "" && !strings.Contains(c.harnesses, "codex") || strings.Contains(j.Text, "Grok: ~/.agents/skills")},
			} {
				if part.is {
					own = append(own, part.name)
				}
			}
			if got := strings.Join(own, " "); got != c.own {
				t.Errorf("Grok gets %q, not %q\n%s", got, c.own, j.Text)
			}
			if !strings.Contains(j.Text, "until you say yes") {
				t.Errorf("no word about trust in\n%s", j.Text)
			}
			if again, err := Plan(dir, cfg, ""); err != nil || again.Changes != 0 {
				t.Errorf("a second run changes something: %v\n%s", err, again.Text)
			}
			uninstall(t, dir)
			same(t, "out", tree(t, dir), before)
		})
	}
}

// TestGrokThenClaude: when Claude Code comes later, Grok's own parts go, also when the run stops halfway.
func TestGrokThenClaude(t *testing.T) {
	alone, with := only("grok", "unslop"), only("claude,grok", "unslop")
	alone.Instructions.Enabled, with.Instructions.Enabled = true, true
	start := func() string {
		dir := home(t, map[string]string{".grok/config.toml": "", ".grok/hooks/mine.json": mine})
		apply(t, dir, alone, "")
		return dir
	}
	dir := start()
	before := tree(t, dir)
	apply(t, dir, with, "").has(t, "~/.grok/hooks/pathfinder.json (Grok gets this from Claude Code now) (pf made this file and deletes it)",
		"Grok reads Claude Code's hooks, instructions and skills here")
	after := tree(t, dir)
	for _, gone := range []string{grokFile, grokRules, ".agents"} {
		if _, err := os.Stat(dir + "/" + gone); err == nil {
			t.Errorf("%s stayed", gone)
		}
	}
	for n := 1; ; n++ {
		stop := func() bool { return cut(t, n, func() (*Job, error) { return Plan(dir, with, "") }) }
		if dir = start(); !stop() {
			break
		}
		if open(t, dir) != "" {
			resume(t, dir)
		}
		same(t, fmt.Sprintf("stopped at %d and finished", n), tree(t, dir), after)
		undo(t, dir)
		same(t, fmt.Sprintf("stopped at %d, finished and undone", n), tree(t, dir), before)
		if dir = start(); stop() {
			undo(t, dir)
			same(t, fmt.Sprintf("stopped at %d and undone", n), tree(t, dir), before)
		}
	}
	apply(t, dir, alone, "") // and back
	same(t, "back", tree(t, dir), before)

	auto := only("auto", "unslop")
	auto.Instructions.Enabled = true
	apply(t, dir, auto, "")
	same(t, "with auto, before Claude Code is there", tree(t, dir), before)
	write(t, dir+"/.claude/x", "")
	if apply(t, dir, auto, ""); text(dir+"/"+grokFile)+text(dir+"/"+grokRules)+text(dir+"/.agents/skills/unslop/SKILL.md") != "" {
		t.Error("with auto, Grok's own parts stayed")
	}
}

// TestGrokYourSkill: Grok takes a skill from the shared folder before one in ~/.claude.
func TestGrokYourSkill(t *testing.T) {
	const yours = ".claude/skills/unslop/SKILL.md"
	dir := home(t, map[string]string{yours: "mine", ".grok/x": ""})
	apply(t, dir, only("grok", "unslop"), "").has(t, "unslop         "+string(Taken))
	write(t, dir+"/.grok/config.toml", "compat.claude.skills = false") // Grok does not see it
	apply(t, dir, only("grok", "unslop"), "").has(t, "unslop         add")
	uninstall(t, dir)

	os.RemoveAll(dir + "/.claude/skills") // one of pf's there is not the user's
	write(t, dir+"/.grok/config.toml", "")
	apply(t, dir, only("claude,grok", "unslop"), "")
	apply(t, dir, only("grok", "unslop"), "").has(t, "unslop         add", "unslop         take out")
}

// TestGrokBrokenSettings: pf cannot tell what Grok reads, so it leaves Grok as it is.
func TestGrokBrokenSettings(t *testing.T) {
	dir := home(t, map[string]string{".grok/x": ""})
	apply(t, dir, only("grok", "unslop"), "")
	before := tree(t, dir)
	for _, broken := range []string{"[compat", "compat = 3"} {
		write(t, dir+"/.grok/config.toml", broken)
		j := apply(t, dir, only("claude,grok", "unslop"), "")
		if j.has(t, "Grok: ~/.grok/config.toml\n  skipped: "); !j.Skipped || text(dir+"/"+grokFile) != before["/"+grokFile] {
			t.Errorf("got\n%s", j.Text)
		}
		undo(t, dir)
	}
}
