package setup

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
)

const (
	workClaude = ".claude-work/settings.json"
	workCodex  = ".codex-work/hooks.json"
)

// pair gives the settings of the default profile and of one called work.
func pair(cfg config.Config) (first, work config.Config) {
	cfg.Profiles = config.Names{"work"}
	work = cfg
	work.Profile = "work"
	work.Harnesses = slices.DeleteFunc(slices.Clone(cfg.Harnesses), func(name string) bool {
		return name != config.Auto && !slices.Contains(config.ProfileHarnesses, name)
	})
	return cfg, work
}

func applyBoth(t *testing.T, dir string, first, work config.Config) *Job {
	t.Helper()
	return do(t, func() (*Job, error) { return Plan(dir, first, "", work) })
}

// skillsAt gives each skill in these folders, and where it leads if it is a link.
func skillsAt(dir string, folders ...string) map[string]string {
	all := map[string]string{}
	for _, folder := range folders {
		there, _ := os.ReadDir(dir + "/" + folder)
		for _, d := range there {
			to, _ := os.Readlink(dir + "/" + folder + "/" + d.Name())
			all[folder+"/"+d.Name()] = strings.TrimPrefix(to, dir+"/")
		}
	}
	return all
}

func TestProfiles(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine, claudeRules: "# Mine\n", ".claude/login": "default's",
		".config/pathfinder/AGENTS.md": "For all.\n", ".config/pathfinder/profiles/work/AGENTS.md": "Only at work.\n", ".config/pathfinder/profiles/default/AGENTS.md": "Only at home.\n"})
	before := tree(t, dir)
	first, work := pair(only("claude,codex,grok,pi", "unslop"))
	first.Instructions.Enabled, work.Instructions.Enabled = true, true
	work.Instructions.Name = "Ada"
	alone := first
	alone.Profiles = nil
	apply(t, dir, alone, "")
	one := tree(t, dir)

	j := applyBoth(t, dir, first, work)
	j.has(t, "Claude Code (work): ~/.claude-work/settings.json (new file)", "Codex (work): ~/.codex-work/hooks.json (new file)", "Grok (work): ~/.grok-work/hooks/pathfinder.json (new file)")
	if strings.Contains(j.Text, "Pi (work)") || len(j.Waiting) > 0 {
		t.Error(j.Text)
	}
	two := tree(t, dir)
	for name, was := range one {
		if two[name] != was {
			t.Errorf("a second profile changed %s of the first", name)
		}
	}
	for path, harness := range map[string]string{workClaude: "claude", workCodex: "codex", ".grok-work/hooks/pathfinder.json": "grok"} {
		now := text(dir + "/" + path)
		if strings.Count(now, "--agent "+harness+" --profile work\"") != len(hooks) || strings.Count(now, "pf hook") != len(hooks) {
			t.Errorf("%s has\n%s", path, now)
		}
	}
	rules, theirs := text(dir+"/.claude-work/CLAUDE.md"), text(dir+"/"+claudeRules)
	if !strings.Contains(rules, "For all.\n\nOnly at work.\n") || strings.Contains(rules, "home") || !strings.Contains(rules, "name is Ada") || !strings.Contains(rules, "pathfinder/models/work.md`") {
		t.Error(rules)
	}
	if !strings.Contains(theirs, "For all.\n\nOnly at home.\n") || strings.Contains(theirs, "Only at work") || strings.Contains(theirs, "Ada") {
		t.Error(theirs)
	}
	if j := applyBoth(t, dir, first, work); j.Changes != 0 {
		t.Error("again:\n" + j.Text)
	}
	same(t, "again", tree(t, dir), two)

	write(t, dir+"/.claude-work/login", "work's")
	two["/.claude-work/login"] = "work's"
	j = do(t, func() (*Job, error) { return Plan(dir, alone, "") })
	j.has(t, "Claude Code (work): ~/.claude-work/settings.json (not in your settings any more)")
	gone := maps.Clone(one)
	gone["/.claude-work"], gone["/.claude-work/login"] = "folder", "work's"
	same(t, "the profile is gone", tree(t, dir), gone)
	undo(t, dir)
	same(t, "and back", tree(t, dir), two)
	uninstall(t, dir)
	out := maps.Clone(before)
	out["/.claude-work"], out["/.claude-work/login"] = "folder", "work's"
	same(t, "all out", tree(t, dir), out)
}

