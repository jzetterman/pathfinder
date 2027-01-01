package setup

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const own = "/" + OwnSkills + "/"

// links gives where each link outside pf's own folder goes.
func links(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type()&fs.ModeSymlink != 0 {
			to, _ := os.Readlink(path)
			out[strings.TrimPrefix(path, dir)] = strings.TrimPrefix(to, dir)
		}
		return err
	})
	return out
}

// sameHome compares the files and the links.
func sameHome(t *testing.T, what, dir string, files, to map[string]string) {
	t.Helper()
	same(t, what, tree(t, dir), files)
	same(t, what+", links", links(t, dir), to)
}

// TestOwnSkills: each harness gets a link to a skill of the user's, and it goes with the skill.
func TestOwnSkills(t *testing.T) {
	skillsAre(t, oldSkills)
	dir := home(t, map[string]string{
		own[1:] + "mine/SKILL.md": "mine", own[1:] + "mine/run.sh": "#!/bin/sh", own[1:] + "check/SKILL.md": "the name of a hook",
		own[1:] + "draft/notes.md": "no skill yet", own[1:] + ".git/SKILL.md": "", own[1:] + "pathfinder/SKILL.md": "", own[1:] + "a\nb/SKILL.md": "",
	})
	cfg := only("claude,codex,hermes", "unslop")
	write(t, dir+"/.hermes/config.yaml", "a: b\n")
	write(t, dir+"/.hermes/SOUL.md", "me\n")
	before := tree(t, dir)
	apply(t, dir, cfg, "")
	want := map[string]string{}
	for _, folder := range []string{"/.claude", "/.agents", "/.hermes"} {
		for _, name := range []string{"mine", "check"} {
			want[folder+"/skills/"+name] = own + name
		}
	}
	same(t, "links", links(t, dir), want)
	isSkill(t, dir+"/.claude/skills/unslop", oldSkills)
	all := tree(t, dir)
	if j := apply(t, dir, cfg, ""); j.Changes != 0 {
		t.Error(j.Text)
	}
	// A change counts at once, and is no change for pf.
	write(t, dir+own+"mine/SKILL.md", "newer")
	if text(dir+"/.claude/skills/mine/SKILL.md") != "newer" {
		t.Error("the change is not there")
	}
	if j := apply(t, dir, cfg, ""); j.Changes != 0 {
		t.Error(j.Text)
	}
	write(t, dir+own+"mine/SKILL.md", "mine")
	// skills.enabled is about pf's own.
	off := cfg
	off.Skills.Enabled = false
	apply(t, dir, off, "").has(t, "unslop         take out")
	same(t, "without pf's", links(t, dir), want)
	undo(t, dir)
	sameHome(t, "undone", dir, all, want)
	// One link that the user takes out stays out, for that harness.
	os.Remove(dir + "/.claude/skills/mine")
	apply(t, dir, cfg, "").has(t, "mine           "+string(Gone))
	apply(t, dir, cfg, "claude/mine")
	sameHome(t, "back", dir, all, want)
	// Without the skill, its links go, and pf leaves the other files.
	os.Rename(dir+own+"mine", dir+"/away")
	if j := apply(t, dir, cfg, ""); j.count(TakeOut) != 3 || len(links(t, dir)) != 3 {
		t.Error(j.Text, links(t, dir))
	}
	os.Rename(dir+"/away", dir+own+"mine")
	apply(t, dir, cfg, "")
	sameHome(t, "there again", dir, all, want)
	uninstall(t, dir)
	sameHome(t, "out", dir, before, nil)
}

