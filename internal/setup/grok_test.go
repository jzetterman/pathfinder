package setup

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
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
		"on in the session, off in the file, skills": {harnesses: "claude,grok", grok: off("skills"), env: [2]string{"GROK_CLAUDE_SKILLS_ENABLED", "on"}},
		"broken, alone": {harnesses: "grok", grok: "[", own: all},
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
	everyCase(t)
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

// TestGrokFromElsewhere: the user copied Grok's files from another machine.
func TestGrokFromElsewhere(t *testing.T) {
	alone, with := only("grok"), only("claude,grok")
	alone.Instructions.Enabled, with.Instructions.Enabled = true, true
	dir := home(t, nil)
	apply(t, dir, alone, "")
	dir = home(t, map[string]string{grokFile: text(dir + "/" + grokFile), grokRules: "# Mine\n\n" + text(dir+"/"+grokRules)})
	before := tree(t, dir)
	apply(t, dir, with, "").has(t, "~/.grok/hooks/pathfinder.json (Grok gets this from Claude Code now)")
	if text(dir+"/"+grokFile) != "{}\n" || strings.TrimSpace(text(dir+"/"+grokRules)) != "# Mine" {
		t.Errorf("Grok has its own parts too:\n%s\n%s", text(dir+"/"+grokFile), text(dir+"/"+grokRules))
	}
	if j, _ := Plan(dir, with, ""); j.Changes != 0 {
		t.Error(j.Text)
	}
	undo(t, dir)
	same(t, "undone", tree(t, dir), before)

	dir = home(t, map[string]string{codexRules: "# Mine\n"}) // the file is Codex's too, so the block stays
	link(t, dir+"/"+codexRules, dir+"/"+grokRules)
	three := only("claude,codex,grok")
	three.Instructions.Enabled = true
	for range 2 {
		if apply(t, dir, three, ""); !strings.Contains(text(dir+"/"+codexRules), "pathfinder:begin") {
			t.Error("Codex lost its instructions")
		}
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

// TestGrokBrokenSettings: Grok then reads nothing of Claude Code's.
func TestGrokBrokenSettings(t *testing.T) {
	dir := home(t, map[string]string{".grok/x": ""})
	for _, broken := range []string{"[compat", "compat = 3"} {
		write(t, dir+"/.grok/config.toml", broken)
		j := apply(t, dir, only("claude,grok", "unslop"), "")
		if j.has(t, "Grok: ~/.grok/config.toml\n  note: it is not valid"); text(dir+"/"+grokFile) == "" || text(dir+"/.agents/skills/unslop/SKILL.md") == "" {
			t.Errorf("Grok has too little:\n%s", j.Text)
		}
		write(t, dir+"/.grok/config.toml", "")
		if apply(t, dir, only("claude,grok", "unslop"), ""); text(dir+"/"+grokFile) != "" {
			t.Error("Grok has the hooks twice")
		}
	}
}

// TestGrokLooksAtTheFiles: what counts is what Claude Code's folder has after the run, not what the settings say.
func TestGrokLooksAtTheFiles(t *testing.T) {
	const skill = "/.claude/skills/unslop/SKILL.md"
	grok, both := only("grok", "unslop"), only("claude,grok", "unslop")
	grok.Instructions.Enabled, both.Instructions.Enabled = true, true
	own := func(dir string) string {
		return fmt.Sprint(text(dir+"/"+grokFile) != "", text(dir+"/"+grokRules) != "", text(dir+"/.agents/skills/unslop/SKILL.md") != "")
	}
	expect := func(what, dir, want string) {
		t.Helper()
		if got := own(dir); got != want {
			t.Errorf("%s: Grok has its own hooks, instructions, skill: %s, not %s", what, got, want)
		}
		for _, cfg := range []config.Config{both, grok} {
			if _, err := Plan(dir, cfg, ""); err != nil {
				t.Error(err)
			}
		}
	}

	dir := home(t, nil)
	apply(t, dir, grok, "")
	write(t, dir+"/"+claudeFile, "{broken")
	apply(t, dir, both, "")
	expect("pf skips Claude Code's broken file", dir, "true false false")
	write(t, dir+"/"+claudeFile, "{}")
	apply(t, dir, both, "")
	expect("the file is fixed", dir, "false false false")

	t.Setenv("CLAUDE_CONFIG_DIR", dir+"/work") // the hooks in ~/.claude stay
	apply(t, dir, both, "")
	expect("another profile", dir, "false false false")
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	write(t, dir+skill, "mine now")
	if j := apply(t, dir, grok, ""); strings.Contains(j.Text, string(Taken)) { // it was pf's until now
		t.Error(j.Text)
	}
	expect("you changed the skill, and Claude Code goes", dir, "true true false")
	apply(t, dir, grok, "").has(t, "unslop         "+string(Taken))
	expect("and at the next run", dir, "true true false")

	dir = home(t, map[string]string{".agents/skills/x/SKILL.md": ""})
	link(t, dir+"/.agents/skills", dir+"/.claude/skills")
	for range 2 {
		apply(t, dir, grok, "")
		expect("one folder for both", dir, "true true true")
	}
	apply(t, dir, only("codex,grok", "unslop"), "")
	apply(t, dir, only("claude,codex,grok", "unslop"), "")
	expect("and for all three", dir, "false false true")

	dir = home(t, map[string]string{codexRules: "# Mine\n"})
	link(t, dir+"/"+codexRules, dir+"/"+claudeRules)
	shared := only("codex,grok", "unslop")
	shared.Instructions.Enabled = true
	for range 2 {
		apply(t, dir, shared, "")
		expect("Claude Code's instructions are a link to Codex's", dir, "true false true")
	}

	dir = home(t, nil)
	apply(t, dir, both, "")
	os.RemoveAll(dir + "/.claude/skills/unslop")
	write(t, dir+"/"+claudeRules, "")
	write(t, dir+"/"+claudeFile, "{}")
	apply(t, dir, both, "")
	expect("you took all of it out", dir, "false false false")

	dir = home(t, map[string]string{".claude/x": "", ".grok/x": ""})
	auto := only("auto", "unslop")
	apply(t, dir, auto, "")
	os.RemoveAll(dir + "/.claude")
	apply(t, dir, auto, "")
	expect("Claude Code is gone", dir, "true false true")
}

// TestGrokSwitches: the user turns what Grok reads on and off, or has another Grok folder with other switches.
func TestGrokSwitches(t *testing.T) {
	const theirs, shared = "/.claude/skills/unslop/SKILL.md", "/.agents/skills/unslop/SKILL.md"
	grok, both := only("grok", "unslop"), only("claude,grok", "unslop")
	grok.Instructions.Enabled, both.Instructions.Enabled = true, true
	off := "[compat.claude]\nhooks = false\nagents = false\nskills = false\n"

	dir := home(t, map[string]string{"a/config.toml": off, "b/x": ""})
	t.Setenv("GROK_HOME", dir+"/a")
	apply(t, dir, both, "")
	t.Setenv("GROK_HOME", dir+"/b")
	if j := apply(t, dir, both, ""); text(dir+"/a/hooks/pathfinder.json") == "" || text(dir+"/a/AGENTS.md") == "" {
		t.Errorf("the other profile lost its own parts:\n%s", j.Text)
	}

	dir = home(t, nil) // Claude Code's files move into dotfiles, and then it goes
	apply(t, dir, both, "")
	for _, name := range []string{claudeFile, claudeRules} {
		moved := dir + "/dotfiles/" + name
		write(t, moved, text(dir+"/"+name))
		os.Remove(dir + "/" + name)
		os.Symlink(moved, dir+"/"+name)
	}
	apply(t, dir, grok, "")
	if strings.Contains(text(dir+"/"+claudeFile), "pf hook") || text(dir+"/"+grokFile) == "" || text(dir+"/"+grokRules) == "" {
		t.Error("Grok has no hooks or instructions")
	}

	config := "/.grok/config.toml"
	dir = home(t, map[string]string{theirs[1:]: "mine", config[1:]: off})
	apply(t, dir, grok, "")
	write(t, dir+config, "")
	if apply(t, dir, grok, ""); text(dir+shared) != "" || text(dir+theirs) != "mine" {
		t.Error("pf's skill hides the user's")
	}
	apply(t, dir, grok, "").has(t, "unslop         "+string(Taken))

	dir = home(t, map[string]string{config[1:]: off})
	apply(t, dir, both, "") // and the user takes Grok's own out
	os.RemoveAll(dir + "/.agents/skills/unslop")
	write(t, dir+"/"+grokFile, "{}")
	write(t, dir+"/"+grokRules, "")
	for _, switches := range []string{"", off} {
		write(t, dir+config, switches)
		apply(t, dir, both, "")
	}
	if text(dir+shared) != "" || text(dir+"/"+grokFile) != "{}" || text(dir+"/"+grokRules) != "" {
		t.Error("what the user took out came back")
	}

	dir = home(t, nil)
	apply(t, dir, grok, "")
	write(t, dir+shared, "mine now")
	if j := apply(t, dir, both, ""); strings.Contains(j.Text, "overwrite") || text(dir+shared) != "mine now" {
		t.Errorf("got\n%s", j.Text)
	}
}

// TestGrokFolderGoes: pf made ~/.grok and a folder in it, and takes out both.
func TestGrokFolderGoes(t *testing.T) {
	cfg := only("grok", "unslop")
	cfg.Instructions.Enabled = true
	dir := home(t, nil)
	before := tree(t, dir)
	apply(t, dir, cfg, "")
	uninstall(t, dir)
	same(t, "out", tree(t, dir), before)
	apply(t, dir, cfg, "")
	undo(t, dir)
	same(t, "undone", tree(t, dir), before)
}
