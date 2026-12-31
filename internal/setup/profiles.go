package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// A profile is a second account of the same harnesses. Each harness in it has a folder of its own, such as ~/.claude-work,
// and a run of pf goes through all profiles.

// harness is a tool in one profile.
type harness struct {
	tool
	profile string   // "" is the default one
	others  []string // the added profiles
}

// called gives the harness with this name in a profile, or one with only the name. others are the added profiles.
func called(name, profile string, others ...string) harness {
	h := harness{tool{name: name, title: name}, profile, others}
	for _, t := range tools {
		if t.name == name {
			h.tool = t
		}
	}
	if profile != "" {
		h.title += " (" + profile + ")"
	}
	return h
}

// in gives the harnesses that the profile of these settings can have.
func in(cfg config.Config) (all []harness) {
	for _, t := range tools {
		if cfg.Profile == "" || slices.Contains(config.ProfileHarnesses, t.name) {
			all = append(all, called(t.name, cfg.Profile, cfg.Profiles...))
		}
	}
	return all
}

// id is the name of the harness in its profile, such as claude-work.
func (h harness) id() string {
	if h.profile == "" {
		return h.name
	}
	return h.name + "-" + h.profile
}

// planner works out one run. It goes through the profiles, and each step adds to the record.
type planner struct {
	home, only string
	all        []config.Config // of each profile, the default one first, and with nothing in it for one that is gone
	left       []string        // the ids of the harnesses with a folder that pf leaves alone
	waiting    []Folder
	notes, old Notes
	skills     skillNotes
	record     record
	files      []File
	calls      bool
	done       map[string]File  // what the run does with each real file that can have instructions
	hooked     map[string]bool  // the real files with hooks
	states     map[string]State // what the run does with each skill
}

// Folder is the folder of a harness for an added profile. It was there before the profile, so pf uses it only after a yes.
type Folder struct{ Profile, Path string }

// newPlanner starts a run for these settings of each profile.
func newPlanner(home, only string, all []config.Config, notes Notes, skills skillNotes) *planner {
	p := &planner{home: home, only: only, notes: notes, skills: skills, done: map[string]File{}, hooked: map[string]bool{}, states: map[string]State{}}
	now, _ := config.Load(home)
	p.all = withGone(all, notes, skills, now.Profiles...)
	roots := map[string]string{} // the harness that has each real folder
	for _, cfg := range p.all {
		for _, h := range in(cfg) {
			root := h.root(home)
			real, err := filepath.EvalSymlinks(root)
			if err != nil {
				real = root
			}
			if cfg.Profile == "" {
				roots[real] = h.title
				continue
			}
			notes.claim(root, cfg.Profile)
			skills.claim(real, cfg.Profile)
			if !h.chosen(home, cfg) {
				continue
			}
			f := File{Harness: h.name, Title: h.title, Profile: h.profile, Path: root, Target: real}
			if first := roots[real]; first != "" {
				f.Err = fmt.Errorf("this is also the folder of %s. A profile needs one of its own", first)
			} else if there, _ := os.ReadDir(root); len(there) > 0 && !cfg.Adopt && !notes.under(root) && !skills.under(real) {
				p.waiting = append(p.waiting, Folder{cfg.Profile, root})
				f.Hint = "this folder was there before the profile, so pf leaves it alone. To use it: pf profile add " + cfg.Profile + " --existing"
			}
			if roots[real] = h.title; f.Err == nil && f.Hint == "" {
				continue
			}
			p.left = append(p.left, h.id())
			if only == "" {
				p.files = append(p.files, f)
			}
		}
	}
	return p
}

// withGone adds a profile without harnesses for each one that pf has a note of and the settings do not name any more. was
// has the names that the settings file still has: this run can take one out.
func withGone(all []config.Config, notes Notes, skills skillNotes, was ...string) []config.Config {
	all = slices.Clone(all)
	var gone []string
	add := func(name string) {
		if name != "" && !slices.Contains(gone, name) && !slices.ContainsFunc(all, func(c config.Config) bool { return c.Profile == name }) {
			gone = append(gone, name)
		}
	}
	for _, note := range notes {
		add(note.Profile)
	}
	for _, note := range skills {
		add(note.Profile)
	}
	for _, name := range was {
		add(name)
	}
	slices.Sort(gone)
	for _, name := range gone {
		all = append(all, config.Config{Profile: name})
	}
	for i := range all { // in a session of one that is gone, the harness's variable still names that one's folder
		all[i].Profiles = slices.Concat(all[i].Profiles, gone)
	}
	return all
}

// claim gives a profile the notes on files in its folder that are from before it: with CODEX_HOME, pf can have added to
// that folder already.
func (n Notes) claim(root, profile string) {
	for path, note := range n {
		if note.Profile == "" && strings.HasPrefix(path, root+"/") {
			own := *note
			own.Profile = profile
			n[path] = &own
		}
	}
}

func (n Notes) under(root string) bool {
	for path := range n {
		if strings.HasPrefix(path, root+"/") {
			return true
		}
	}
	return false
}

func (n skillNotes) claim(root, profile string) {
	for at, note := range n {
		if note.Profile == "" && strings.HasPrefix(at, root+"/") {
			own := *note
			own.Profile = profile
			n[at] = &own
		}
	}
}

func (n skillNotes) under(root string) bool {
	for at := range n {
		if strings.HasPrefix(at, root+"/") {
			return true
		}
	}
	return false
}