// TestOwnSkillHasHookName: --overwrite puts back all that has the name.
func TestOwnSkillHasHookName(t *testing.T) {
	dir := home(t, map[string]string{own[1:] + "check/SKILL.md": "mine", own[1:] + "guard/SKILL.md": "mine"})
	cfg := only("claude")
	apply(t, dir, cfg, "")
	os.Remove(dir + "/.claude/skills/guard")
	write(t, dir+"/"+claudeFile, "{}")
	if j := apply(t, dir, cfg, "claude/guard"); j.Changes != 2 {
		t.Error(j.Text)
	}
	if text(dir+"/.claude/skills/guard/SKILL.md") != "mine" || !strings.Contains(text(dir+"/"+claudeFile), "guard") {
		t.Error("not both are back")
	}
	undo(t, dir)
	apply(t, dir, cfg, "claude/guard")
	uninstall(t, dir)
	if len(links(t, dir)) != 0 {
		t.Error(links(t, dir))
	}
	if parts := Parts(dir); len(slices.Compact(slices.Sorted(slices.Values(parts)))) != len(parts) {
		t.Error(parts)
	}
}

// TestOwnSkillFirst: the user's own wins over pf's with the same name, and not over what a harness has already.
func TestOwnSkillFirst(t *testing.T) {
	skillsAre(t, oldSkills)
	dir := home(t, map[string]string{".codex/skills/mine/SKILL.md": "Codex's"})
	cfg := only("claude,codex", "unslop", "correct")
	apply(t, dir, cfg, "")
	pfs := tree(t, dir)
	write(t, dir+own+"unslop/SKILL.md", "mine")
	write(t, dir+own+"mine/SKILL.md", "mine")
	write(t, dir+"/.claude/skills/unslop/.DS_Store", "\xff")
	before := tree(t, dir)
	j := apply(t, dir, cfg, "")
	j.has(t, "unslop         update", "mine           "+string(Taken))
	want := map[string]string{"/.claude/skills/unslop": own + "unslop", "/.agents/skills/unslop": own + "unslop", "/.claude/skills/mine": own + "mine"}
	same(t, "links", links(t, dir), want)
	undo(t, dir)
	delete(before, "/.claude/skills/unslop/.DS_Store")
	sameHome(t, "undone", dir, before, nil)
	apply(t, dir, cfg, "")
	os.RemoveAll(dir + "/.config")
	apply(t, dir, cfg, "")
	sameHome(t, "pf's again", dir, pfs, nil)

	// A user changes pf's and moves it to their own folder.
	write(t, dir+"/.claude/skills/unslop/SKILL.md", "better")
	os.MkdirAll(dir+own, 0o755)
	os.Rename(dir+"/.claude/skills/unslop", dir+own+"unslop")
	both := apply(t, dir, cfg, "")
	if both.has(t, "unslop         add", "unslop         update"); strings.Contains(both.Text, "write like a person") {
		t.Errorf("the plan says of the user's own skill what pf's does:\n%s", both.Text)
	}
	if len(links(t, dir)) != 2 {
		t.Error(links(t, dir))
	}
	// They put a folder in place of the link. It stays, until they ask for the link.
	os.Remove(dir + "/.claude/skills/unslop")
	write(t, dir+"/.claude/skills/unslop/SKILL.md", "for Claude")
	apply(t, dir, cfg, "").has(t, "unslop         "+string(Changed))
	apply(t, dir, cfg, "claude/unslop")
	if text(dir+"/.claude/skills/unslop/SKILL.md") != "better" {
		t.Error("no link")
	}
	undo(t, dir)
	if text(dir+"/.claude/skills/unslop/SKILL.md") != "for Claude" || text(dir+own+"unslop/SKILL.md") != "better" {
		t.Error("the user's is not back")
	}
}

