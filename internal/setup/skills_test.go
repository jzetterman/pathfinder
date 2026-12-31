package setup

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jzetterman/pathfinder/internal/config"
)

// TestSkillTexts checks what a harness needs of each skill, and what a public one must not have.
func TestSkillTexts(t *testing.T) {
	folders, _ := fs.ReadDir(embedded, "skills")
	var names []string
	for _, f := range folders {
		names = append(names, f.Name())
	}
	if want := slices.Sorted(slices.Values(config.SkillNames())); !slices.Equal(names, want) {
		t.Fatalf("the folders are %v, and the settings have %v", names, want)
	}
	link := regexp.MustCompile(`\]\((?:\./)?([^):#]+)\)`)
	for _, name := range names {
		files := called("claude", "").shipped("", name)
		text := files[skillFile]
		top, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
		_, about, _ := strings.Cut(top, "description:")
		if !ok || !strings.HasPrefix(top, "name: "+name+"\n") || len(about) < 50 || len(about) > 1000 {
			t.Errorf("%s has a wrong head:\n%s", name, top)
		}
		if strings.Contains(body, "dapted from") && !strings.Contains(files["LICENSE"], "Copyright (c)") {
			t.Errorf("%s is adapted from other work and has no LICENSE", name)
		}
		for file, text := range files {
			for _, m := range link.FindAllStringSubmatch(text, -1) {
				at := path.Join("skills", name, path.Dir(file), m[1])
				if _, err := fs.Stat(embedded, at); err != nil {
					t.Errorf("%s/%s links to %s, which is not there", name, file, m[1])
				}
			}
			text = strings.ReplaceAll(text, ModelsFile(config.Config{}), "")
			if i := strings.Index(text, "~/."); i >= 0 {
				t.Errorf("%s/%s names a path that a user may not have: %.40s", name, file, text[i:])
			}
		}
	}
}

// skillsAre puts another version of pf's skills in place. The files are like "unslop/SKILL.md".
func skillsAre(t *testing.T, files map[string]string) {
	t.Helper()
	version := fstest.MapFS{}
	for name, text := range files {
		version["skills/"+name] = &fstest.MapFile{Data: []byte(text)}
	}
	skillFiles = version
	t.Cleanup(func() { skillFiles = embedded })
}

var oldSkills = map[string]string{"unslop/SKILL.md": "one", "unslop/LICENSE": "free", "unslop/a/b/old.md": "old", "correct/SKILL.md": "c"}
var newSkills = map[string]string{"unslop/SKILL.md": "two", "unslop/LICENSE": "free", "unslop/a/new.md": "new", "correct/SKILL.md": "c"}

// only has these skills, for these harnesses.
func only(harnesses string, skills ...string) config.Config {
	cfg := hooksOnly
	cfg.Harnesses = strings.Split(harnesses, ",")
	cfg.Skills = config.Skills{Enabled: true, Unslop: slices.Contains(skills, "unslop"), Correct: slices.Contains(skills, "correct")}
	return cfg
}

func isSkill(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	want := content{}
	for name, text := range files {
		if rest, ok := strings.CutPrefix(name, filepath.Base(dir)+"/"); ok {
			want[rest] = text
		}
	}
	if got, err := look(dir); err != nil || !got.same(want) {
		t.Errorf("%s is %v (%v), not %v", dir, got, err, want)
	}
	if left, _ := filepath.Glob(dir + "/a/b"); len(want) == 3 && want["a/new.md"] != "" && left != nil {
		t.Errorf("an empty folder stayed: %v", left)
	}
}

