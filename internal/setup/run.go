package setup

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// A run changes the harnesses' files in steps, and any step can be the last one before the
// power goes. So pf first saves run.json, with all that it needs to finish the run or to
// undo it. Each step looks at the file first, so doing one twice is harmless. The last step
// of an apply renames run.json to last.json, which `pf rollback` uses.
//
// The command that started a run is the one that finishes it. `pf rollback` can also undo an
// apply or an uninstall that was cut off. A rollback that has to skip a file stays open, since
// its record can hold the only copy of a hook that the user changed.
//
// These files hold the text of the user's files, which can have keys in it: only the user can
// read them.
const (
	modelsFolder = "models" // with the models of each added profile, see ModelsFile

	runFile     = "run.json"
	lastFile    = "last.json"
	fileVersion = 1
)

// The kinds of a run, by the command that starts and finishes it.
const (
	Apply     = "apply"
	Rollback  = "rollback"
	Uninstall = "uninstall"
)

// record is one run.
type record struct {
	Version    int           `json:"version"`
	Kind       string        `json:"kind"`
	Notes      Notes         `json:"notes"` // from before the run
	SkillNotes skillNotes    `json:"skillNotes"`
	Files      []change      `json:"files"`
	Skills     []skillChange `json:"skills"` // after the files, so an empty folder goes with the last one

	Settings []SettingsFile  `json:"settings,omitempty"` // that the run saves, before the files
	Profiles *profilesChange `json:"profiles,omitempty"` // a run that adds or removes a profile
	Saved    bool            `json:"saved,omitempty"`    // the settings are saved, so what is there now is the user's
	Back     bool            `json:"back,omitempty"`     // the list of profiles is back, so that is the user's too

	Program *programChange `json:"program,omitempty"` // an upgrade. It goes last
}

// change is what a run does to one file. A nil text is a file that is not there.
type change struct {
	Harness    string       `json:"harness"`
	Profile    string       `json:"profile,omitempty"` // "" is the default one
	Block      bool         `json:"block,omitempty"`   // the file has the instructions, not the hooks
	Apart      bool         `json:"apart,omitempty"`   // the file has Grok's settings, see apart.go
	Path       string       `json:"path"`
	Target     string       `json:"target"`
	NewFolder  bool         `json:"newFolder,omitempty"` // pf made the file's folder
	Before     *string      `json:"before"`
	After      *string      `json:"after"`
	Parts      []partChange `json:"parts"`
	NoteBefore *Note        `json:"noteBefore"`
	NoteAfter  *Note        `json:"noteAfter"`
}

// profilesChange is the list of profiles in the settings, before and after a run.
type profilesChange struct {
	Before []string `json:"before"`
	After  []string `json:"after"`
}

// SettingsFile is a settings file that a run saves. A nil text is a file that is not there.
type SettingsFile struct {
	Path   string  `json:"path"`
	Target string  `json:"target"`
	Before *string `json:"before"`
	After  *string `json:"after"`
}

// save writes the settings of an apply. In a file that the user has changed since, it can still change the list of profiles
// when that is all. Otherwise the run stops here, since what it does to the harnesses goes with the settings.
func (r *record) save(home string, do func(error) error) error {
	for _, f := range r.Settings {
		now, target, exists, err := edit.Read(f.Path)
		if err != nil {
			return err
		}
		if exists && equal(&now, f.After) {
			continue
		}
		text := f.After
		if exists != (f.Before != nil) || now != deref(f.Before) || target != f.Target {
			ok := false
			if r.Profiles != nil && f.Path == config.Path(home) && f.onlyList() {
				if there, err := config.Parse(now); err == nil && slices.Equal(there.Profiles, r.Profiles.After) {
					continue // the run was here before, and stopped
				}
				text, ok, _ = relist(f.Path, now, r.Profiles.Before, r.Profiles.After)
			}
			if !ok {
				return fmt.Errorf("%s changed, so pf cannot save the settings of this run. Undo it with `pf rollback`, and start again", f.Path)
			}
		}
		if err := do(edit.Write(target, *text)); err != nil {
			return err
		}
	}
	return nil
}

// back works out how a way back puts the list of profiles in the settings as it was. The other settings stay. ok is false
// when there is nothing to put back, or the user has changed the list since.
func (r *record) back(home string) (text *string, target string, ok bool, err error) {
	if r.Profiles == nil || r.Back {
		return nil, "", false, nil
	}
	path := config.Path(home)
	now, target, exists, err := edit.Read(path)
	if err != nil {
		return nil, "", false, err
	}
	for _, f := range r.Settings {
		if f.Path == path && f.Target == target && exists && equal(&now, f.After) && f.onlyList() {
			return f.Before, target, true, nil
		}
	}
	text, ok, err = relist(path, now, r.Profiles.After, r.Profiles.Before)
	return text, target, ok, err
}

// onlyList reports whether the run changes nothing in the file but the list of profiles.
func (f SettingsFile) onlyList() bool {
	before, _ := config.Parse(deref(f.Before))
	after, _ := config.Parse(deref(f.After))
	before.Profiles = after.Profiles
	return before.String() == after.String()
}