// TestOwnSkillStops stops a run after each step, and finishes and undoes it.
func TestOwnSkillStops(t *testing.T) {
	everyCase(t)
	cfg := only("claude", "unslop", "correct")
	mine := func(dir string) {
		write(t, dir+own+"unslop/SKILL.md", "mine")
		write(t, dir+own+"new/SKILL.md", "mine")
	}
	for name, c := range map[string]struct {
		before func(dir string) // what is there before the run that stops
		build  func(dir string) (*Job, error)
	}{
		"in":   {func(dir string) { apply(t, dir, cfg, ""); mine(dir) }, func(dir string) (*Job, error) { return Plan(dir, cfg, "") }},
		"back": {func(dir string) { apply(t, dir, cfg, ""); mine(dir); apply(t, dir, cfg, "") }, func(dir string) (*Job, error) { return Undo(dir) }},
		"gone": {func(dir string) { mine(dir); apply(t, dir, cfg, ""); os.RemoveAll(dir + "/.config") }, func(dir string) (*Job, error) { return Plan(dir, cfg, "") }},
		"out":  {func(dir string) { mine(dir); apply(t, dir, cfg, "") }, Remove},
	} {
		skillsAre(t, oldSkills)
		dir := home(t, nil)
		c.before(dir)
		before, beforeTo := tree(t, dir), links(t, dir)
		do(t, func() (*Job, error) { return c.build(dir) })
		after, afterTo := tree(t, dir), links(t, dir)
		steps := 0
		for n := 1; ; n++ {
			dir = home(t, nil)
			c.before(dir)
			if !cut(t, n, func() (*Job, error) { return c.build(dir) }) {
				break
			}
			steps++
			what := fmt.Sprintf("%s: stopped at %d", name, n)
			if open(t, dir) != "" {
				resume(t, dir)
			}
			sameHome(t, what, dir, after, afterTo)

			dir = home(t, nil)
			c.before(dir)
			cut(t, n, func() (*Job, error) { return c.build(dir) })
			if open(t, dir) != "" && name != "back" {
				undo(t, dir)
				sameHome(t, what+", undone", dir, before, beforeTo)
			}
		}
		if steps < 4 {
			t.Errorf("%s has only %d steps", name, steps)
		}
	}
}

// TestOwnSkillsLinked: the user's folder and a harness's can be one, or links to each other. pf makes no link to itself.
func TestOwnSkillsLinked(t *testing.T) {
	skillsAre(t, oldSkills)
	cfg := only("claude,codex", "unslop", "correct")
	dir := home(t, nil)
	apply(t, dir, cfg, "")
	write(t, dir+"/.claude/skills/mine/SKILL.md", "mine")
	os.MkdirAll(dir+"/.config/pathfinder", 0o755)
	os.Rename(dir+"/.claude/skills", dir+own[:len(own)-1])
	link(t, dir+own[:len(own)-1], dir+"/.claude/skills")
	moved := tree(t, dir+own)
	apply(t, dir, cfg, "")
	if j := apply(t, dir, cfg, ""); j.Changes != 0 {
		t.Error(j.Text)
	}
	same(t, "the user's folder", tree(t, dir+own), moved)
	if len(links(t, dir+own)) != 0 || text(dir+"/.agents/skills/mine/SKILL.md") != "mine" {
		t.Error(links(t, dir))
	}
	uninstall(t, dir)
	same(t, "out", tree(t, dir+own), moved)

	// The same without an apply in between.
	for name, back := range map[string]func(*testing.T, string) *Job{"uninstall": uninstall, "rollback": undo} {
		for _, to := range []string{own[:len(own)-1], own + "mine/more"} {
			dir = home(t, nil)
			apply(t, dir, cfg, "")
			os.MkdirAll(filepath.Dir(dir+to), 0o755)
			os.Rename(dir+"/.claude/skills", dir+to)
			link(t, dir+to, dir+"/.claude/skills")
			write(t, dir+to+"/unslop/.pf-write-7", "mine")
			moved = tree(t, dir+own)
			back(t, dir).has(t, "unslop         "+string(Yours))
			same(t, name+to, tree(t, dir+own), moved)
		}
	}

	// With no skill of pf's in it, pf adds none.
	dir = home(t, map[string]string{own[1:] + "mine/SKILL.md": "mine"})
	link(t, dir+own[:len(own)-1], dir+"/.claude/skills")
	apply(t, dir, cfg, "").has(t, "unslop         "+string(Yours))
	if left := tree(t, dir+own); len(left) != 3 {
		t.Error(left)
	}

	// One skill in it is a link to a harness's.
	dir = home(t, map[string]string{".claude/skills/mine/SKILL.md": "mine"})
	apply(t, dir, cfg, "")
	link(t, dir+"/.claude/skills/mine", dir+own+"mine")
	link(t, dir+"/.claude/skills/unslop", dir+own+"unslop")
	files := tree(t, dir+"/.claude")
	apply(t, dir, cfg, "")
	same(t, "Claude Code's", tree(t, dir+"/.claude"), files)
	if text(dir+"/.agents/skills/mine/SKILL.md") != "mine" || text(dir+"/.agents/skills/unslop/SKILL.md") != "one" {
		t.Error(links(t, dir))
	}
	uninstall(t, dir)
	if text(dir+own+"mine/SKILL.md") != "mine" {
		t.Error("the user's skill is gone")
	}
	// The link has another name.
	for _, first := range []bool{true, false} {
		dir = home(t, nil)
		apply(t, dir, cfg, "")
		link(t, dir+"/.claude/skills/unslop", dir+own+"style")
		if first {
			apply(t, dir, cfg, "")
		}
		uninstall(t, dir)
		if text(dir+own+"style/SKILL.md") != "one" {
			t.Error("the user's link goes nowhere")
		}
	}
}