// TestSkillUpdateStops stops the update of a skill after each write, and finishes and undoes it.
func TestSkillUpdateStops(t *testing.T) {
	everyCase(t)
	cfg := only("claude", "unslop", "correct")
	for _, way := range []string{Apply, Rollback} {
		steps := 0
		for n := 1; ; n++ {
			run := func() (string, bool) {
				dir := home(t, nil)
				skillsAre(t, oldSkills)
				apply(t, dir, cfg, "")
				skillsAre(t, newSkills)
				if way == Rollback {
					apply(t, dir, cfg, "")
					return dir, cut(t, n, func() (*Job, error) { return Undo(dir) })
				}
				return dir, cut(t, n, func() (*Job, error) { return Plan(dir, cfg, "") })
			}
			dir, stopped := run()
			if !stopped {
				break
			}
			steps++
			at := dir + "/.claude/skills/unslop"
			write(t, at+"/.pf-write-7", "a write that was killed")
			done, undone := newSkills, oldSkills
			if way == Rollback {
				done, undone = oldSkills, oldSkills
			}
			if open(t, dir) != "" {
				resume(t, dir)
			}
			isSkill(t, at, done)
			if j := uninstall(t, dir); open(t, dir) != "" || len(j.Left()) != 0 {
				t.Errorf("%s stopped at %d: not out", way, n)
			}
			same(t, fmt.Sprintf("%s stopped at %d, finished and out", way, n), tree(t, dir), map[string]string{"": "folder"})

			dir, _ = run()
			if open(t, dir) != "" {
				undo(t, dir)
				isSkill(t, dir+"/.claude/skills/unslop", undone)
			}
		}
		if steps < 6 {
			t.Errorf("%s has only %d steps", way, steps)
		}
	}
}

// TestYourSkillStays: pf never touches a skill that it did not write.
func TestYourSkillStays(t *testing.T) {
	skillsAre(t, oldSkills)
	for name, make := range map[string]func(dir string){
		"a skill": func(dir string) { write(t, dir+"/.claude/skills/unslop/SKILL.md", "mine") },
		"one more file": func(dir string) {
			copySkill(t, dir)
			os.RemoveAll(dir + "/.claude/skills/correct")
			write(t, dir+"/.claude/skills/unslop/x", "mine")
		},
		"a file":   func(dir string) { write(t, dir+"/.claude/skills/unslop", "mine") },
		"not text": func(dir string) { write(t, dir+"/.claude/skills/unslop/x", "\xff") },
		"a link to pf's files": func(dir string) {
			copySkill(t, dir+"/else")
			link(t, dir+"/else/.claude/skills/unslop", dir+"/.claude/skills/unslop")
		},
		"a link in it": func(dir string) {
			copySkill(t, dir)
			os.RemoveAll(dir + "/.claude/skills/correct")
			os.Rename(dir+"/.claude/skills/unslop/LICENSE", dir+"/LICENSE")
			link(t, dir+"/LICENSE", dir+"/.claude/skills/unslop/LICENSE")
		},
		"a link to nothing": func(dir string) { link(t, dir+"/nowhere", dir+"/.claude/skills/unslop") },
	} {
		dir := home(t, nil)
		make(dir)
		before := tree(t, dir)
		for _, part := range []string{"", "claude/unslop"} {
			j := apply(t, dir, only("claude", "unslop"), part)
			if j.has(t, "unslop         "+string(Taken)); strings.Contains(j.Text, "--overwrite") {
				t.Errorf("%s: a hint that does not work:\n%s", name, j.Text)
			}
		}
		apply(t, dir, only("claude"), "")
		uninstall(t, dir)
		same(t, name, tree(t, dir), before)
	}
	// Codex also reads an older folder.
	dir := home(t, map[string]string{".codex/skills/unslop/SKILL.md": "mine"})
	apply(t, dir, only("codex", "unslop", "correct"), "").has(t, "unslop         "+string(Taken), "correct        add", "~/.agents/skills")
	isSkill(t, dir+"/.agents/skills/correct", oldSkills)
	// An empty folder is no skill.
	dir = home(t, nil)
	os.MkdirAll(dir+"/.claude/skills/unslop/a", 0o755)
	apply(t, dir, only("claude", "unslop"), "").has(t, "unslop         add")
}

func copySkill(t *testing.T, dir string) {
	for name, text := range oldSkills {
		write(t, dir+"/.claude/skills/"+name, text)
	}
}

func link(t *testing.T, to, at string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(at), 0o755)
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