// TestOverwriteInProfile: each part can be put back in one profile.
func TestOverwriteInProfile(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	first, work := pair(only("claude,codex,grok,pi", "unslop"))
	applyBoth(t, dir, first, work)
	two := tree(t, dir)
	write(t, dir+"/"+workClaude, strings.Replace(text(dir+"/"+workClaude), "--profile work", "--profile wrong", 1))
	if j := applyBoth(t, dir, first, work); !strings.Contains(j.Text, "pf apply --overwrite claude-work/") {
		t.Error(j.Text)
	}
	for _, hook := range hooks {
		do(t, func() (*Job, error) { return Plan(dir, first, "claude-work/"+hook.name, work) })
	}
	same(t, "overwritten", tree(t, dir), two)
	if parts := Parts(dir, first, work); !slices.Contains(parts, "codex-work/stop") || !slices.Contains(parts, "claude-work/unslop") || slices.Contains(parts, "pi-work/unslop") {
		t.Error(parts)
	}
}

// TestStopWithProfiles stops each kind of run after each change, with a second profile that has files of the user's in it.
func TestStopWithProfiles(t *testing.T) {
	everyCase(t)
	first, work := pair(only("claude,codex", "unslop"))
	first.Instructions.Enabled, work.Instructions.Enabled = true, true
	work.Skills.Unslop, work.Adopt = false, true
	own := ".config/pathfinder/profiles/work/skills/private/SKILL.md"
	start := func() string {
		return home(t, map[string]string{claudeFile: mine, workClaude: loose, ".claude-work/CLAUDE.md": "# Work\n", own: "secret"})
	}
	plan := func(dir string) func() (*Job, error) {
		return func() (*Job, error) { return Plan(dir, first, "", work) }
	}
	alone := first
	alone.Profiles = nil
	dir := start()
	before := tree(t, dir)
	apply(t, dir, alone, "")
	one := tree(t, dir)
	do(t, plan(dir))
	both := tree(t, dir)
	undo(t, dir)
	same(t, "undone", tree(t, dir), one)

	for name, c := range map[string]struct {
		from, to map[string]string
		setup    func(dir string)
		run      func(dir string) func() (*Job, error)
	}{
		"add": {one, both, func(dir string) { apply(t, dir, alone, "") }, plan},
		"remove": {both, one, func(dir string) { do(t, plan(dir)) }, func(dir string) func() (*Job, error) {
			return func() (*Job, error) { return Plan(dir, alone, "") }
		}},
		"uninstall": {both, before, func(dir string) { do(t, plan(dir)) }, func(dir string) func() (*Job, error) {
			return func() (*Job, error) { return Remove(dir) }
		}},
	} {
		n := 1
		for ; ; n++ {
			dir := start()
			c.setup(dir)
			if !cut(t, n, c.run(dir)) {
				same(t, name, tree(t, dir), c.to)
				break
			}
			if open(t, dir) == "" {
				same(t, fmt.Sprint(name, " stopped at ", n), tree(t, dir), c.to)
				continue
			}
			resume(t, dir)
			same(t, fmt.Sprint(name, " stopped at ", n, " and finished"), tree(t, dir), c.to)

			dir = start()
			c.setup(dir)
			cut(t, n, c.run(dir))
			undo(t, dir)
			same(t, fmt.Sprint(name, " stopped at ", n, " and undone"), tree(t, dir), c.from)
		}
		if n < 8 {
			t.Errorf("%s has only %d steps", name, n)
		}
	}
}