// TestOwnSkillsAuto: a harness that auto does not find keeps its links.
func TestOwnSkillsAuto(t *testing.T) {
	dir := home(t, map[string]string{own[1:] + "mine/SKILL.md": "mine", ".claude/x": "", ".codex/x": ""})
	apply(t, dir, only("auto"), "")
	os.Rename(dir+"/.codex", dir+"/away")
	if j := apply(t, dir, only("auto"), ""); j.Changes != 0 || len(links(t, dir)) != 2 {
		t.Error(j.Text, links(t, dir))
	}
}

// TestOwnSkillLinkOfYours: a link that the user made stays, whatever it goes to, and so does all behind it.
func TestOwnSkillLinkOfYours(t *testing.T) {
	cfg := only("claude")
	for _, first := range []bool{true, false} {
		dir := home(t, map[string]string{own[1:] + "mine/SKILL.md": "mine"})
		link(t, dir+own+"mine", dir+"/.claude/skills/mine")
		if first {
			apply(t, dir, cfg, "")
		}
		uninstall(t, dir)
		same(t, "the same link", links(t, dir), map[string]string{"/.claude/skills/mine": own + "mine"})
	}
	dir := home(t, map[string]string{own[1:] + "mine/SKILL.md": "mine", "else/.pf-write-7": "mine"})
	apply(t, dir, cfg, "")
	os.Remove(dir + "/.claude/skills/mine")
	link(t, dir+"/else", dir+"/.claude/skills/mine")
	uninstall(t, dir)
	if text(dir+"/.claude/skills/mine/.pf-write-7") != "mine" {
		t.Error("a file behind the user's link is gone")
	}
	// A link in a skill of pf's.
	skillsAre(t, oldSkills)
	dir = home(t, map[string]string{"else/.pf-write-7": "mine"})
	apply(t, dir, only("claude", "unslop"), "")
	os.RemoveAll(dir + "/.claude/skills/unslop/a")
	link(t, dir+"/else", dir+"/.claude/skills/unslop/a")
	uninstall(t, dir)
	if text(dir+"/else/.pf-write-7") != "mine" {
		t.Error("a file behind a link in the skill is gone")
	}
	// The user put the link in place of pf's skill.
	dir = home(t, nil)
	apply(t, dir, only("claude", "unslop"), "")
	write(t, dir+own+"unslop/SKILL.md", "mine")
	os.RemoveAll(dir + "/.claude/skills/unslop")
	link(t, dir+own+"unslop", dir+"/.claude/skills/unslop")
	apply(t, dir, only("claude", "unslop"), "")
	uninstall(t, dir)
	same(t, "in place of pf's", links(t, dir), map[string]string{"/.claude/skills/unslop": own + "unslop"})
}