// TestChangedSkill: a skill of pf's that the user changed is the user's, all of it.
func TestChangedSkill(t *testing.T) {
	cfg := only("claude", "unslop", "correct")
	for name, c := range map[string]struct {
		change func(at string)
		state  State
		back   bool // pf can put its own back
	}{
		"edited":   {func(at string) { write(t, at+"/SKILL.md", "mine") }, Changed, true},
		"added":    {func(at string) { write(t, at+"/x/y.md", "mine") }, Changed, true},
		"less":     {func(at string) { os.Remove(at + "/LICENSE") }, Changed, true},
		"gone":     {func(at string) { os.RemoveAll(at) }, Gone, true},
		"not text": {func(at string) { write(t, at+"/x.png", "\xff") }, Odd, false},
		"a file":   {func(at string) { os.RemoveAll(at); write(t, at, "mine") }, Odd, false},
		"a link":   {func(at string) { os.Rename(at, at+"2"); os.Symlink(at+"2", at) }, Odd, false},
	} {
		dir := home(t, map[string]string{claudeFile: mine})
		at := dir + "/.claude/skills/unslop"
		skillsAre(t, oldSkills)
		apply(t, dir, cfg, "")
		c.change(at)
		changed := tree(t, dir)
		skillsAre(t, newSkills)
		j := apply(t, dir, cfg, "")
		j.has(t, "unslop         "+string(c.state), "  1 other stays as it is")
		if j.Changes != 0 || !j.keeps("claude/correct") || strings.Contains(j.Text, "--overwrite claude/unslop") != c.back {
			t.Errorf("%s: got\n%s", name, j.Text)
		}
		same(t, name, tree(t, dir), changed)
		if j = apply(t, dir, cfg, "claude/unslop"); (j.Changes == 1) != c.back || strings.Contains(j.Text, "correct") || strings.Contains(j.Text, "guard") {
			t.Errorf("%s: overwrite:\n%s", name, j.Text)
		}
		if c.back {
			isSkill(t, at, newSkills)
			undo(t, dir)
		}
		same(t, name+", undone", tree(t, dir), changed)
		uninstall(t, dir).has(t, "correct        take out")
		for path := range tree(t, dir) {
			if strings.Contains(path, "correct") {
				t.Errorf("%s: %s stayed", name, path)
			}
		}
		if name == "less" { // nothing in it is the user's
			_, err := os.Stat(at)
			if err == nil {
				t.Error("the rest of the skill stayed")
			}
		} else if c.state != Gone {
			maps.DeleteFunc(changed, func(path, _ string) bool { return strings.Contains(path, "correct") })
			delete(changed, "/.claude/settings.json")
			now := tree(t, dir)
			delete(now, "/.claude/settings.json")
			same(t, name+", out", now, changed)
		}
	}
	// One is deleted and the other one turned off. The first does not come back.
	dir := home(t, nil)
	apply(t, dir, only("codex", "unslop", "correct"), "")
	os.RemoveAll(dir + "/.agents/skills/unslop")
	apply(t, dir, only("codex", "unslop"), "")
	apply(t, dir, only("codex", "unslop"), "").has(t, "unslop         "+string(Gone))
	uninstall(t, dir)
	same(t, "all out", tree(t, dir), map[string]string{"": "folder"})
	// Off and on again brings it back. A file that the Mac's Finder leaves is no change.
	apply(t, dir, cfg, "")
	os.RemoveAll(dir + "/.claude/skills/unslop")
	apply(t, dir, only("claude", "correct"), "")
	write(t, dir+"/.claude/skills/correct/.DS_Store", "\xff")
	if j := apply(t, dir, cfg, ""); !j.keeps("claude/correct") {
		t.Error(j.Text)
	} else {
		j.has(t, "unslop         add")
	}
	// Without the harness's folder, all starts anew.
	dir = home(t, nil)
	apply(t, dir, cfg, "")
	os.RemoveAll(dir + "/.claude")
	apply(t, dir, cfg, "").has(t, "unslop         add")
}