// harnesses gives those of a profile that pf plans for.
func (p *planner) harnesses(cfg config.Config) []harness {
	return slices.DeleteFunc(in(cfg), func(h harness) bool { return slices.Contains(p.left, h.id()) })
}

// settings gives those of a profile.
func (p *planner) settings(profile string) config.Config {
	at := slices.IndexFunc(p.all, func(c config.Config) bool { return c.Profile == profile })
	if at < 0 {
		return config.Config{Profile: profile}
	}
	return p.all[at]
}

// sharedSkills is the folder that several harnesses read, in every profile.
const sharedSkills = ".agents/skills"

// shares reports whether the harness reads the shared folder too.
func (h harness) shares() bool { return h.name != "claude" && h.name != "hermes" }

// common reports whether a skill goes in the shared folder. Every profile reads that one, so it gets only a skill that is
// the same in each of them, also in one whose folder pf leaves alone. What only added profiles have stays out of it, and so
// does a skill of which an added profile has the user's own version: that one would get both.
func (p *planner) common(name string) bool {
	var wanted []content
	first, added, theirs := false, false, false
	for _, cfg := range p.all {
		readers := slices.DeleteFunc(in(cfg), func(h harness) bool { return !h.shares() || !h.chosen(p.home, cfg) })
		if len(readers) == 0 {
			continue
		}
		first, added = first || cfg.Profile == "", added || cfg.Profile != ""
		theirs = theirs || slices.ContainsFunc(readers, func(h harness) bool { return p.theirs(h, name) })
		var want content
		if slices.Contains(skillsOn(p.home, cfg), name) {
			want = readers[0].shipped(p.home, name)
		}
		wanted = append(wanted, want)
	}
	return !added || first && !theirs && !slices.ContainsFunc(wanted, func(want content) bool { return !want.same(wanted[0]) })
}

// sharedAt reports whether this is the real folder that several harnesses read.
func (p *planner) sharedAt(folder string) bool {
	real, err := edit.Real(filepath.Join(p.home, sharedSkills, skillFile))
	return err == nil && filepath.Dir(real) == folder
}

// theirs reports whether a harness has the user's own version of a skill in its own folder, or one of pf's that they changed.
func (p *planner) theirs(h harness, name string) bool {
	at, err := edit.Real(filepath.Join(h.root(p.home), "skills", name))
	if shared, _ := edit.Real(filepath.Join(p.home, sharedSkills, name)); err != nil || at == shared {
		return false
	}
	now, err := look(at)
	note := p.skills[at]
	return err != nil || now != nil && (note == nil || !now.same(note.Files))
}

// mixes reports whether this skill in this folder of an added profile would also be there for another profile, through a
// link, and that one does not have the same.
func (p *planner) mixes(h harness, folder, name string) bool {
	if h.profile == "" {
		return false
	}
	is := func(dir string) bool {
		real, err := edit.Real(filepath.Join(dir, skillFile))
		return err == nil && filepath.Dir(real) == folder
	}
	same := func(cfg config.Config) bool {
		return slices.Contains(skillsOn(p.home, cfg), name) && called(h.name, cfg.Profile).shipped(p.home, name).same(h.shipped(p.home, name))
	}
	if p.sharedAt(folder) {
		if h.shares() {
			return !p.common(name)
		}
		return slices.ContainsFunc(p.all, func(cfg config.Config) bool { return !same(cfg) })
	}
	return slices.ContainsFunc(p.all, func(cfg config.Config) bool {
		return cfg.Profile != h.profile && slices.ContainsFunc(in(cfg), func(other harness) bool {
			return is(filepath.Join(other.root(p.home), "skills")) && !(other.chosen(p.home, cfg) && same(cfg))
		})
	})
}

// wants reports whether the settings still name a skill that pf has put at this place. An extension is always on, but for T3 Code.
func (p *planner) wants(at string, note *skillNote) bool {
	cfg := p.settings(note.Profile)
	h := called(note.Harness, note.Profile, cfg.Profiles...)
	switch {
	case note.T3 && !cfg.T3, !slices.Contains(cfg.Harnesses, config.Auto) && !h.chosen(p.home, cfg):
		return false
	case note.Name == extension:
		return true
	case !slices.Contains(skillsOn(p.home, cfg), note.Name):
		return false
	case !note.T3 && p.mixes(h, filepath.Dir(at), note.Name):
		return false
	case !h.shares():
		return true
	}
	place := func(dir string) string {
		real, err := edit.Real(filepath.Join(dir, note.Name))
		if err != nil {
			return ""
		}
		return real
	}
	shared, own := place(filepath.Join(p.home, sharedSkills)), place(filepath.Join(h.root(p.home), "skills"))
	return shared == own || at != own && at != shared || p.common(note.Name) == (at == shared)
}

// taken reports whether one of the folders has something with the skill's name, other than what this run takes out.
func (p *planner) taken(dirs []string, name string) bool {
	return slices.ContainsFunc(dirs, func(dir string) bool {
		place := filepath.Join(dir, name)
		if _, err := os.Lstat(place); err != nil {
			return false
		}
		at, err := edit.Real(place)
		if note := p.skills[at]; err == nil && note != nil && !p.wants(at, note) {
			_, state := takeOutSkill(p.home, at, note)
			return state != TakeOut
		}
		return true
	})
}

var errOtherProfile = errors.New("another profile has this same file, through a link. Each one needs its own, since the hooks name their profile")