// TestOwnSkillOtherCase: pf's goes also for a name that is the same only without its capitals.
func TestOwnSkillOtherCase(t *testing.T) {
	skillsAre(t, oldSkills)
	dir := home(t, map[string]string{own[1:] + "Unslop/SKILL.md": "mine"})
	cfg := only("claude", "unslop", "correct")
	apply(t, dir, cfg, "")
	if there, _ := os.ReadDir(dir + "/.claude/skills"); len(there) != 2 || text(dir+"/.claude/skills/Unslop/SKILL.md") != "mine" {
		t.Error(there)
	}
	uninstall(t, dir)
	if _, err := os.Stat(dir + "/.claude"); err == nil {
		t.Error("something stayed")
	}
}

// TestT3FileForFolder: in the copy, a file can take the place of a folder, and a folder that of a file.
func TestT3FileForFolder(t *testing.T) {
	everyCase(t)
	file, folder := map[string]string{"x": "file"}, map[string]string{"x/one.md": "1", "x/y/two.md": "2"}
	for _, way := range [][2]map[string]string{{file, folder}, {folder, file}} {
		for n := 1; ; n++ {
			dir := home(t, map[string]string{t3Settings[1:]: agyOn, own[1:] + "mine/SKILL.md": "mine"})
			put := func(files map[string]string) {
				os.RemoveAll(dir + own + "mine/x")
				for name, text := range files {
					write(t, dir+own+"mine/"+name, text)
				}
			}
			is := func(files map[string]string) {
				t.Helper()
				for _, plugin := range t3Plugins(t, dir) {
					for name, text := range files {
						if plugin["skills/mine/"+name] != text {
							t.Errorf("stopped at %d: %v", n, keys(plugin))
						}
					}
				}
			}
			put(way[0])
			apply(t, dir, agyInT3(), "")
			put(way[1])
			finder, _ := filepath.Glob(dir + "/.t3/userdata/providers/antigravity/*/config/plugins/pathfinder/skills/mine/x/y")
			for _, at := range finder {
				write(t, at+"/.DS_Store", "\xff")
			}
			stopped := cut(t, n, func() (*Job, error) { return Plan(dir, agyInT3(), "") })
			if open(t, dir) != "" {
				resume(t, dir)
			}
			if !stopped || open(t, dir) == "" && n > 2 {
				is(way[1])
				undo(t, dir)
				is(way[0])
			}
			if !stopped {
				break
			}
		}
	}
}

// TestRelink: a link that is not as the plan saw it stays.
func TestRelink(t *testing.T) {
	dir := home(t, map[string]string{"file": "mine"})
	link(t, "theirs", dir+"/link")
	for _, c := range [][3]string{{"link", "", "x"}, {"link", "ours", "x"}, {"link", "ours", ""}, {"file", "", "x"}, {"gone", "ours", "x"}} {
		if err := relink(dir+"/"+c[0], c[1], c[2]); err == nil {
			t.Errorf("%v: no error", c)
		}
	}
	if links(t, dir)["/link"] != "theirs" || text(dir+"/file") != "mine" || len(tree(t, dir)) != 3 {
		t.Error(tree(t, dir), links(t, dir))
	}
}

// TestOwnSkillsGrok: Grok reads what Claude Code has, so it gets no link of its own.
func TestOwnSkillsGrok(t *testing.T) {
	skillsAre(t, oldSkills)
	dir := home(t, map[string]string{own[1:] + "mine/SKILL.md": "mine"})
	apply(t, dir, only("grok"), "")
	same(t, "alone", links(t, dir), map[string]string{"/.agents/skills/mine": own + "mine"})
	apply(t, dir, only("claude,grok"), "")
	same(t, "with Claude Code", links(t, dir), map[string]string{"/.claude/skills/mine": own + "mine"})
	apply(t, dir, only("grok"), "")
	same(t, "alone again", links(t, dir), map[string]string{"/.agents/skills/mine": own + "mine"})
}