// TestSkillSettings: a skill goes when the settings turn it off, or its harness.
func TestSkillSettings(t *testing.T) {
	skillsAre(t, oldSkills)
	dir := home(t, map[string]string{".claude/x": "", ".codex/x": ""})
	before := tree(t, dir)
	both := only("claude,codex", "unslop", "correct")
	apply(t, dir, both, "")
	all := tree(t, dir)
	if j := apply(t, dir, only("claude,codex", "correct"), ""); j.Changes != 2 || strings.Count(j.Text, "unslop         take out") != 2 ||
		strings.Count(j.Text, "/skills\n") != 2 {
		t.Error(j.Text)
	}
	if left, _ := filepath.Glob(dir + "/.*/skills/unslop"); left != nil {
		t.Error(left)
	}
	undo(t, dir)
	same(t, "undone", tree(t, dir), all)
	if j := apply(t, dir, both, "codex/correct"); j.Changes != 0 || strings.Contains(j.Text, "Claude Code") {
		t.Error(j.Text)
	}
	apply(t, dir, only("claude,codex", "correct"), "")
	apply(t, dir, both, "") // and on again
	same(t, "on again", tree(t, dir), all)
	if j := apply(t, dir, only("claude", "unslop", "correct"), ""); strings.Count(j.Text, "take out") != len(hooks)+2 {
		t.Error(j.Text)
	}
	if _, err := os.Stat(dir + "/.agents"); err == nil {
		t.Error("a folder that pf made stayed")
	}
	none := both
	none.Skills.Enabled = false
	apply(t, dir, none, "")
	if _, err := os.Stat(dir + "/.claude/skills"); err == nil {
		t.Error("a folder that pf made stayed")
	}
	// Auto that does not find a harness is no choice of the user.
	apply(t, dir, both, "")
	os.Rename(dir+"/.codex", dir+"/away")
	if j := apply(t, dir, only("auto", "unslop", "correct"), ""); j.Changes != 0 {
		t.Error(j.Text)
	}
	os.Rename(dir+"/away", dir+"/.codex")
	uninstall(t, dir)
	same(t, "out", tree(t, dir), before)

	// The hooks made the folder of the harness, and the skills came later.
	dir = home(t, nil)
	apply(t, dir, only("claude"), "")
	apply(t, dir, only("claude", "unslop"), "")
	uninstall(t, dir)
	same(t, "out", tree(t, dir), map[string]string{"": "folder"})
}

// TestSkillLoadsWhole: a harness can look at any time, so SKILL.md is there only with all the rest.
func TestSkillLoadsWhole(t *testing.T) {
	skillsAre(t, oldSkills)
	seen := 0
	for n := 1; n < 40; n++ {
		dir := home(t, nil)
		at := dir + "/.claude/skills/unslop"
		whole := func() {
			if now, _ := look(at); now != nil && now[skillFile] != "" {
				if seen++; len(now) != 3 {
					t.Errorf("step %d: %v", n, now)
				}
			}
		}
		if cut(t, n, func() (*Job, error) { return Plan(dir, only("claude", "unslop"), "") }) {
			whole()
			continue
		}
		cut(t, n-10, func() (*Job, error) { return Remove(dir) })
		whole()
	}
	if seen < 3 {
		t.Error("the test stopped at the wrong places")
	}
}

// TestSkillForget: a rollback can give up on a skill that it cannot take out, and still knows it.
func TestSkillForget(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write everywhere")
	}
	skillsAre(t, oldSkills)
	dir := home(t, nil)
	apply(t, dir, only("claude", "unslop"), "")
	at := dir + "/.claude/skills/unslop"
	os.Chmod(at, 0o500)
	j, _ := Undo(dir)
	if err := j.Do(); err == nil || !strings.Contains(err.Error(), "pf rollback --forget") {
		t.Error(err)
	}
	j, _ = Undo(dir)
	j.Forget = true
	if err := j.Do(); err != nil || j.GaveUp == nil || open(t, dir) != "" {
		t.Error(err, j.GaveUp)
	}
	os.Chmod(at, 0o700)
	uninstall(t, dir).has(t, "unslop         take out")
	same(t, "out", tree(t, dir), map[string]string{"": "folder"})
}

// TestSharedSkills: two harnesses can have one folder, through a link.
func TestSharedSkills(t *testing.T) {
	skillsAre(t, oldSkills)
	dir := home(t, map[string]string{".agents/skills/mine/SKILL.md": "mine"})
	link(t, dir+"/.agents/skills", dir+"/.claude/skills")
	before := tree(t, dir)
	j := apply(t, dir, only("claude,codex", "unslop"), "")
	if j.has(t, "unslop         add", "unslop         "+string(Shared)); j.Changes != 2*len(hooks)+1 {
		t.Error(j.Text)
	}
	apply(t, dir, only("codex", "unslop"), "")
	isSkill(t, dir+"/.agents/skills/unslop", oldSkills)
	skillsAre(t, newSkills)
	apply(t, dir, only("codex", "unslop"), "").has(t, "unslop         update")
	if j := apply(t, dir, only("codex", "unslop"), ""); j.Changes != 0 {
		t.Error(j.Text)
	}
	apply(t, dir, only("claude,codex", "unslop"), "")
	os.RemoveAll(dir + "/.agents/skills/unslop")
	if j := apply(t, dir, only("claude,codex", "unslop"), ""); strings.Count(j.Text, string(Gone)) != 2 {
		t.Error(j.Text)
	}
	for range 2 { // the note was Claude Code's, and it stays when only Codex is left
		if j := apply(t, dir, only("codex", "unslop"), ""); strings.Count(j.Text, string(Gone)) != 1 {
			t.Error(j.Text)
		}
	}
	uninstall(t, dir)
	same(t, "out", tree(t, dir), before)
}