// relist gives the text of the settings with another list of profiles. ok is false when it does not have the first one.
func relist(path, text string, from, to []string) (result *string, ok bool, err error) {
	var now struct{ Profiles config.Names }
	if err := toml.Unmarshal([]byte(text), &now); err != nil {
		return nil, false, fmt.Errorf("%s: %w. Fix it and try again", path, err)
	}
	if !slices.Equal(now.Profiles, from) || slices.Equal(from, to) {
		return nil, false, nil
	}
	text, err = config.Set(text, "profiles", strings.Join(to, ","))
	return &text, err == nil, err
}

type partChange struct {
	Name   string `json:"name"`
	Before *Hook  `json:"before"`
	After  *Hook  `json:"after"`
}

// turned is the change that undoes c.
func (c change) turned() change {
	c.Before, c.After = c.After, c.Before
	c.NoteBefore, c.NoteAfter = c.NoteAfter, c.NoteBefore
	c.Parts = slices.Clone(c.Parts)
	for i, p := range c.Parts {
		c.Parts[i] = partChange{p.Name, p.After, p.Before}
	}
	return c
}

// on works out what c does to a file that now has this text: the parts, and the text it
// leaves. A part that is neither as it was nor as it will be is the user's by now.
func (c change) on(text *string) (parts []Part, result *string, err error) {
	now, goal := deref(text), deref(c.After)
	if err := valid(now, c.Harness, c.Block, c.Apart); err != nil {
		return nil, nil, err
	}
	for _, p := range c.Parts {
		spots := find(now, p.Name)
		var at *Hook
		if len(spots) > 0 {
			at = spots[0].hook
		}
		state := Changed
		switch {
		case len(spots) > 1:
			state = Multiple
		case at.same(p.After):
			state = Present
			if p.After == nil {
				state = Out
			}
		case !at.same(p.Before):
			if at == nil {
				state = Gone
			}
		default:
			switch {
			case p.Before == nil:
				state = Add
			case p.After == nil:
				state = TakeOut
			case c.NoteAfter == nil: // the part is no longer pf's
				state = PutBack
			default:
				state = Update
			}
			if now, err = put(now, p.Name, p.After, goal); err != nil {
				return nil, nil, err
			}
		}
		parts = append(parts, Part{p.Name, state})
	}
	switch {
	case equal(text, c.Before): // nobody else changed the file, so it ends up exact
		return parts, c.After, nil
	case text == nil && now == "",
		c.After == nil && now != deref(text) && blank(now, c.Block): // only our parts were in it
		return parts, nil, nil
	}
	return parts, &now, nil
}

// valid reports a file that pf cannot read. An empty one is fine.
func valid(text, harness string, block, apart bool) error {
	if !utf8.ValidString(text) { // pf's records cannot hold it
		return errors.New("it is not UTF-8 text")
	}
	if block {
		_, _, err := span(text)
		return err
	}
	if apart {
		_, err := parseTOML(text)
		return err
	}
	if harness == "hermes" {
		_, err := parseYAML(text)
		return err
	}
	if strings.TrimSpace(text) != "" && !json.Valid([]byte(text)) {
		return errors.New("it is not valid JSON")
	}
	return nil
}

