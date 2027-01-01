package setup

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// SkillLines says in a few words what each skill of pf's is for, in the order of the wizard. The plan shows it too.
var SkillLines = []struct{ Name, Line string }{
	{"peer-review", "a second agent reviews the work"},
	{"babysit-pr", "follow a pull request until it can merge"},
	{"full-stop", "take a change to a finished pull request"},
	{"catch-up", "get back into an old thread"},
	{"unslop", "write like a person"},
	{"blast-radius", "what a change could break elsewhere"},
	{"correct", "make repeated mistakes impossible"},
	{"create-verification-skill", "drive your app as a user does"},
	{"context7", "current docs for a library; asks a service"},
	{"rails-patterns", "Rails 8 idioms"},
	{"active-record-patterns", "Rails models and queries"},
	{"rspec-tdd", "tests with RSpec"},
}

// A skill is a folder of text files, and so is the extension for Pi or Hermes. Unlike a file with hooks, all of it is pf's or none of it is:
// pf adds, updates and takes out a skill only when each file is as pf wrote it. So there is
// nothing to merge, and one change holds the whole skill as it was and as it will be.

//go:embed skills
var embedded embed.FS

var skillFiles fs.FS = embedded // a test puts other versions here

const skillFile = "SKILL.md"

// content is a skill: the text of each file, by its path in the skill's folder. A nil one is not there. One of the
// user's own is a link, see linked.
type content map[string]string

func has(t content, name string) bool { _, ok := t[name]; return ok }

func (t content) same(other content) bool { return maps.Equal(t, other) }

// between reports whether each file is as in one of the two. That is also what a run that was
// cut off leaves.
func (t content) between(a, b content) bool {
	is := func(other content, name string) bool {
		text, ok := t[name]
		want, wanted := other[name]
		return ok == wanted && text == want
	}
	for _, name := range paths(t, a, b) {
		if !is(a, name) && !is(b, name) {
			return false
		}
	}
	return true
}

