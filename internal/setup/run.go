package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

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

	Program *programChange `json:"program,omitempty"` // an upgrade. It goes last
}

// change is what a run does to one file. A nil text is a file that is not there.
type change struct {
	Harness    string       `json:"harness"`
	Block      bool         `json:"block,omitempty"` // the file has the instructions, not the hooks
	Path       string       `json:"path"`
	Target     string       `json:"target"`
	NewFolder  bool         `json:"newFolder,omitempty"` // pf made the file's folder
	Before     *string      `json:"before"`
	After      *string      `json:"after"`
	Parts      []partChange `json:"parts"`
	NoteBefore *Note        `json:"noteBefore"`
	NoteAfter  *Note        `json:"noteAfter"`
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
	if err := valid(now, c.Harness, c.Block); err != nil {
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
func valid(text, harness string, block bool) error {
	if !utf8.ValidString(text) { // pf's records cannot hold it
		return errors.New("it is not UTF-8 text")
	}
	if block {
		_, _, err := span(text)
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

	home   string
	files  []File
	record record
	only   bool // it changes one part
	saved  bool // run.json holds the record already
	undo   bool // it takes back a run that was cut off
	noted  bool // the notes changed, even if no file does
	shown  map[string][]Part
	skip   map[string]bool  // files that the plan said it cannot change
	remove map[string]bool  // files that the plan said it deletes
	skills map[string]State // what the plan said about each skill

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
		w = work{j.Text, j.Unchanged, slices.Clone(j.files), nil, j.record.Skills, j.record.Program}
		for i := range w.Files {
			w.Files[i].Err = nil // it is in the text, and JSON cannot hold it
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

// Parts are the names that Plan's only can have, such as claude/stop.
func Parts(home string) (names []string) {
	for _, d := range docs() {
		for _, want := range d.wants("") {
			names = append(names, d.name+"/"+want.name)
		}
	}
	for _, h := range harnesses {
		for _, shelf := range h.shelves(home, skillNames(home)) {
			for _, name := range shelf.names {
				if part := h.name + "/" + name; !slices.Contains(names, part) { // the user's own can have the name of a hook
					names = append(names, part)
				}
			}
		}
	}
	return names
}

// Plan works out a run that gives each harness in the settings our parts, and takes them out
// of a harness that the settings no longer name. only names one part to put back over the
// user's change; the run then does nothing else.
func Plan(home string, cfg config.Config, only string) (*Job, error) {
	old, oldSkills, err := loadNotes(home)
	if err != nil {
		return nil, err
	}
	notes, skills := maps.Clone(old), maps.Clone(oldSkills)
	skills.settle()
	_, part, _ := strings.Cut(only, "/")
	skill := slices.Contains(skillNames(home), part) || part == extension
	onlySkill := skill && !slices.ContainsFunc(docs(), func(d doc) bool {
		return slices.ContainsFunc(d.wants(""), func(w want) bool { return d.name+"/"+w.name == only })
	})
	r := record{Version: fileVersion, Kind: Apply}
	auto := slices.Contains(cfg.Harnesses, config.Auto)
	var files []File
	calls := false
	text, textErr := Instructions(home, cfg)
	grok := grokNow(home, cfg)
	done := map[string]File{} // what the run does with each real file that can have instructions
	_, own, _, _ := edit.Read(ownRules(home))
	leaves := func(h doc) bool { // auto that does not find a harness is no choice of the user
		return !h.chosen(home, cfg) && (!auto || h.block && !cfg.Instructions.Enabled)
	}
	// stays reports whether a file of Claude Code's has a part of ours after the run, or would if the user had not taken it
	// out. The plan for it comes before Grok's.
	stays := func(path string, h doc, part string) bool {
		if leaves(h) {
			notes.settle(h)
		}
		text, target, _, _ := edit.Read(path)
		if slices.ContainsFunc(files, func(f File) bool { return f.Target == target && f.Err == nil }) {
			return true
		}
		for _, note := range notes {
			if note.Target == target && leaves(h) && only == "" {
				if f, c := h.takeOut(path, h.wants(text), note); f.Err == nil {
					text = deref(c.After)
				}
			}
		}
		return len(find(text, part)) > 0
	}
	var out []doc
	for _, h := range docs() {
		if only != "" && (!strings.HasPrefix(only, h.name+"/") || h.block != (part == block) || onlySkill) {
			continue
		}
		if !h.chosen(home, cfg) || grok.has(home, h, stays) {
			out = append(out, h)
			continue
		}
		if h.othersPlugin(home, skills) { // the plan says so for the folder
			continue
		}
		f, c := h.plan(home, only, h.wants(text), notes)
		if h.block && f.Target != "" {
			err := textErr
			if f.Target == own {
				err = fmt.Errorf("pf copies this file into its text for every harness, so it cannot hold that text too. "+
					"Use another file than %s here", OwnRules)
			}
			if err != nil {
				f.New, f.Parts, f.Err, c = false, nil, err, change{}
			}
			if first, shared := done[f.Target]; shared {
				f.New, f.Parts, f.Err, c = false, slices.Clone(first.Parts), first.Err, change{}
				for i, p := range f.Parts {
					if p.State != Changed && p.State != Gone {
						f.Parts[i].State = Shared
					}
				}
			} else {
				done[f.Target] = f
			}
		}
		files = append(files, f)
		calls = calls || !h.block
		if len(c.Parts) > 0 {
			r.Files = append(r.Files, c)
		} else if f.Err == nil && c.NoteAfter != nil { // the parts can be there without a note, as from another machine
			notes[f.Path] = c.NoteAfter
		}
	}
	for _, h := range out {
		twice := h.chosen(home, cfg)
		if only != "" || !twice && !leaves(h) {
			continue
		}
		notes.settle(h)
		_, reads, _, _ := edit.Read(h.path(home))
		if _, handled := done[reads]; twice && !handled && !slices.ContainsFunc(notes.of(h), func(path string) bool { return notes[path].Target == reads }) {
			// The file can have our parts without a note, as from another machine.
			if f, c := h.takeOut(h.path(home), h.wants(text), nil); len(c.Parts) > 0 {
				f.Twice = true
				files, r.Files = append(files, f), append(r.Files, c)
			}
		}
		for _, path := range notes.of(h) {
			note := notes[path]
			if twice && note.Target != reads { // that of another profile, which can have other switches
				continue
			}
			if _, handled := done[note.Target]; handled || note.Harness != h.name && note.Target != reads {
				continue
			}
			f, c := h.takeOut(path, h.wants(text), note)
			f.Out, f.Twice = !twice, twice
			if h.block && f.Target != "" {
				done[f.Target] = f
			}
			switch {
			case f.Err != nil:
				files = append(files, f)
			case len(c.Parts) > 0:
				files = append(files, f)
				r.Files = append(r.Files, c)
			case twice: // the note keeps what the user took out, for when Grok needs its own again
			default:
				delete(notes, path)
				if slices.ContainsFunc(f.Parts, func(p Part) bool { return p.State != Out }) {
					files = append(files, f)
				}
			}
		}
	}
	states := map[string]State{}
	for _, h := range harnesses {
		if !h.chosen(home, cfg) || only != "" && !(skill && strings.HasPrefix(only, h.name+"/")) {
			continue
		}
		shelves := h.shelves(home, skillsOn(home, cfg))
		if cfg.T3 {
			shelves = append(shelves, h.t3Shelves(home, h.t3Skills(home, cfg, old, skills))...)
		}
		for _, shelf := range shelves {
			f, changes := h.planSkills(home, only, shelf, cfg, old, skills, states, grok)
			r.Skills = append(r.Skills, changes...)
			if len(f.Parts) > 0 || f.Err != nil && len(shelf.names) > 0 {
				files = append(files, f)
			}
			calls = calls || slices.Contains(shelf.names, extension)
		}
	}
	if only == "" {
		var changes []skillChange
		files, changes = skills.dropSkills(home, cfg, states, files)
		r.Skills = append(r.Skills, changes...)
		if f := grok.file(home); f != nil {
			files = append(files, *f)
		}
	}
	r.Notes, r.SkillNotes = notes, skills
	j := newJob(home, r, files)
	j.Calls, j.only = calls, only != ""
	j.Text, j.Unchanged = show(home, files, true)
	j.noted = !sameJSON(notes, old) || !sameJSON(skills, oldSkills)
	j.show(files)
	return j, nil
}

// Remove works out a run that takes out all that pf added.
func Remove(home string) (*Job, error) {
	notes, skills, err := loadNotes(home)
	if err != nil {
		return nil, err
	}
	skills.settle()
	r := record{Version: fileVersion, Kind: Uninstall, Notes: notes, SkillNotes: skills}
	cfg, _ := config.Load(home) // the defaults if it is broken
	text, _ := Instructions(home, cfg)
	var files []File
	seen := map[string]bool{} // by path, and by real file
	for _, h := range docs() {
		notes.settle(h)
		for _, path := range notes.of(h) {
			if seen[path] {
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
	all := maps.Clone(skills)
	for _, h := range harnesses { // a skill can be there without a note too
		for _, shelf := range append(h.shelves(home, skillNames(home)), h.t3Shelves(home, skillsOn(home, cfg))...) {
			for _, name := range shelf.names {
				at, err := edit.Real(filepath.Join(shelf.dirs[0], name))
				if now, _ := look(at); err == nil && all[at] == nil && now != nil && now[linked] == "" && now.same(h.shipped(home, name, shelf.with...)) {
					all[at] = &skillNote{Harness: h.name, Name: name, Files: now}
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
	j.Text, j.Unchanged = show(home, files, false)
	j.show(files)
	for _, name := range []string{notesFile, lastFile, "models.json", "models.md"} { // a skipped file keeps the notes, but not the last run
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
			return p.State != Add && p.State != Update && p.State != TakeOut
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
		at := slices.IndexFunc(harnesses, func(h harness) bool { return h.name == c.Harness })
		if at < 0 {
			return nil, fmt.Errorf("a run of pf names the harness %q, which this pf does not know", c.Harness)
		}
		h := harnesses[at]
		if undo {
			c = c.turned()
		}
		f := File{Harness: h.name, Title: h.title, Path: c.Path}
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
			calls = calls || !c.Block && (p.State == Add || wants && r.Kind == Apply && !undo)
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
			files = append(files, File{Harness: c.Harness, Title: called(c.Harness).title, Path: c.Target, Target: c.Target, Err: err})
			continue
		}
		folders = group(folders, c, state)
	}
	files = append(files, folders...)
	j := newJob(home, r, files)
	j.Calls, j.saved, j.undo, j.skills = calls, saved, undo, skills
	j.Text, j.Unchanged = show(home, files, false)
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
	err := j.do()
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
		if len(r.Files)+len(r.Skills) == 0 && r.Program == nil && r.Kind == Apply { // keep the last run for a rollback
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
	for _, h := range harnesses {
		if h.hooks != "" {
			paths = append(paths, doc{h, false}.path(j.home))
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
	for _, name := range []string{"models.md", "models.json", notesFile, runFile, lastFile, programs, "lock"} {
		if name == programs {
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
			if !slices.ContainsFunc(parts, func(p Part) bool { return p.State == TakeOut || p.State == Update }) {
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