// TestProfileSkills: every profile reads ~/.agents/skills, so that folder has only what all of them want.
func TestProfileSkills(t *testing.T) {
	config := ".config/pathfinder/"
	dir := home(t, map[string]string{config + "skills/shared/SKILL.md": "s", config + "skills/twin/SKILL.md": "s", config + "profiles/work/skills/twin/SKILL.md": "w",
		config + "profiles/work/skills/private/SKILL.md": "w", config + "profiles/default/skills/home/SKILL.md": "h"})
	first, work := pair(only("codex,grok,pi", "unslop", "correct"))
	work.Skills.Correct = false
	places := []string{".agents/skills", ".codex/skills", ".grok/skills", ".pi/agent/skills", ".codex-work/skills", ".grok-work/skills"}
	alone := first
	alone.Profiles = nil
	apply(t, dir, alone, "")
	one := map[string]string{".agents/skills/unslop": "", ".agents/skills/correct": "", ".agents/skills/shared": config + "skills/shared", ".agents/skills/twin": config + "skills/twin",
		".agents/skills/home": config + "profiles/default/skills/home"}
	if got := skillsAt(dir, places...); !maps.Equal(got, one) {
		t.Errorf("alone: %v", got)
	}
	applyBoth(t, dir, first, work)
	want := map[string]string{".agents/skills/unslop": "", ".agents/skills/shared": config + "skills/shared"}
	for _, folder := range []string{".codex/", ".grok/", ".pi/agent/"} {
		want[folder+"skills/correct"], want[folder+"skills/twin"], want[folder+"skills/home"] = "", config+"skills/twin", config+"profiles/default/skills/home"
	}
	for _, folder := range []string{".codex-work/", ".grok-work/"} {
		want[folder+"skills/twin"], want[folder+"skills/private"] = config+"profiles/work/skills/twin", config+"profiles/work/skills/private"
	}
	if got := skillsAt(dir, places...); !maps.Equal(got, want) {
		t.Errorf("both:\n%v\nnot\n%v", got, want)
	}
	if j := applyBoth(t, dir, first, work); j.Changes != 0 {
		t.Error("again:\n" + j.Text)
	}
	apply(t, dir, alone, "")
	if got := skillsAt(dir, places...); !maps.Equal(got, one) {
		t.Errorf("alone again: %v", got)
	}

	// Only the added profile has a harness that reads the shared folder.
	first.Harnesses = []string{"claude"}
	applyBoth(t, dir, first, work)
	if got := skillsAt(dir, places[0]); len(got) > 0 {
		t.Errorf("skills of work are where others read them: %v", got)
	}
	if text(dir+"/.codex-work/skills/unslop/SKILL.md") == "" {
		t.Error("work has no skills")
	}

	// A skill that the user changed stays where it is, and nobody gets it twice.
	uninstall(t, dir)
	apply(t, dir, alone, "")
	write(t, dir+"/.agents/skills/correct/SKILL.md", "changed")
	applyBoth(t, dir, first, work)
	if text(dir+"/.agents/skills/correct/SKILL.md") != "changed" || text(dir+"/.codex/skills/correct/SKILL.md") != "" {
		t.Error(skillsAt(dir, places...))
	}
}

// TestProfileOwnSkills: what the user has in the folders of a profile stays, and no profile gets what is another one's.
func TestProfileOwnSkills(t *testing.T) {
	first, work := pair(only("codex", "unslop"))
	copied := map[string]string{".config/pathfinder/config.toml": "profiles = [\"work\"]\n", ".codex-work/skills/correct/SKILL.md": "x"}
	for name, text := range called("codex", "").shipped("", "unslop") {
		copied[".codex-work/skills/unslop/"+name] = text
	}
	dir := home(t, copied)
	before := tree(t, dir)
	if j := applyBoth(t, dir, first, work); len(j.Waiting) != 1 || text(dir+"/.agents/skills/unslop/SKILL.md") == "" {
		t.Error(j.Text)
	}
	uninstall(t, dir)
	same(t, "pf had no yes for that folder", tree(t, dir), before)

	// Codex in work reads ~/.agents/skills also without a yes for its folder.
	off := work
	off.Skills = config.Skills{}
	applyBoth(t, dir, first, off)
	if text(dir+"/.agents/skills/unslop/SKILL.md") != "" || text(dir+"/.codex/skills/unslop/SKILL.md") == "" {
		t.Error("the skill is off in work", skillsAt(dir, ".agents/skills", ".codex/skills"))
	}

	// Their own version, and pf's in the other profile.
	dir = home(t, map[string]string{".codex-work/skills/unslop/SKILL.md": "mine"})
	work.Adopt = true
	applyBoth(t, dir, first, work).has(t, string(Taken))
	if text(dir+"/.agents/skills/unslop/SKILL.md") != "" || text(dir+"/.codex/skills/unslop/SKILL.md") == "" || text(dir+"/.codex-work/skills/unslop/SKILL.md") != "mine" {
		t.Error("work has the skill twice", skillsAt(dir, ".agents/skills", ".codex/skills"))
	}
	if j := applyBoth(t, dir, first, work); j.Changes != 0 {
		t.Error(j.Text)
	}

	// Folders for skills that are links.
	secret := map[string]string{".config/pathfinder/profiles/work/skills/private/SKILL.md": "x", ".agents/skills/a/SKILL.md": "x", ".claude/skills/a/SKILL.md": "x", ".claude-work/a": "", ".codex-work/a": ""}
	dir = home(t, secret)
	os.Symlink("../.agents/skills", dir+"/.codex-work/skills")
	os.Symlink("../.claude/skills", dir+"/.claude-work/skills")
	first, work = pair(only("claude,codex", "unslop"))
	work.Adopt = true
	j := applyBoth(t, dir, first, work)
	j.has(t, "Codex (work): ~/.codex-work/skills (the real file is ~/.agents/skills)\n  note: through a link", "what that one does not have: private")
	want := map[string]string{".agents/skills/a": "", ".agents/skills/unslop": "", ".claude/skills/a": "", ".claude/skills/unslop": ""}
	if got := skillsAt(dir, ".agents/skills", ".claude/skills"); !maps.Equal(got, want) {
		t.Errorf("%v\n%s", got, j.Text)
	}
}