// paths gives each path that is in one of them.
func paths(trees ...content) (all []string) {
	for _, t := range trees {
		all = append(all, slices.Collect(maps.Keys(t))...)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// shipped gives a skill as this pf writes it. The user's own comes before one of pf's with the same name. An extension
// can have skills in it.
func (h harness) shipped(home, name string, skills ...string) content {
	if len(skills) > 0 {
		files := h.shipped(home, name)
		for _, skill := range skills {
			parts := h.shipped(home, skill)
			if parts[linked] != "" {
				parts = parts.ownFiles()
			}
			if len(files)+len(parts) > maxPlugin { // pf could not read the plugin again
				continue
			}
			for at, text := range parts {
				files["skills/"+skill+"/"+at] = text
			}
		}
		return files
	}
	switch {
	case name == extension && h.name == "hermes":
		return content{"__init__.py": hermesPlugin, "plugin.yaml": hermesManifest}
	case name == extension && h.name == "antigravity":
		return content{"plugin.json": antigravityManifest, "hooks.json": antigravityHooks}
	case name == extension:
		return content{"index.ts": piExtension}
	}
	if own := ownSkill(home, h.profile, name); own != nil {
		return own
	}
	files := content{}
	root := path.Join("skills", name)
	_ = fs.WalkDir(skillFiles, root, func(at string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := fs.ReadFile(skillFiles, at)
			files[strings.TrimPrefix(at, root+"/")] = string(data)
		}
		return err
	})
	return files
}

// More than this is not a skill of pf's, and pf does not read on. While an update of the plugin with skills in it runs,
// its folder can have the files of both versions.
const (
	maxFiles  = 2 * maxPlugin
	maxPlugin = 100
	maxSize   = 1 << 20
)

// pythonCache is a folder that Python makes next to a file that it loads, as Hermes does with our plugin.
const pythonCache = "__pycache__"

// cacheFile has the name that Python gives such a file, as in __init__.cpython-314.pyc.
var cacheFile = regexp.MustCompile(`^([^.]+)\.[a-z]+-?[0-9]+(?:\.opt-[0-9a-z]+)?\.pyc$`)

// look reads the skill in a folder. The error is for a folder that pf cannot have written, or whose
// files its records cannot hold.
func look(dir string) (content, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if own, ok := lookLink(dir); ok {
		return own, nil
	}
	if err == nil && !info.IsDir() {
		err = errors.New("it is not a folder")
	}
	if err != nil {
		return nil, err
	}
	files := content{}
	err = filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == pythonCache {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() || d.Name() == ".DS_Store" || edit.Leftover(d.Name()) {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > maxSize || len(files) == maxFiles {
			return errors.New("it has something else than a few text files")
		}
		data, err := os.ReadFile(at)
		if err == nil && !utf8.Valid(data) {
			err = errors.New("it has a file that is not UTF-8 text")
		}
		name, _ := filepath.Rel(dir, at)
		if err == nil && !utf8.ValidString(name) {
			err = errors.New("it has a file with a name that is not UTF-8 text")
		}
		files[filepath.ToSlash(name)] = string(data)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 { // an empty folder is no skill
		return nil, nil
	}
	return files, nil
}

// skillNote is a skill that pf has put in a folder.
type skillNote struct {
	Harness string   `json:"harness"`
	Profile string   `json:"profile,omitempty"` // of the first one that wanted it
	Name    string   `json:"name"`
	Files   content  `json:"files"`
	Folders []string `json:"folders,omitempty"` // those above the skill that pf made, the deepest first
	T3      bool     `json:"t3,omitempty"`      // it is in a folder of T3 Code's
}

// skillNotes has a note for each skill, by its real folder.
type skillNotes map[string]*skillNote

// wrote reports whether pf has written this very skill, here or in a folder that the user moved since.
func (n skillNotes) wrote(name string, files content) bool {
	for _, note := range n {
		if note.Name == name && note.Files.same(files) {
			return true
		}
	}
	return false
}

// settle follows the folders that the user moved and linked, so each note is under the real one. A
// folder with none of the skills that pf wrote is another one.
func (n skillNotes) settle() {
	moved := map[string]string{}
	same := map[string]bool{} // the folders that still have one of the skills
	for at, note := range n {
		if real, err := edit.Real(at); err == nil && real != at {
			moved[at] = real
			now, _ := look(real)
			same[filepath.Dir(at)] = same[filepath.Dir(at)] || now != nil && now.same(note.Files)
		}
	}
	for at, real := range moved {
		if n[real] == nil && same[filepath.Dir(at)] {
			n[real] = n[at]
		}
		delete(n, at)
	}
}

// made gives the folders above dir that pf made, or will make now because they are not there.
func (n skillNotes) made(dir string, notes Notes) (folders []string) {
	for at := filepath.Dir(dir); at != filepath.Dir(at); at = filepath.Dir(at) {
		_, err := os.Lstat(at)
		ours := errors.Is(err, fs.ErrNotExist) || notes.made(at)
		for _, note := range n {
			ours = ours || slices.Contains(note.Folders, at)
		}
		if ours {
			folders = append(folders, at)
		}
	}
	return folders
}

// skillChange is what a run does to one skill.
type skillChange struct {
	Harness    string     `json:"harness"`
	Profile    string     `json:"profile,omitempty"`
	Name       string     `json:"name"`
	Target     string     `json:"target"` // its real folder
	Folders    []string   `json:"folders,omitempty"`
	Before     content    `json:"before"`
	After      content    `json:"after"`
	Scripts    []string   `json:"scripts,omitempty"` // the files in the user's version that can run
	NoteBefore *skillNote `json:"noteBefore"`
	NoteAfter  *skillNote `json:"noteAfter"`
}

// turned is the change that undoes c.
func (c skillChange) turned() skillChange {
	c.Before, c.After = c.After, c.Before
	c.NoteBefore, c.NoteAfter = c.NoteAfter, c.NoteBefore
	return c
}

// restores reports whether c puts back files that are not pf's: the user's own version, which an
// apply with --overwrite replaced. The record has the only copy.
func (c skillChange) restores() bool {
	return c.After != nil && (c.NoteAfter == nil || !c.NoteAfter.Files.same(c.After))
}

// keeps gives the reason to keep the record of c, or nil: it has the user's version, and something
// else is in its place.
func (c skillChange) keeps(state State) error {
	if c.restores() && (state == Changed || state == Odd || state == Yours) {
		return errors.New("you changed it since, and pf still has the version from before. Move this one away to get that one")
	}
	return nil
}

// on works out what c does to the skill as it is now.
func (c skillChange) on(home string) (now content, state State) {
	if place, err := edit.Real(c.Target); err == nil && inOwn(home, place) != "" { // the user moved it there since
		return nil, Yours
	}
	now, err := look(c.Target)
	switch {
	case err != nil:
		return nil, Odd
	case now.same(c.After) && now == nil:
		return now, Out
	case now.same(c.After):
		return now, Present
	case c.restores() && now.between(nil, c.After): // none of it, or the first part
		return now, Add
	case !now.between(c.Before, c.After) && now == nil:
		return now, Gone
	case !now.between(c.Before, c.After):
		return now, Changed
	case c.Before == nil:
		return now, Add
	case c.After == nil:
		return now, TakeOut
	}
	return now, Update
}

// skillDirs gives the folders in which a harness looks for a user's skills. pf writes to the first one.
func (h harness) skillDirs(home string) []string {
	own := filepath.Join(h.root(home), "skills")
	if h.shares() { // these read the shared folder too, and Codex's documentation names only that one
		return []string{filepath.Join(home, sharedSkills), own}
	}
	return []string{own}
}

// shelf is a place for folders of pf's, such as skills.
type shelf struct {
	dirs  []string // where the harness looks. pf writes to the first one
	names []string // the folders that pf can put there

	t3   bool     // it is in a folder of T3 Code's
	with []string // the skills in the extension
}

// shelves gives the places of a harness, for these skills. common tells which of them can go in the shared folder; nil is all.
// The others go in the harness's own folder.
func (h harness) shelves(home string, skills []string, common func(name string) bool) (all []shelf) {
	if dir := h.extensionDir(home); dir != "" {
		all = append(all, shelf{dirs: []string{filepath.Dir(dir)}, names: []string{extension}})
	}
	dirs := h.skillDirs(home)
	if !h.shares() || common == nil {
		return append(all, shelf{dirs: dirs, names: skills})
	}
	var shared, own []string
	for _, name := range skills {
		if common(name) {
			shared = append(shared, name)
		} else {
			own = append(own, name)
		}
	}
	return append(all, shelf{dirs: dirs, names: shared}, shelf{dirs: []string{dirs[1], dirs[0]}, names: own})
}

// planSkills works out the changes that give a harness the folders of a shelf.
func (p *planner) planSkills(h harness, shelf shelf, cfg config.Config, grok grok) (f File, changes []skillChange) {
	home, only, notes, done, dirs := p.home, p.only, p.skills, p.states, shelf.dirs
	f = File{Harness: h.name, Title: h.title, Profile: h.profile, Path: dirs[0]}
	if shelf.t3 {
		f.Title += inT3
	}
	target, err := edit.Real(filepath.Join(dirs[0], skillFile))
	if f.Target, f.Err = filepath.Dir(target), err; err != nil {
		f.Target = ""
		return f, nil
	}
	_, err = os.Stat(filepath.Dir(f.Target))
	anew := errors.Is(err, fs.ErrNotExist) // the user deleted all that the harness had
	var mixed []string
	for _, name := range shelf.names {
		if only != "" && only != h.id()+"/"+name {
			continue
		}
		if !shelf.t3 && name != extension && p.mixes(h, f.Target, name) {
			mixed = append(mixed, name)
			continue
		}
		at := filepath.Join(f.Target, name)
		if state := inOwn(home, at); state != "" {
			done[at] = state
			delete(notes, at)
			f.Parts = append(f.Parts, Part{name, state})
			continue
		}
		if theirs, err := edit.Real(filepath.Join(home, claudeFolder, "skills", name)); h.name == "grok" && grok.reads[skillCell] &&
			err == nil && theirs != at { // one in the shared folder would hide this one, also the user's own
			_, shared := done[at]
			there, ours := p.stays(theirs, name)
			if there && ours {
				if grok.gets[skillCell] = true; !shared {
					done[at] = Covered
				}
				continue
			}
			if there && !shared && notes[at] != nil { // the user has their own since, or Grok sees it only now
				done[at] = Covered
				continue
			}
			if there && !shared {
				f.Parts = append(f.Parts, Part{name, Taken})
				continue
			}
		}
		if state, shared := done[at]; shared {
			if state == Add || state == Update || state == Present {
				state = Shared
			}
			f.Parts = append(f.Parts, Part{name, state})
			continue
		}
		note, want := notes[at], h.shipped(home, name, shelf.with...)
		// What is in a folder of an added profile without a note is the user's, also if it is the same as pf's. So is what is in
		// a harness's own folder next to the shared one.
		own := h.profile != "" || h.shares() && !shelf.t3 && name != extension && !p.sharedAt(f.Target)
		now, err := look(at)
		state := Changed
		switch {
		case err != nil && note != nil:
			state = Odd
		case err != nil:
			state = Taken
		case now == nil && note == nil && p.taken(dirs[1:], name):
			state = Taken
		case now == nil && (note == nil || anew || only != "" || shelf.t3): // that folder is T3 Code's, which can make it anew
			state = Add
		case now == nil && want[linked] != "" && note.Files[linked] == "": // they took out pf's, and now have their own
			state = Add
		case now == nil:
			state = Gone
		case now.same(want):
			state = Present
		case note != nil && note.Files.same(now) || note == nil && !own && notes.wrote(name, now) || only != "" && note != nil:
			state = Update
		case note == nil:
			state = Taken
		}
		done[at] = state
		f.Parts = append(f.Parts, Part{name, state})
		if name == extension && (state == Add || state == Present || state == Update) {
			if !shelf.t3 {
				f.Hint = h.turnedOff(home)
			}
			if cfg.T3 && (shelf.t3 || h.name == "pi" || !T3(home)) {
				f.Hint = cmp.Or(f.Hint, h.t3Hint(home))
			}
		}
		if out := slices.DeleteFunc(slices.Clone(shelf.with), func(skill string) bool { return has(want, "skills/"+skill+"/"+skillFile) }); len(out) > 0 {
			left := fmt.Sprintf("the plugin can hold %d files, all of them text, so it goes without: %s", maxPlugin, strings.Join(out, ", "))
			f.Hint = strings.TrimSuffix(left+"\n  note: "+f.Hint, "\n  note: ")
		}
		after := &skillNote{h.name, h.profile, name, want, notes.made(at, p.old), shelf.t3}
		switch state {
		case Add, Update:
			changes = append(changes, skillChange{h.name, h.profile, name, at, after.Folders, now, want, scripts(at, now), note, after})
		case Present:
			if note != nil && note.Files.same(want) || want[linked] == "" && (note != nil || !own) {
				notes[at] = after
			} else { // the user made this very link, or brought this very skill
				delete(notes, at)
			}
		}
	}
	if len(mixed) > 0 {
		f.Hint = "through a link, this is also a folder of another profile. So pf leaves out what that one does not have: " + strings.Join(mixed, ", ")
	}
	return f, changes
}

// scripts gives the files of a skill that can run.
func scripts(dir string, files content) (names []string) {
	for _, name := range paths(files) {
		if info, err := os.Stat(filepath.Join(dir, name)); name != linked && err == nil && info.Mode()&0o100 != 0 {
			names = append(names, name)
		}
	}
	return names
}

// takeOutSkill works out the change that takes a skill out.
func takeOutSkill(home, at string, note *skillNote) (c skillChange, state State) {
	c = skillChange{Harness: note.Harness, Profile: note.Profile, Name: note.Name, Target: at, Folders: note.Folders, Before: note.Files, NoteBefore: note}
	_, state = c.on(home)
	return c, state
}

// stays reports whether a folder has a skill after the run, and whether that is pf's, or was before the user changed
// it or took it out. done has what the run does with it, if the plan for its harness came first.
func (p *planner) stays(at, name string) (there, ours bool) {
	if _, handled := p.states[at]; handled {
		return true, true
	}
	note := p.skills[at]
	if note != nil && !p.wants(at, note) {
		if _, state := takeOutSkill(p.home, at, note); state == TakeOut {
			return false, true
		}
	}
	now, err := look(at)
	return now != nil || err != nil, note != nil || now != nil && now.same(called("claude", "").shipped(p.home, name))
}

// dropSkills works out how to take out the skills that the settings do not name any more.
func (p *planner) dropSkills() {
	home, n, done := p.home, p.skills, p.states
	var changes []skillChange
	for _, at := range slices.Sorted(maps.Keys(n)) {
		note := n[at]
		plan, handled := done[at]
		if plan != Covered && (handled || p.wants(at, note)) {
			continue
		}
		c, state := takeOutSkill(home, at, note)
		if plan == Covered && state != TakeOut { // the note keeps what the user did, for when Grok needs its own again
			continue
		}
		if state == TakeOut {
			changes = append(changes, c)
		} else {
			delete(n, at)
		}
		if state != Out {
			p.files = group(p.files, c, state)
		}
	}
	// A folder stays while another skill has a note for it. Without the folder, one that the user
	// deleted would come back.
	for i, c := range changes {
		for at := range n {
			_, goes := slices.BinarySearchFunc(changes, at, func(c skillChange, at string) int { return cmp.Compare(c.Target, at) })
			if !goes && filepath.Dir(at) == filepath.Dir(c.Target) {
				changes[i].Folders = nil
			}
		}
	}
	p.record.Skills = append(p.record.Skills, changes...)
}

// group adds a skill to the entry of its folder.
func group(files []File, c skillChange, state State) []File {
	dir := filepath.Dir(c.Target)
	at := slices.IndexFunc(files, func(f File) bool { return f.Harness == c.Harness && f.Profile == c.Profile && f.Target == dir })
	if at < 0 {
		at = len(files)
		files = append(files, File{Harness: c.Harness, Title: called(c.Harness, c.Profile).title, Profile: c.Profile, Path: dir, Target: dir})
		if note := cmp.Or(c.NoteBefore, c.NoteAfter); note != nil && note.T3 {
			files[at].Title += inT3
		}
	}
	files[at].Parts = append(files[at].Parts, Part{c.Name, state})
	return files
}

// skill carries out one change. Each file is a step, and doing a part of them twice is harmless.
// SKILL.md comes last on the way in and first on the way out, since a skill without it does not load. A link goes
// before the files that take its place, and comes when those that were there are gone.
func (j *Job) skill(c skillChange, do func(error) error) error {
	if j.undo {
		c = c.turned()
	}
	place, err := edit.Real(c.Target) // the user can have moved the folder above it since the plan of a rollback
	if err != nil {
		return err
	}
	now, state := c.on(j.home)
	if state != Yours {
		edit.Sweep(place)
		for _, name := range append(paths(c.Before, c.After), skillFile) {
			file := filepath.Join(place, name)
			if real, err := filepath.EvalSymlinks(filepath.Dir(file)); err == nil && real == filepath.Dir(file) { // behind a link are files of the user's
				edit.Sweep(file)
			}
		}
	}
	if j.record.label(state, j.undo) != j.skills[c.Target] {
		return fmt.Errorf("%s changed while pf ran, and is not what the plan showed", c.Target)
	}
	if state == Add || state == Update || state == TakeOut {
		order := func(name string) int {
			_, stays := c.After[name]
			switch {
			case name == linked && stays:
				return 3
			case name == linked || !stays && c.After.blocks(name):
				return -1
			case name == skillFile:
				return 1
			case stays:
				return 0
			}
			return 2
		}
		names := slices.SortedStableFunc(slices.Values(paths(now, c.After)), func(a, b string) int { return cmp.Compare(order(a), order(b)) })
		for _, name := range names {
			text, stays := c.After[name]
			had, there := now[name]
			if name == linked {
				if text != had {
					c.sweep(c.Target)
					if err := do(relink(place, had, text)); err != nil {
						return err
					}
				}
				continue
			}
			file := filepath.Join(c.Target, name)
			if info, err := os.Lstat(file); stays && err == nil && info.IsDir() { // its files are gone by now
				c.sweep(file)
			}
			at, real, exists, err := edit.Read(file)
			switch {
			case stays == there && text == had:
				continue
			case err == nil && (exists != there || at != had || real != filepath.Join(place, name)):
				err = changedNow(file)
			case err != nil:
			case stays:
				err = edit.Write(file, text)
			default:
				err = edit.Remove(file)
			}
			if err := do(err); err != nil {
				return err
			}
		}
	}
	if state == Changed || state == Gone || state == Odd || state == Yours {
		return nil
	}
	if c.restores() {
		for _, name := range c.Scripts {
			file := filepath.Join(c.Target, name)
			info, err := os.Stat(file)
			if err == nil && info.Mode()&0o100 == 0 { // pf wrote it, and did not only leave it
				err = os.Chmod(file, 0o700)
			}
			if err != nil {
				return err
			}
		}
	}
	c.sweep("")
	for _, dir := range c.Folders {
		removeEmpty(dir)
	}
	return nil
}

// blocks reports whether a file with this name is in the way of one in t: it has the name of a folder there, or is in a
// folder that is a file there.
func (t content) blocks(name string) bool {
	return slices.ContainsFunc(paths(t), func(other string) bool {
		return strings.HasPrefix(other, name+"/") || strings.HasPrefix(name, other+"/")
	})
}

func changedNow(path string) error { return fmt.Errorf("%s changed while pf ran", path) }

// sweep removes the empty folders of a skill, also those from a run that was cut off. When the whole folder goes, so
// does what a program made in it by itself. taken is a folder whose place something else takes, or "". The Finder's file
// in that one is in the way.
func (c skillChange) sweep(taken string) {
	link := c.After[linked] != ""
	var dirs []string
	_ = filepath.WalkDir(c.Target, func(at string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, at)
		}
		if err == nil && taken != "" && strings.HasPrefix(at, taken+"/") && d.Name() == ".DS_Store" {
			_ = edit.Remove(at)
		}
		if err == nil && (c.After == nil || link) && filepath.Base(filepath.Dir(at)) == pythonCache && cacheFile.MatchString(d.Name()) {
			source, _ := filepath.Rel(c.Target, filepath.Join(filepath.Dir(filepath.Dir(at)), cacheFile.ReplaceAllString(d.Name(), "$1.py")))
			if _, ours := c.Before[filepath.ToSlash(source)]; ours { // Python made it from a file that goes too
				_ = edit.Remove(at)
			}
		}
		return nil
	})
	slices.Reverse(dirs) // so what is in a folder comes before the folder
	for _, dir := range dirs {
		removeEmpty(dir)
	}
}

func removeEmpty(dir string) {
	if info, err := os.Lstat(dir); err == nil && info.IsDir() {
		_ = edit.Remove(dir) // fails when something is in it
	}
}