func deref(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func equal(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

// Job is a run that is worked out and not started.
type Job struct {
	Text      string // for a person: what it does
	Unchanged string // for a person: the files that stay as they are
	Changes   int    // the parts it changes
	Skipped   bool   // it leaves out a file that it should change
	Calls     bool   // it makes a harness call pf, or leaves one that does
	Clears    bool   // it removes the records, with their copies of the user's files
	More      bool   // after an uninstall: a file that it skipped still has our hooks
	Forget    bool   // set it to give up on the files that a rollback cannot change
	GaveUp    error  // why it gave up on files that the plan did not skip
	Profiles  bool   // a way back from a run that added or removed a profile

	Settings []SettingsFile // set it to the settings files that an apply saves
	Waiting  []Folder       // the plan leaves these out until the user says yes to them

	home    string
	files   []File
	record  record
	only    bool // it changes one part
	saved   bool // run.json holds the record already
	undo    bool // it takes back a run that was cut off
	noted   bool // the notes changed, even if no file does
	shown   map[string][]Part
	entries map[string]string // the settings files of T3 Code that the plan showed, and where each one leads
	skip    map[string]bool   // files that the plan said it cannot change
	remove  map[string]bool   // files that the plan said it deletes
	skills  map[string]State  // what the plan said about each skill

	from     string // for a new upgrade: where the new program is
	replaces bool   // the plan said that it replaces the program
	cleaned  bool   // an uninstall removed the lock too, so all that is there now is of another run
}

// newJob makes the job for a record from what its files look like now.
func newJob(home string, r record, files []File) *Job {
	j := &Job{home: home, files: files, record: r, shown: map[string][]Part{}, skip: map[string]bool{}, remove: map[string]bool{}, skills: map[string]State{}}
	for _, f := range files {
		j.skip[f.Path] = f.Err != nil
		j.remove[f.Path] = f.Remove
		j.Skipped = j.Skipped || f.Err != nil
		for _, p := range f.Parts {
			if slices.Contains([]State{Add, Update, TakeOut, PutBack}, p.State) {
				j.Changes++
			}
		}
	}
	return j
}

// Same reports whether two plans are for the same work: an earlier run can be another one by now. The texts do not
// tell. A user's file can have other changes in it, since a run keeps those.
func (j *Job) Same(other *Job) bool {
	type work struct {
		Text, Unchanged string
		Files           []File
		Parts           [][]partChange
		Skills          []skillChange
		Program         *programChange
	}
	of := func(j *Job) (w work) {
		w = work{j.Text, j.Unchanged, slices.Clone(j.files), nil, slices.Clone(j.record.Skills), j.record.Program}
		for i := range w.Files {
			w.Files[i].Err = nil // it is in the text, and JSON cannot hold it
		}
		for i, c := range w.Skills { // Codex makes its folder for skills when pf asks it something for the plan
			c.Folders = nil
			if c.NoteAfter != nil {
				note := *c.NoteAfter
				note.Folders, c.NoteAfter = nil, &note
			}
			w.Skills[i] = c
		}
		for _, c := range j.record.Files {
			w.Parts = append(w.Parts, c.Parts)
		}
		return w
	}
	return sameJSON(of(j), of(other))
}

func state(home, name string) string { return filepath.Join(home, ".local/state/pathfinder", name) }

// load reads one of pf's own files. ok is false when there is none.
func load(path string, into any) (ok bool, err error) {
	text, _, exists, err := edit.Read(path)
	if err != nil || !exists {
		return false, err
	}
	if err := json.Unmarshal([]byte(text), into); err != nil {
		return false, fmt.Errorf("%s is damaged: %w", path, err)
	}
	return true, nil
}

func save(path string, value any) error {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	if err := e.Encode(value); err != nil {
		return err
	}
	return edit.Write(path, b.String())
}

// Cut gives the kind of the run that is not finished, or "".
func Cut(home string) (kind string, err error) {
	var r record
	_, err = r.load(home, runFile)
	return r.Kind, err
}

// Ways tells how to go on after a run of this kind that is not finished.
func Ways(kind string) string {
	if kind == Rollback {
		return "the last rollback is not finished. `pf rollback` finishes it, and `pf rollback --forget` " +
			"also gives up on a file that it cannot change"
	}
	return fmt.Sprintf("the last %s is not finished. `pf %s` finishes it, and `pf rollback` undoes it", kind, kind)
}

func (r *record) load(home, name string) (ok bool, err error) {
	ok, err = load(state(home, name), r)
	if ok && err == nil && r.Version != fileVersion {
		err = fmt.Errorf("%s is from another version of pf. Use that one", state(home, name))
	}
	return ok, err
}

// Parts are the names that Plan's only can have for these profiles, such as claude/stop and claude-work/stop.
func Parts(home string, all ...config.Config) (names []string) {
	if len(all) == 0 {
		all = []config.Config{{}}
	}
	for _, cfg := range all {
		for _, d := range docs(in(cfg)) {
			for _, want := range d.wants("") {
				names = append(names, d.id()+"/"+want.name)
			}
		}
		for _, h := range in(cfg) {
			for _, shelf := range h.shelves(home, skillNames(home), nil) {
				for _, name := range shelf.names {
					if part := h.id() + "/" + name; !slices.Contains(names, part) { // the user's own can have the name of a hook
						names = append(names, part)
					}
				}
			}
		}
	}
	return names
}

// Plan works out a run that gives each harness in the settings our parts, and takes them out
// of a harness that the settings no longer name. only names one part to put back over the
// user's change; the run then does nothing else. cfg has the settings of the default profile, and added those of the others.
func Plan(home string, cfg config.Config, only string, added ...config.Config) (*Job, error) {
	old, oldSkills, err := loadNotes(home)
	if err != nil {
		return nil, err
	}
	notes, skills := maps.Clone(old), maps.Clone(oldSkills)
	skills.settle()
	p := newPlanner(home, only, append([]config.Config{cfg}, added...), notes, skills)
	p.old, p.record = old, record{Version: fileVersion, Kind: Apply}
	groks := map[string]grok{}
	for _, cfg := range p.all {
		groks[cfg.Profile] = p.give(cfg)
	}
	if only == "" { // a file can be another profile's too, through a link, so this comes after all that a run gives
		for _, cfg := range p.all {
			p.takeBack(cfg, groks[cfg.Profile])
		}
	}
	for _, last := range []bool{false, true} { // Grok goes last, since what it needs depends on the others, of each profile
		for _, cfg := range p.all {
			p.giveSkills(cfg, groks[cfg.Profile], last)
		}
	}
	if only == "" {
		p.dropSkills()
		if f := groks[""].file(home, p.all[0]); f != nil {
			p.files = append(p.files, *f)
		}
	}
	p.record.Notes, p.record.SkillNotes = notes, skills
	if now, err := config.Load(home); err == nil && only == "" && !slices.Equal(now.Profiles, cfg.Profiles) {
		p.record.Profiles = &profilesChange{now.Profiles, cfg.Profiles}
	}
	j := newJob(home, p.record, p.files)
	j.Calls, j.only, j.Waiting = p.calls, only != "", p.waiting
	if only == "" {
		j.t3(accounts(home, p.all, p.record.after(false)))
	}
	j.Text, j.Unchanged = show(home, j.files, true)
	j.noted = !sameJSON(notes, old) || !sameJSON(skills, oldSkills)
	j.show(p.files)
	return j, nil
}

// leaves reports whether the settings no longer name the file. That auto does not find a harness is no choice of the user.
func (p *planner) leaves(d doc) bool {
	cfg := p.settings(d.profile)
	auto := slices.Contains(cfg.Harnesses, config.Auto)
	return !d.chosen(p.home, cfg) && (!auto || d.block && !cfg.Instructions.Enabled)
}

// onlySkill reports whether the one part to put back is a skill or an extension.
func (p *planner) onlySkill() bool {
	return p.skill() && !slices.ContainsFunc(p.all, func(cfg config.Config) bool {
		return slices.ContainsFunc(docs(in(cfg)), func(d doc) bool {
			return slices.ContainsFunc(d.wants(""), func(w want) bool { return d.id()+"/"+w.name == p.only })
		})
	})
}

// skill reports whether the one part to put back has the name of a skill or an extension.
func (p *planner) skill() bool {
	_, part, _ := strings.Cut(p.only, "/")
	return slices.Contains(skillNames(p.home), part) || part == extension
}

// give adds the hooks and the instructions to each harness that a profile has. It tells what Grok gets of Claude Code's.
func (p *planner) give(cfg config.Config) grok {
	home, only, notes := p.home, p.only, p.notes
	_, part, _ := strings.Cut(only, "/")
	text, textErr := Instructions(home, cfg)
	grok := grokNow(home, cfg)
	var own []string
	for _, path := range ownRules(home, cfg) {
		_, real, _, _ := edit.Read(path)
		own = append(own, real)
	}
	// stays reports whether a file of Claude Code's has a part of ours after the run, or would if the user had not taken it
	// out. The plan for it comes before Grok's.
	stays := func(path string, h doc, part string) bool {
		if p.leaves(h) {
			notes.settle(home, h)
		}
		text, target, _, _ := edit.Read(path)
		if slices.ContainsFunc(p.files, func(f File) bool { return f.Target == target && f.Err == nil }) {
			return true
		}
		for _, note := range notes {
			if note.Target == target && p.leaves(h) && only == "" {
				if f, c := h.takeOut(path, h.wants(text), note); f.Err == nil {
					text = deref(c.After)
				}
			}
		}
		return len(find(text, part)) > 0
	}
	for _, h := range docs(p.harnesses(cfg)) {
		if only != "" && (!strings.HasPrefix(only, h.id()+"/") || h.block != (part == block) || h.apart != (part == apart) || p.onlySkill()) {
			continue
		}
		if !h.chosen(home, cfg) {
			continue
		}
		if grok.has(home, h, stays) {
			continue
		}
		if h.othersPlugin(home, p.skills) { // the plan says so for the folder
			continue
		}
		if h.apart {
			if f, skip := p.sharesSettings(h); skip {
				if f.Hint != "" {
					p.files = append(p.files, f)
				}
				continue
			}
		}
		f, c := h.plan(home, only, h.wants(text), notes)
		if !h.block && f.Target != "" {
			if p.hooked[f.Target] {
				f.New, f.Parts, f.Hint, f.Err, c = false, nil, "", errOtherProfile, change{}
			}
			p.hooked[f.Target] = true
		}
		if h.block && f.Target != "" {
			err := textErr
			if slices.Contains(own, f.Target) {
				err = fmt.Errorf("pf copies this file into its text for every harness, so it cannot hold that text too. "+
					"Use another file than %s here", OwnRules)
			}
			if err != nil {
				f.New, f.Parts, f.Err, c = false, nil, err, change{}
			}
			if first, shared := p.done[f.Target]; shared {
				f.New, f.Parts, f.Err, c = false, slices.Clone(first.Parts), first.Err, change{}
				if first.Profile != f.Profile {
					f.Hint = "through a link, this is the same file as that of " + first.Title + ". So this profile gets the rules and the models of that one"
				}
				for i, part := range f.Parts {
					if part.State != Changed && part.State != Gone {
						f.Parts[i].State = Shared
					}
				}
			} else {
				p.done[f.Target] = f
			}
		}
		p.files = append(p.files, f)
		p.calls = p.calls || !h.block && !h.apart
		if len(c.Parts) > 0 {
			p.record.Files = append(p.record.Files, c)
		} else if f.Err == nil && c.NoteAfter != nil { // the parts can be there without a note, as from another machine
			notes[f.Path] = c.NoteAfter
		}
	}
	return grok
}

// takeBack takes our parts out of the files that a profile does not need any more.
func (p *planner) takeBack(cfg config.Config, grok grok) {
	home, notes := p.home, p.notes
	text, _ := Instructions(home, cfg)
	for _, h := range docs(p.harnesses(cfg)) {
		twice := h.chosen(home, cfg)
		if twice && !(h.name == "grok" && grok.gets[h.cell()]) || !twice && !p.leaves(h) {
			continue
		}
		notes.settle(home, h)
		_, reads, _, _ := edit.Read(h.path(home))
		if _, handled := p.done[reads]; twice && !handled && !slices.ContainsFunc(notes.of(h), func(path string) bool { return notes[path].Target == reads }) {
			// The file can have our parts without a note, as from another machine.
			if f, c := h.takeOut(h.path(home), h.wants(text), nil); len(c.Parts) > 0 {
				f.Twice = true
				p.files, p.record.Files = append(p.files, f), append(p.record.Files, c)
			}
		}
		for _, path := range notes.of(h) {
			note := notes[path]
			if twice && note.Target != reads { // that of another folder, which can have other switches
				continue
			}
			if _, handled := p.done[note.Target]; handled || !note.is(h.harness) && note.Target != reads {
				continue
			}
			f, c := h.takeOut(path, h.wants(text), note)
			f.Out, f.Twice = !twice, twice
			if h.block && f.Target != "" {
				p.done[f.Target] = f
			}
			switch {
			case f.Err != nil:
				p.files = append(p.files, f)
			case len(c.Parts) > 0:
				p.files = append(p.files, f)
				p.record.Files = append(p.record.Files, c)
			case twice: // the note keeps what the user took out, for when Grok needs its own again
			default:
				delete(notes, path)
				if slices.ContainsFunc(f.Parts, func(p Part) bool { return p.State != Out }) {
					p.files = append(p.files, f)
				}
			}
		}
	}
}

// giveSkills adds the skills and the extension to each harness that a profile has: only to Grok, or to all others.
func (p *planner) giveSkills(cfg config.Config, grok grok, last bool) {
	for _, h := range p.harnesses(cfg) {
		if last != (h.name == "grok") || !h.chosen(p.home, cfg) || p.only != "" && !(p.skill() && strings.HasPrefix(p.only, h.id()+"/")) {
			continue
		}
		shelves := h.shelves(p.home, skillsOn(p.home, cfg), p.common)
		if cfg.T3 {
			shelves = append(shelves, h.t3Shelves(p.home, p.t3Skills(h, cfg))...)
		}
		for _, shelf := range shelves {
			f, changes := p.planSkills(h, shelf, cfg, grok)
			p.record.Skills = append(p.record.Skills, changes...)
			if len(f.Parts) > 0 || f.Hint != "" || f.Err != nil && len(shelf.names) > 0 {
				p.files = append(p.files, f)
			}
			p.calls = p.calls || slices.Contains(shelf.names, extension)
		}
	}
}

// Remove works out a run that takes out all that pf added.
func Remove(home string) (*Job, error) {
	notes, skills, err := loadNotes(home)
	if err != nil {
		return nil, err
	}
	skills.settle()
	r := record{Version: fileVersion, Kind: Uninstall, Notes: notes, SkillNotes: skills}
	profiles, _ := config.All(home, nil) // the defaults if it is broken
	profiles = withGone(profiles, notes, skills)
	var files []File
	seen := map[string]bool{} // by path, and by real file
	for _, cfg := range profiles {
		text, _ := Instructions(home, cfg)
		for _, h := range docs(in(cfg)) {
			notes.settle(home, h)
			for _, path := range notes.of(h) {
				if seen[path] || notes[path].Profile != h.profile {
					continue
				}
				f, c := h.of(notes[path]).takeOut(path, h.wants(text), notes[path])
				files = append(files, f)
				seen[path], seen[f.Target] = true, true
				if f.Err == nil {
					r.Files = append(r.Files, c)
				}
			}
			// The file can have our hooks without a note, as from another machine.
			if f, c := h.takeOut(h.path(home), h.wants(text), nil); len(c.Parts) > 0 && !seen[f.Target] && !h.othersPlugin(home, skills) {
				files = append(files, f)
				seen[f.Target] = true
				r.Files = append(r.Files, c)
			}
		}
	}
	all := maps.Clone(skills)
	for _, cfg := range profiles { // a skill can be there without a note too
		if cfg.Profile != "" { // but in the folder of an added one, that is the user's
			continue
		}
		for _, h := range in(cfg) {
			for _, shelf := range append(h.shelves(home, skillNames(home), nil), h.t3Shelves(home, skillsOn(home, cfg))...) {
				for _, name := range shelf.names {
					at, err := edit.Real(filepath.Join(shelf.dirs[0], name))
					if now, _ := look(at); err == nil && all[at] == nil && now != nil && now[linked] == "" && now.same(h.shipped(home, name, shelf.with...)) {
						all[at] = &skillNote{Harness: h.name, Profile: h.profile, Name: name, Files: now}
					}
				}
			}
		}
	}
	var folders []File
	for _, at := range slices.Sorted(maps.Keys(all)) {
		c, state := takeOutSkill(home, at, all[at])
		c.NoteBefore = skills[at]
		folders = group(folders, c, state)
		r.Skills = append(r.Skills, c)
	}
	files = append(files, folders...)
	j := newJob(home, r, files)
	j.t3(nil)
	j.Text, j.Unchanged = show(home, j.files, false)
	j.show(files)
	for _, name := range []string{notesFile, lastFile, "models.json", "models.md", modelsFolder} { // a skipped file keeps the notes, but not the last run
		_, err := os.Lstat(state(home, name))
		j.Clears = j.Clears || err == nil && (!j.Skipped || name == lastFile && j.Changes > 0)
	}
	return j, nil
}

// show keeps the parts of a new run that it changes, to compare them again before each write.
func (j *Job) show(files []File) {
	for _, c := range j.record.Skills {
		_, j.skills[c.Target] = c.on(j.home)
	}
	for _, f := range files {
		j.shown[f.Path] = slices.DeleteFunc(slices.Clone(f.Parts), func(p Part) bool {
			return p.State != Add && p.State != Update && p.State != TakeOut && p.State != PutBack
		})
	}
}

// Resume works out the rest of a run that is not finished.
func Resume(home string) (*Job, error) {
	var r record
	if ok, err := r.load(home, runFile); err != nil || !ok {
		return nil, err
	}
	return r.job(home, true, false)
}

// Undo works out how to take back the run that is not finished, or else the last one. It
// gives nil when there is none.
func Undo(home string) (*Job, error) {
	var r record
	if ok, err := r.load(home, runFile); err != nil || ok {
		if err == nil && r.Kind == Rollback {
			return Resume(home)
		}
		if err != nil {
			return nil, err
		}
		return r.job(home, true, true)
	}
	if ok, err := r.load(home, lastFile); err != nil || !ok {
		return nil, err
	}
	r.Kind = Rollback
	if notes, skills, err := loadNotes(home); err == nil { // a rollback also works without them
		r.Notes, r.SkillNotes = notes, skills
	}
	for i, c := range r.Files {
		r.Files[i] = c.turned()
	}
	for i, c := range r.Skills {
		r.Skills[i] = c.turned()
	}
	return r.job(home, false, false)
}

// job looks at the files of a record that pf has saved.
func (r record) job(home string, saved, undo bool) (*Job, error) {
	var files []File
	calls := false
	for _, c := range r.Files {
		if !slices.ContainsFunc(tools, func(t tool) bool { return t.name == c.Harness }) {
			return nil, fmt.Errorf("a run of pf names the harness %q, which this pf does not know", c.Harness)
		}
		h := called(c.Harness, c.Profile)
		if undo {
			c = c.turned()
		}
		f := File{Harness: h.name, Title: h.title, Profile: h.profile, Path: c.Path}
		var text *string
		text, f.Target, f.Err = read(c)
		if f.Err == nil {
			var result *string
			f.Parts, result, f.Err = c.on(text)
			f.Remove = f.Err == nil && text != nil && result == nil
			f.New = f.Err == nil && text == nil && result != nil
		}
		for i, p := range f.Parts {
			wants := c.Parts[i].After != nil
			calls = calls || !c.Block && !c.Apart && (p.State == Add || wants && r.Kind == Apply && !undo)
			f.Parts[i].State = r.label(p.State, undo)
		}
		files = append(files, f)
	}
	var folders []File
	skills := map[string]State{}
	for _, c := range r.Skills {
		if undo {
			c = c.turned()
		}
		_, state := c.on(home)
		calls = calls || c.Name == extension && c.After != nil && (state == Add || r.Kind == Apply && !undo)
		state = r.label(state, undo)
		skills[c.Target] = state
		if err := c.keeps(state); err != nil && (undo || r.Kind == Rollback) {
			files = append(files, File{Harness: c.Harness, Title: called(c.Harness, c.Profile).title, Profile: c.Profile, Path: c.Target, Target: c.Target, Err: err})
			continue
		}
		folders = group(folders, c, state)
	}
	files = append(files, folders...)
	j := newJob(home, r, files)
	j.Calls, j.saved, j.undo, j.skills = calls, saved, undo, skills
	unsaved := map[string]string{}
	for _, f := range r.Settings {
		if !undo && r.Kind == Apply {
			unsaved[f.Path] = deref(f.After)
		}
	}
	if text, _, ok, err := r.back(home); (undo || r.Kind == Rollback) && ok && err == nil {
		unsaved[config.Path(home)] = deref(text)
	}
	if all, err := config.All(home, unsaved); r.Kind == Uninstall && !undo {
		j.t3(nil)
	} else if err == nil {
		j.t3(accounts(home, all, r.after(undo)))
	}
	j.Text, j.Unchanged = show(home, j.files, false)
	if undo || r.Kind == Rollback {
		_, _, ok, err := r.back(home)
		if err != nil {
			return nil, err
		}
		if ok {
			j.Text += "Settings: ~/.config/pathfinder/config.toml\n  profiles = " + cmp.Or(strings.Join(r.Profiles.Before, ","), "(empty)") + "\n\n"
		}
		j.Profiles = r.Profiles != nil
	}
	for _, f := range files {
		j.shown[f.Path] = f.Parts
	}
	return j, j.planProgram()
}

// label names what a way back does to a part.
func (r record) label(s State, undo bool) State {
	if (undo || r.Kind == Rollback) && (s == Add || s == Update) {
		return PutBack
	}
	return s
}

// read gives the text of c's file, or an error when a link leads somewhere else by now.
func read(c change) (text *string, target string, err error) {
	now, target, exists, err := edit.Read(c.Path)
	if err != nil {
		return nil, target, err
	}
	if target != c.Target {
		return nil, target, fmt.Errorf("%s now leads to %s, not to %s", c.Path, target, c.Target)
	}
	if !exists {
		return nil, target, nil
	}
	return &now, target, nil
}

// step runs after each change on the disk. A test uses it to stop a run there.
var step = func() {}

// Do carries out the job. The caller holds the lock.
func (j *Job) Do() error {
	out := j.record.Kind == Uninstall && !j.undo
	if out { // while the links are still there, which go with all that is pf's
		if err := j.doEntries(nil); err != nil {
			return err
		}
	}
	err := j.do()
	if all, broken := config.All(j.home, nil); err == nil && !out && !j.only && broken == nil {
		notes, _, _ := loadNotes(j.home)
		err = j.doEntries(accounts(j.home, all, notes))
	}
	if err == nil && !j.cleaned {
		dropPrograms(j.home)
	}
	return err
}

func (j *Job) do() error {
	path := func(name string) string { return state(j.home, name) }
	do := func(err error) error {
		if err == nil {
			step()
		}
		return err
	}
	r := &j.record
	if !j.saved {
		if r.Kind == Apply { // a rollback has those of the run that it undoes
			r.Settings = j.Settings
		}
		if len(r.Files)+len(r.Skills) == 0 && r.Program == nil && r.Kind == Apply && (r.Profiles == nil || len(r.Settings) == 0) { // keep the last run for a rollback
			if err := r.save(j.home, do); err != nil {
				return err
			}
			if !j.noted {
				return nil
			}
			return do(saveNotes(j.home, r.Notes, r.SkillNotes))
		}
		if r.Kind == Uninstall && j.Skipped && j.Changes == 0 { // the last run can hold a hook that is nowhere else
			return nil
		}
		if err := j.keepPrograms(do); err != nil {
			return err
		}
		if err := do(save(path(runFile), r)); err != nil {
			return err
		}
	}
	edit.Sweep(path(runFile))
	if j.undo || r.Kind == Rollback {
		if j.undo && r.Saved && r.Profiles != nil { // before the change, since the user can still finish the run, and that has to save the list again
			r.Saved = false
			r.Settings = slices.DeleteFunc(r.Settings, func(f SettingsFile) bool { return f.Path != config.Path(j.home) })
			if err := do(save(path(runFile), r)); err != nil {
				return err
			}
		}
		text, target, ok, err := r.back(j.home)
		if ok && text == nil {
			err = do(edit.Remove(target))
		} else if ok {
			err = do(edit.Write(target, *text))
		}
		if r.Profiles != nil && !r.Back && err == nil {
			r.Back = true
			err = do(save(path(runFile), r))
		}
		if err != nil {
			return fmt.Errorf("%w. So %s", err, Ways(r.Kind))
		}
	} else if len(r.Settings) > 0 && !r.Saved {
		if r.Back { // before the change, as above
			r.Back = false
			if err := do(save(path(runFile), r)); err != nil {
				return err
			}
		}
		if err := r.save(j.home, do); err != nil {
			return err
		}
		r.Saved = true
		if err := do(save(path(runFile), r)); err != nil {
			return fmt.Errorf("%w. So %s", err, Ways(r.Kind))
		}
	}
	for i, c := range r.Files {
		edit.Sweep(c.Target)
		if j.skip[c.Path] {
			continue
		}
		if err := j.file(&r.Files[i], do); err != nil && j.Forget {
			j.skip[c.Path] = true
			j.GaveUp = errors.Join(j.GaveUp, err)
		} else if err != nil {
			return fmt.Errorf("%w. So %s", err, Ways(r.Kind))
		}
	}

	for _, c := range r.Files { // a folder can have waited for another file, as ~/.grok does for the one in ~/.grok/hooks
		if j.undo {
			c = c.turned()
		}
		if c.NewFolder && c.After == nil && !j.skip[c.Path] {
			removeEmpty(filepath.Dir(c.Target))
		}
	}

	notes, skills := maps.Clone(r.Notes), maps.Clone(r.SkillNotes)
	if notes == nil {
		notes = Notes{}
	}
	if skills == nil {
		skills = skillNotes{}
	}
	var leftSkills []skillChange
	for _, c := range r.Skills {
		if j.skip[c.Target] {
			leftSkills = append(leftSkills, c)
			continue
		}
		note := c.NoteAfter
		if j.undo {
			note = c.NoteBefore
		}
		if err := j.skill(c, do); err != nil && j.Forget {
			j.GaveUp = errors.Join(j.GaveUp, err)
			note = c.NoteBefore
		} else if err != nil {
			return fmt.Errorf("%w. So %s", err, Ways(r.Kind))
		}
		if skills[c.Target] = note; note == nil {
			delete(skills, c.Target)
		}
	}
	var left []change
	for _, c := range r.Files {
		note := c.NoteAfter
		if j.undo {
			note = c.NoteBefore
		}
		if j.skip[c.Path] {
			left = append(left, c)
			if note = c.NoteAfter; note == nil || r.Kind == Rollback {
				note = c.NoteBefore
			}
			if !j.saved || note == nil {
				continue
			}
			unsure := *note // the run was cut off, before or after it wrote this file
			unsure.Unsure = true
			note = &unsure
		}
		if notes[c.Path] = note; note == nil {
			delete(notes, c.Path)
		}
	}
	open := len(left)+len(leftSkills) > 0 && !j.Forget
	if j.undo && open {
		return nil
	}
	if r.Kind == Uninstall && !j.undo && len(notes)+len(skills) == 0 {
		return j.clean(do)
	}
	j.More = r.Kind == Uninstall && !j.undo
	if err := do(saveNotes(j.home, notes, skills)); err != nil {
		return err
	}
	if r.Kind != Rollback || !open { // the new pf finishes a rollback that waits for a file
		if err := j.replace(do); err != nil {
			return fmt.Errorf("%w. So %s", err, Ways(r.Kind))
		}
	}
	switch {
	case j.undo: // last.json is that of an older run
	case r.Kind == Apply:
		return do(edit.Move(path(runFile), path(lastFile)))
	default:
		if r.Kind == Rollback && open {
			r.Files, r.Notes, r.Skills, r.SkillNotes = left, notes, leftSkills, skills
			return do(save(path(runFile), r))
		}
		if r.Kind == Uninstall { // last.json goes last: until then, an undo keeps it
			if err := do(edit.Remove(path(runFile))); err != nil {
				return err
			}
			return do(edit.Remove(path(lastFile)))
		}
		if err := do(edit.Remove(path(lastFile))); err != nil {
			return err
		}
	}
	return do(edit.Remove(path(runFile)))
}

// Recorded reports whether a rollback undoes this run. For one that only changes entries in T3 Code, it does not.
func (j *Job) Recorded() bool { return len(j.record.Files)+len(j.record.Skills) > 0 }

// Left gives the files that still call pf after an uninstall, such as with a hook that the
// user changed.
func (j *Job) Left() (paths []string) {
	for _, c := range j.record.Files {
		paths = append(paths, c.Path)
	}
	for _, c := range j.record.Skills {
		if c.Name == extension {
			paths = append(paths, c.Target)
		}
	}
	all, _ := config.All(j.home, nil)
	var harnesses []harness
	for _, cfg := range all {
		harnesses = append(harnesses, in(cfg)...)
	}
	for _, h := range harnesses {
		if h.hooks != "" {
			paths = append(paths, doc{harness: h}.path(j.home))
		}
		var plugins []string
		if path := h.extensionDir(j.home); path != "" {
			plugins = append(plugins, path)
		}
		for _, shelf := range h.t3Shelves(j.home, nil) {
			plugins = append(plugins, filepath.Join(shelf.dirs[0], extension))
		}
		for _, path := range plugins {
			if real, err := edit.Real(path); err == nil { // as in the records
				path = real
			}
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return slices.DeleteFunc(slices.Compact(paths), func(path string) bool {
		if filepath.Base(path) == extension {
			return !callsPf(path)
		}
		text, _, _, err := edit.Read(path)
		return err != nil || len(find(text, "")) == 0
	})
}

// clean removes what pf keeps for itself, after the last hook is out. The Python prototype of pf has
// files in the same folder, so the folder goes only when it is empty.
func (j *Job) clean(do func(error) error) error {
	if err := do(os.RemoveAll(state(j.home, "hooks"))); err != nil { // the hooks' own notes on open sessions
		return err
	}
	defer func() { j.cleaned = true }()
	for _, name := range []string{"models.md", "models.json", modelsFolder, notesFile, runFile, lastFile, programs, t3Folder, "lock"} {
		if name == t3Folder && t3Needs(j.home) { // the plan told why the entries stay, and the next uninstall finds them
			continue
		}
		if name == programs || name == modelsFolder || name == t3Folder {
			if err := do(os.RemoveAll(state(j.home, name))); err != nil {
				return err
			}
			continue
		}
		if err := do(edit.Remove(state(j.home, name))); err != nil {
			return err
		}
	}
	_ = edit.Remove(filepath.Dir(state(j.home, runFile)))
	return nil
}

// file carries out one change. An app can save the file at any time, so it reads the file
// again and works from what is there. It stops when that is not what the user saw.
func (j *Job) file(stored *change, do func(error) error) error {
	c := *stored
	if j.undo {
		c = c.turned()
	}
	saved, last := false, (*string)(nil) // whether the record is for the text in last by now
	for {
		text, _, err := read(c)
		if err != nil {
			return err
		}
		parts, result, err := c.on(text)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Path, err)
		}
		for i, p := range parts {
			p.State = j.record.label(p.State, j.undo)
			if p != j.shown[c.Path][i] {
				return fmt.Errorf("%s changed while pf ran, and %s is not what the plan showed", c.Path, p.Name)
			}
		}
		if text != nil && result == nil && !j.remove[c.Path] {
			return fmt.Errorf("%s changed while pf ran, and the plan did not show that pf deletes it", c.Path)
		}
		emptied := func() {
			dir := filepath.Dir(c.Target)
			if info, err := os.Lstat(dir); c.NewFolder && result == nil && err == nil && info.IsDir() {
				_ = edit.Remove(dir) // fails when something else is in it by now
			}
		}
		if equal(text, result) {
			emptied()
			return nil
		}
		if !equal(text, c.Before) && !(saved && equal(text, last)) {
			// Save the new texts first, so an undo keeps the app's change. The run can have been
			// here before, and what it did then is not a part of the text from before the run.
			// It writes a file in one go, so a hook that it still has to change tells that it was not.
			back := text
			if !slices.ContainsFunc(parts, func(p Part) bool { return p.State == TakeOut || p.State == Update || p.State == PutBack }) {
				if _, back, err = c.turned().on(text); err != nil { // as with "Stop": null, where pf cannot add a hook
					back = text
				}
			}
			saved, last, c.Before, c.After = true, text, back, result
			*stored = c
			if j.undo {
				*stored = c.turned()
			}
			if err := do(save(state(j.home, runFile), j.record)); err != nil {
				return err
			}
			continue
		}
		if result != nil {
			return do(edit.Write(c.Target, *result))
		}
		if err := do(edit.Remove(c.Target)); err != nil {
			return err
		}
		emptied()
		return nil
	}
}