// TestMovedSkills: the user moves the folder, such as into their dotfiles.
func TestMovedSkills(t *testing.T) {
	cfg := only("claude", "unslop")
	skillsAre(t, oldSkills)
	dir := home(t, nil)
	apply(t, dir, cfg, "")
	os.Mkdir(dir+"/dotfiles", 0o755)
	os.Rename(dir+"/.claude/skills", dir+"/dotfiles/skills")
	link(t, "../dotfiles/skills", dir+"/.claude/skills")
	skillsAre(t, newSkills)
	apply(t, dir, cfg, "").has(t, "unslop         update", "(the real file is ~/dotfiles/skills)")
	isSkill(t, dir+"/dotfiles/skills/unslop", newSkills)
	if j := uninstall(t, dir); strings.Count(j.Text, "unslop") != 1 {
		t.Error(j.Text)
	}
	if left, _ := filepath.Glob(dir + "/dotfiles/skills/*"); left != nil {
		t.Error(left)
	}
	if _, err := os.Stat(dir + "/.claude/skills"); err != nil {
		t.Error("the user's folder went:", err)
	}
	// A rollback finds the skill in its new place.
	skillsAre(t, oldSkills)
	dir = home(t, nil)
	apply(t, dir, cfg, "")
	skillsAre(t, newSkills)
	apply(t, dir, cfg, "")
	os.Rename(dir+"/.claude/skills", dir+"/dotfiles")
	link(t, dir+"/dotfiles", dir+"/.claude/skills")
	undo(t, dir)
	isSkill(t, dir+"/dotfiles/unslop", oldSkills)
	// The user deleted one before they moved the rest.
	dir = home(t, nil)
	cfg = only("claude", "unslop", "correct")
	apply(t, dir, cfg, "")
	os.RemoveAll(dir + "/.claude/skills/unslop")
	os.Rename(dir+"/.claude/skills", dir+"/dotfiles")
	link(t, dir+"/dotfiles", dir+"/.claude/skills")
	apply(t, dir, cfg, "").has(t, "unslop         "+string(Gone))
	cfg = only("claude", "unslop")
	// The link leads to another folder, without the skill: pf adds it there.
	dir = home(t, nil)
	apply(t, dir, cfg, "")
	os.Rename(dir+"/.claude/skills", dir+"/old")
	os.Mkdir(dir+"/new", 0o755)
	link(t, dir+"/new", dir+"/.claude/skills")
	apply(t, dir, cfg, "").has(t, "unslop         add")
	// This one has a skill of the user's.
	dir = home(t, map[string]string{"new/unslop/SKILL.md": "mine"})
	apply(t, dir, cfg, "")
	os.Rename(dir+"/.claude/skills", dir+"/old")
	link(t, dir+"/new", dir+"/.claude/skills")
	apply(t, dir, cfg, "").has(t, "unslop         "+string(Taken))
	// A link to a folder that is not there.
	dir = home(t, nil)
	link(t, dir+"/nowhere", dir+"/.claude/skills")
	if j := apply(t, dir, cfg, ""); !j.Skipped || j.Changes != len(hooks) {
		t.Error(j.Text)
	}
	cfg.Skills.Enabled = false
	if j := apply(t, dir, cfg, ""); j.Skipped {
		t.Error(j.Text)
	}
}

// TestSkillsFromElsewhere: another machine can have put the same files there.
func TestSkillsFromElsewhere(t *testing.T) {
	skillsAre(t, oldSkills)
	dir := home(t, map[string]string{".claude/x": ""})
	copySkill(t, dir)
	uninstall(t, dir).has(t, "unslop         take out")
	for _, applied := range []bool{false, true} {
		dir := home(t, map[string]string{".claude/x": ""})
		copySkill(t, dir)
		if applied {
			if j := apply(t, dir, only("claude", "unslop", "correct"), ""); j.Changes != len(hooks) {
				t.Error(j.Text)
			}
		}
		if !applied { // the hooks are there already, so the run changes nothing, and pf still notes the skill
			apply(t, dir, only("claude"), "")
			copySkill(t, dir)
			if j := apply(t, dir, only("claude", "unslop", "correct"), ""); j.Changes != 0 {
				t.Error(j.Text)
			}
			skillsAre(t, newSkills)
			if j, _ := Plan(dir, only("claude", "unslop", "correct"), ""); j.Changes != 1 {
				t.Error(j.Text)
			}
			skillsAre(t, oldSkills)
		}
		uninstall(t, dir).has(t, "unslop         take out")
		if left, _ := filepath.Glob(dir + "/.claude/skills/*"); left != nil {
			t.Error(left)
		}
	}
}