// TestOwnSkillsT3: the plugin in T3 Code's folder has a copy, since that folder is not the user's.
func TestOwnSkillsT3(t *testing.T) {
	dir := home(t, map[string]string{t3Settings[1:]: agyOn, own[1:] + "mine/SKILL.md": "mine", own[1:] + "picture/SKILL.md": "x", own[1:] + "picture/a.png": "\xff"})
	apply(t, dir, agyInT3(), "")
	for id, plugin := range t3Plugins(t, dir) {
		if plugin["skills/mine/SKILL.md"] != "mine" || plugin["skills/picture/SKILL.md"] != "" {
			t.Errorf("%s: %v", id, plugin)
		}
	}
	write(t, dir+own+"mine/SKILL.md", "newer")
	apply(t, dir, agyInT3(), "")
	for id, plugin := range t3Plugins(t, dir) {
		if plugin["skills/mine/SKILL.md"] != "newer" {
			t.Errorf("%s: %v", id, plugin)
		}
	}
	// The plugin has no more files than pf can read again.
	for i := range 2 * maxPlugin / 3 {
		write(t, fmt.Sprintf("%s%smany/%d.md", dir, own, i), "x")
		write(t, fmt.Sprintf("%s%smore/%d.md", dir, own, i), "x")
	}
	write(t, dir+own+"many/SKILL.md", "many")
	write(t, dir+own+"more/SKILL.md", "more")
	apply(t, dir, agyInT3(), "").has(t, "so it goes without: more, picture")
	write(t, dir+t3Settings, "{}")
	write(t, dir+own+"picture/a.png", "")
	write(t, dir+own+"picture/SKILL.md", "")
	os.RemoveAll(dir + own + "more/1.md")
	apply(t, dir, agyInT3(), "").has(t, "so it goes without: more\n  note: Antigravity is off")
	if j := apply(t, dir, agyInT3(), ""); j.Changes != 0 || j.Skipped {
		t.Error(j.Text)
	}
	for id, plugin := range t3Plugins(t, dir) {
		if plugin["skills/many/SKILL.md"] != "many" || plugin["skills/more/SKILL.md"] != "" {
			t.Errorf("%s: %v", id, keys(plugin))
		}
	}
	// A stop halfway leaves the files of both.
	os.RemoveAll(dir + own + "many")
	for _, id := range []string{"first", "second"} {
		if !cut(t, 2*maxPlugin/3+4, func() (*Job, error) { return Plan(dir, agyInT3(), "") }) {
			t.Fatal("no stop")
		}
		if id == "first" {
			undo(t, dir)
		} else {
			resume(t, dir)
		}
		for _, plugin := range t3Plugins(t, dir) {
			if first := plugin["skills/many/SKILL.md"] == "many"; first != (id == "first") || first == (plugin["skills/more/SKILL.md"] == "more") {
				t.Errorf("%s: %v", id, keys(plugin))
			}
		}
	}
	uninstall(t, dir)
	if len(links(t, dir)) != 0 || len(t3Plugins(t, dir)) != 0 {
		t.Error(links(t, dir))
	}
}

// TestOwnSkillsByCase: two names that differ only in their capitals are two skills, where a disk can hold both.
func TestOwnSkillsByCase(t *testing.T) {
	dir := home(t, map[string]string{".config/pathfinder/skills/Two/SKILL.md": "a", ".config/pathfinder/skills/two/SKILL.md": "b"})
	if own := dir + "/.config/pathfinder/skills/"; text(own+"Two/SKILL.md") == text(own+"two/SKILL.md") { // one folder, with the text that came last
		t.Skip("this disk cannot")
	}
	apply(t, dir, only("claude"), "")
	if text(dir+"/.claude/skills/Two/SKILL.md") != "a" || text(dir+"/.claude/skills/two/SKILL.md") != "b" {
		t.Error(skillsAt(dir, ".claude/skills"))
	}
}