// TestProfileListBack stops the way back after each change. The list of profiles in the settings goes back too.
func TestProfileListBack(t *testing.T) {
	everyCase(t)
	first, work := pair(only("claude", "unslop"))
	alone := first
	alone.Profiles = nil
	list := "# mine\nprofiles = [\"work\"]\n"
	for n, stopped := 1, true; stopped; n++ {
		dir := home(t, map[string]string{claudeFile: mine})
		file := config.Path(dir)
		write(t, file, "# mine\n")
		apply(t, dir, alone, "")
		do(t, func() (*Job, error) {
			j, err := Plan(dir, first, "", work)
			write(t, file, list) // as pf does before the run
			return j, err
		})
		do(t, func() (*Job, error) {
			j, err := Plan(dir, alone, "")
			write(t, file, "# mine\nprofiles = []\n")
			return j, err
		})
		if stopped = cut(t, n, func() (*Job, error) { return Undo(dir) }); stopped && open(t, dir) != "" {
			resume(t, dir)
		}
		if now := text(file); now != list || !strings.Contains(text(dir+"/"+workClaude), "--profile work") {
			t.Errorf("stopped at %d: %s", n, now)
		}
	}
}

// TestProfileFolderThere: pf uses a folder that it did not make only after a yes.
func TestProfileFolderThere(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine, workClaude: loose, ".claude-work/login": "x"})
	os.Mkdir(dir+"/.codex-work", 0o755) // an empty one is as good as none
	before := tree(t, dir)
	first, work := pair(both)
	j := applyBoth(t, dir, first, work)
	j.has(t, "Claude Code (work): ~/.claude-work\n  note: this folder was there before", "pf profile add work --existing", "Codex (work): ~/.codex-work/hooks.json")
	if len(j.Waiting) != 1 || j.Waiting[0] != (Folder{"work", dir + "/.claude-work"}) || j.Skipped || text(dir+"/"+workClaude) != loose {
		t.Errorf("%+v\n%s", j.Waiting, j.Text)
	}
	work.Adopt = true
	applyBoth(t, dir, first, work)
	if !strings.Contains(text(dir+"/"+workClaude), "--profile work") {
		t.Error("the yes did nothing")
	}
	work.Adopt = false // one yes is enough
	if j := applyBoth(t, dir, first, work); j.Changes != 0 || len(j.Waiting) > 0 {
		t.Errorf("%+v\n%s", j.Waiting, j.Text)
	}
	uninstall(t, dir)
	same(t, "out", tree(t, dir), before)

	// A link to a folder or a file of the other profile.
	dir = home(t, map[string]string{claudeFile: mine, ".codex-work/auth.json": "x", codexFile: "{}"})
	os.Symlink(".claude", dir+"/.claude-work")
	os.Symlink(dir+"/"+codexFile, dir+"/"+workCodex)
	work.Adopt = true
	j = applyBoth(t, dir, first, work)
	j.has(t, "skipped: this is also the folder of Claude Code.", "skipped: another profile has this same file")
	for _, path := range []string{claudeFile, codexFile} {
		if now := text(dir + "/" + path); !j.Skipped || strings.Contains(now, "--profile") || strings.Count(now, "pf hook") != len(hooks) {
			t.Errorf("%s\n%s", now, j.Text)
		}
	}
}