// TestSkillChangesDuringRun: what the user saw in the plan is what pf does.
func TestSkillChangesDuringRun(t *testing.T) {
	skillsAre(t, oldSkills)
	cfg := only("claude", "unslop")
	dir := home(t, nil)
	j, _ := Plan(dir, cfg, "")
	write(t, dir+"/.claude/skills/unslop/SKILL.md", "mine")
	if err := j.Do(); err == nil || !strings.Contains(err.Error(), "changed while pf ran") {
		t.Error(err)
	}
	if got := text(dir + "/.claude/skills/unslop/SKILL.md"); got != "mine" {
		t.Error(got)
	}
	undo(t, dir)
	same(t, "undone", tree(t, dir), map[string]string{"": "folder", "/.claude": "folder", "/.claude/skills": "folder",
		"/.claude/skills/unslop": "folder", "/.claude/skills/unslop/SKILL.md": "mine"})
}

// TestSkillVersionOfYours: after an --overwrite, the record has the only copy of the user's version.
func TestSkillVersionOfYours(t *testing.T) {
	skillsAre(t, oldSkills)
	cfg := only("claude", "unslop")
	for _, whole := range []bool{true, false} {
		dir := home(t, nil)
		at := dir + "/.claude/skills/unslop"
		apply(t, dir, cfg, "")
		write(t, at+"/SKILL.md", "mine")
		if whole {
			apply(t, dir, cfg, "claude/unslop")
		} else if !cut(t, 2, func() (*Job, error) { return Plan(dir, cfg, "claude/unslop") }) {
			t.Fatal("it did not stop")
		}
		write(t, at+"/notes.md", "later")
		if j := undo(t, dir); !j.Skipped || j.Changes != 0 {
			t.Error(j.Text)
		}
		if open(t, dir) == "" || text(at+"/notes.md") != "later" {
			t.Error("the record went, or the later file")
		}
		os.Rename(at, dir+"/later")
		undo(t, dir).has(t, "unslop         "+string(PutBack))
		if text(at+"/SKILL.md") != "mine" || open(t, dir) != "" {
			t.Errorf("got %q", text(at+"/SKILL.md"))
		}
	}
	// An older version of pf's is no loss, so the rollback of a plain update does not wait.
	dir := home(t, nil)
	apply(t, dir, cfg, "")
	skillsAre(t, newSkills)
	apply(t, dir, cfg, "")
	write(t, dir+"/.claude/skills/unslop/SKILL.md", "mine")
	if j := undo(t, dir); j.Skipped || open(t, dir) != "" || text(dir+"/.claude/skills/unslop/SKILL.md") != "mine" {
		t.Error(j.Text)
	}
	skillsAre(t, oldSkills)
	// To give up on it is the user's choice.
	dir = home(t, nil)
	at := dir + "/.claude/skills/unslop"
	apply(t, dir, cfg, "")
	write(t, at+"/SKILL.md", "mine")
	apply(t, dir, cfg, "claude/unslop")
	write(t, at+"/SKILL.md", "later")
	do(t, func() (*Job, error) { j, err := Undo(dir); j.Forget = true; return j, err })
	if open(t, dir) != "" || text(at+"/SKILL.md") != "later" {
		t.Error("the run is still open, or the file changed")
	}
}

// TestSkillSavedDuringUpdate: the user saves a file that pf is about to write.
func TestSkillSavedDuringUpdate(t *testing.T) {
	cfg := only("claude", "unslop")
	dir := home(t, nil)
	skillsAre(t, oldSkills)
	apply(t, dir, cfg, "")
	skillsAre(t, newSkills)
	at := dir + "/.claude/skills/unslop"
	j, _ := Plan(dir, cfg, "")
	step = func() {
		if text(at+"/a/new.md") != "" {
			write(t, at+"/SKILL.md", "mine")
		}
	}
	defer func() { step = func() {} }()
	if err := j.Do(); err == nil || !strings.Contains(err.Error(), "SKILL.md changed while pf ran") {
		t.Error(err)
	}
	if got := text(at + "/SKILL.md"); got != "mine" {
		t.Errorf("got %q", got)
	}
}