// TestProfileRulesShared: both profiles can have one file with instructions, through a link.
func TestProfileRulesShared(t *testing.T) {
	dir := home(t, map[string]string{claudeRules: "# Mine\n", ".claude-work/x": ""})
	os.Symlink(dir+"/"+claudeRules, dir+"/.claude-work/CLAUDE.md")
	first, work := pair(config.Config{Harnesses: config.Names{"claude"}, Instructions: config.Instructions{Enabled: true}})
	work.Adopt = true
	applyBoth(t, dir, first, work).has(t, string(Shared), "note: through a link, this is the same file as that of Claude Code.")
	if now := text(dir + "/" + claudeRules); strings.Count(now, "pathfinder:begin") != 1 {
		t.Error(now)
	}
	work.Instructions.Enabled = false
	if j := applyBoth(t, dir, first, work); j.Changes != 0 {
		t.Error(j.Text)
	}
	first.Instructions.Enabled, work.Instructions.Enabled = false, true
	if applyBoth(t, dir, first, work); strings.Count(text(dir+"/"+claudeRules), "pathfinder:begin") != 1 {
		t.Error("the other profile still wants it")
	}
}

// TestProfileFromInside: in a session of a profile, the harness's variable names that one's folder.
func TestProfileFromInside(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	first, work := pair(both)
	applyBoth(t, dir, first, work)
	want := tree(t, dir)
	t.Setenv("CLAUDE_CONFIG_DIR", dir+"/.claude-work")
	t.Setenv("CODEX_HOME", dir+"/.codex-work/")
	if j := applyBoth(t, dir, first, work); j.Changes != 0 {
		t.Error(j.Text)
	}
	same(t, "from inside", tree(t, dir), want)

	// Such a session can also remove its own profile.
	first, work = pair(only("claude,codex", "unslop"))
	first.Instructions.Enabled, work.Instructions.Enabled = true, true
	applyBoth(t, dir, first, work)
	alone := first
	alone.Profiles = nil
	apply(t, dir, alone, "")
	if text(dir+"/"+workClaude) != "" || text(dir+"/.claude-work/CLAUDE.md") != "" || text(dir+"/.claude-work/skills/unslop/SKILL.md") != "" || !strings.Contains(text(dir+"/"+claudeFile), "pf hook") {
		t.Error("the profile is still there")
	}

	// Before there was a profile, that was how to add pf to such a folder.
	dir = home(t, map[string]string{claudeFile: mine, workClaude: loose})
	before := tree(t, dir)
	apply(t, dir, only("claude", "unslop"), "")
	t.Setenv("CLAUDE_CONFIG_DIR", dir+"/.claude-work")
	apply(t, dir, only("claude", "unslop"), "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	first, work = pair(only("claude", "unslop"))
	off := work
	off.Skills = config.Skills{}
	applyBoth(t, dir, first, off)
	if text(dir+"/.claude-work/skills/unslop/SKILL.md") != "" || text(dir+"/.claude/skills/unslop/SKILL.md") == "" {
		t.Error("the skill is off in the profile, and on in the default one")
	}
	j := applyBoth(t, dir, first, work)
	if now := text(dir + "/" + workClaude); len(j.Waiting) > 0 || strings.Count(now, "--profile work") != len(hooks) || strings.Count(now, "pf hook") != len(hooks) {
		t.Errorf("%s\n%s", j.Text, now)
	}
	first.Profiles = nil
	apply(t, dir, first, "")
	if now := text(dir + "/" + workClaude); now != loose || text(dir+"/.claude-work/skills/unslop/SKILL.md") != "" {
		t.Error(now)
	}
	uninstall(t, dir)
	same(t, "out", tree(t, dir), before)
}

// TestProfileFinds: with auto, an added profile gets each harness that is on the machine.
func TestProfileFinds(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	first, work := pair(config.Config{Harnesses: config.Names{config.Auto}})
	j := applyBoth(t, dir, first, work)
	if !strings.Contains(text(dir+"/"+workClaude), "--profile work") || strings.Contains(j.Text, "Codex") {
		t.Error(j.Text)
	}
	os.Rename(dir+"/.claude", dir+"/away") // that it does not find one is no choice of the user
	if j := applyBoth(t, dir, first, work); strings.Contains(j.Text, "take out") {
		t.Error(j.Text)
	}
}