// TestOverwriteFileForFolder: a file of the user's has the name of a folder in the skill.
func TestOverwriteFileForFolder(t *testing.T) {
	skillsAre(t, oldSkills)
	cfg := only("claude", "unslop")
	dir := home(t, nil)
	apply(t, dir, cfg, "")
	os.RemoveAll(dir + "/.claude/skills/unslop/a")
	write(t, dir+"/.claude/skills/unslop/a", "mine")
	before := tree(t, dir)
	apply(t, dir, cfg, "claude/unslop")
	isSkill(t, dir+"/.claude/skills/unslop", oldSkills)
	undo(t, dir)
	same(t, "undone", tree(t, dir), before)
}

// TestSkillWithScript: a rollback to the user's version can stop after any write, and a script in it
// still runs after that.
func TestSkillWithScript(t *testing.T) {
	skillsAre(t, oldSkills)
	cfg := only("claude", "unslop")
	stops := 0
	for n := 1; ; n++ {
		dir := home(t, nil)
		at := dir + "/.claude/skills/unslop"
		apply(t, dir, cfg, "")
		os.Chmod(at+"/SKILL.md", 0o600)
		write(t, at+"/SKILL.md", "mine")
		write(t, at+"/run.sh", "echo")
		apply(t, dir, cfg, "claude/unslop")
		os.RemoveAll(at)
		stopped := cut(t, n, func() (*Job, error) { return Undo(dir) })
		if open(t, dir) != "" {
			stops++
			resume(t, dir)
		}
		script, err := os.Stat(at + "/run.sh")
		text, _ := os.Stat(at + "/SKILL.md")
		if err != nil || open(t, dir) != "" || script.Mode()&0o100 == 0 || text.Mode()&0o100 != 0 {
			t.Fatalf("stopped at %d: %v, script %v, SKILL.md %v", n, err, script, text)
		}
		if !stopped {
			break
		}
	}
	if stops < 5 {
		t.Errorf("only %d stops", stops)
	}
	// One that the run did not get to keeps its mode.
	dir := home(t, nil)
	apply(t, dir, cfg, "")
	run := dir + "/.claude/skills/unslop/run.sh"
	write(t, run, "echo")
	os.Chmod(run, 0o755)
	cut(t, 1, func() (*Job, error) { return Plan(dir, cfg, "claude/unslop") })
	undo(t, dir)
	if info, err := os.Stat(run); err != nil || info.Mode().Perm() != 0o755 {
		t.Error(info, err)
	}
}

// TestSkillFileName: the record cannot hold every name that Linux allows.
func TestSkillFileName(t *testing.T) {
	skillsAre(t, oldSkills)
	cfg := only("claude", "unslop")
	dir := home(t, nil)
	apply(t, dir, cfg, "")
	if err := os.WriteFile(dir+"/.claude/skills/unslop/caf\xe9", []byte("mine"), 0o600); err != nil {
		t.Skip("this disk does not allow the name either:", err)
	}
	before := tree(t, dir)
	if j := apply(t, dir, cfg, "claude/unslop"); j.Changes != 0 {
		t.Error(j.Text)
	}
	same(t, "overwrite", tree(t, dir), before)
}

// TestSkillLinkedDuringUpdate: the folder becomes a link to a copy while pf writes.
func TestSkillLinkedDuringUpdate(t *testing.T) {
	cfg := only("claude", "unslop")
	dir := home(t, nil)
	skillsAre(t, oldSkills)
	apply(t, dir, cfg, "")
	skillsAre(t, newSkills)
	at := dir + "/.claude/skills/unslop"
	j, _ := Plan(dir, cfg, "")
	step = func() {
		if info, err := os.Lstat(at); err == nil && info.IsDir() && text(at+"/a/new.md") != "" {
			os.Rename(at, dir+"/copy")
			link(t, dir+"/copy", at)
		}
	}
	defer func() { step = func() {} }()
	if err := j.Do(); err == nil || text(dir+"/copy/SKILL.md") != "one" {
		t.Errorf("%v, and the copy has %q", err, text(dir+"/copy/SKILL.md"))
	}
}
