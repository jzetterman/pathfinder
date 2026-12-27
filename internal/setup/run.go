package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// A run changes the harnesses' files in steps, and any step can be the last one before the
// power goes. So pf first saves run.json, with all that it needs to finish the run or to
// undo it. Each step looks at the file first, so doing one twice is harmless. The last step
// of a finished run renames run.json to last.json, which `pf rollback` uses. A rollback that
// has to skip a file keeps last.json for it, since that can hold the only copy of a hook.
//
// Both hold the text of the user's files, which can have keys in it: only the user can read them.
const (
	runFile       = "run.json"
	lastFile      = "last.json"
	installedFile = "installed.json"
	recordVersion = 1
)

// record is one run.
type record struct {
	Version int       `json:"version"`
	Files   []change  `json:"files"`
	Before  Installed `json:"installedBefore"`
	After   Installed `json:"installedAfter"`
}

// change is what a run does to one file. A nil text is a file that is not there.
type change struct {
	Harness   string       `json:"harness"`
	Path      string       `json:"path"`
	Target    string       `json:"target"`
	NewFolder bool         `json:"newFolder,omitempty"` // the run makes the file's folder
	Before    *string      `json:"before"`
	After     *string      `json:"after"`
	Parts     []partChange `json:"parts"`
	Pending   bool         `json:"pending,omitempty"` // a rollback skipped the file, so it waits for the next one

	found map[string]*Hook // our hooks that are in place already
}

type partChange struct {
	Name   string `json:"name"`
	Before *Hook  `json:"before"`
	After  *Hook  `json:"after"`
}

// waits reports a change that an apply only keeps for a later rollback.
func (r record) waits(c change) bool {
	return c.Pending && slices.ContainsFunc(r.Files, func(c change) bool { return !c.Pending })
}

// turned is the change that undoes c.
func (c change) turned() change {
	c.Before, c.After = c.After, c.Before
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
	if err := valid(now); err != nil {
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
				state = "out already"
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
		c.After == nil && now != deref(text) && strings.Join(strings.Fields(now), "") == "{}": // only our hooks were in it
		return parts, nil, nil
	}
	return parts, &now, nil
}

// valid reports a file that pf cannot read. An empty one is fine.
func valid(text string) error {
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
	Text    string // for a person
	Changes int    // the parts it changes
	Skipped bool   // it leaves out a file that it should change

	home   string
	record record
	undo   bool
	saved  string // the file that holds the record already, or ""
	shown  map[string][]Part
	skip   map[string]bool // files that the plan said it cannot change
	remove map[string]bool // files that the plan said it deletes
}

func newJob(home string, files []File, hint bool) *Job {
	j := &Job{home: home, shown: map[string][]Part{}, skip: map[string]bool{}, remove: map[string]bool{}}
	for _, f := range files {
		j.skip[f.Path] = f.Err != nil
		j.remove[f.Path] = f.Remove
		j.Skipped = j.Skipped || f.Err != nil
		j.shown[f.Path] = f.Parts
		for _, p := range f.Parts {
			if slices.Contains([]State{Add, Update, TakeOut, PutBack}, p.State) {
				j.Changes++
			}
		}
	}
	j.Text = show(home, files, hint)
	return j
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

// CutOff tells what to do after a run that was cut off. It holds for an apply and a rollback.
const CutOff = "`pf apply` puts its changes in, and `pf rollback` takes them back."

// Unfinished reports whether a run was cut off.
func Unfinished(home string) bool {
	_, err := os.Lstat(state(home, runFile))
	return err == nil
}

// Parts are the names that Plan's only can have, such as claude/stop.
func Parts() (names []string) {
	for _, h := range harnesses {
		for _, hook := range hooks {
			names = append(names, h.name+"/"+hook.name)
		}
	}
	return names
}

// Plan works out a run that gives each harness in the settings our hooks. only names one
// part to put back over the user's change; the run then does nothing else.
func Plan(home string, cfg config.Config, only string) (*Job, error) {
	has := Installed{}
	if _, err := load(state(home, installedFile), &has); err != nil {
		return nil, err
	}
	r := record{Version: recordVersion, Before: has, After: Installed{}}
	for path, parts := range has {
		r.After[path] = map[string]*Hook{}
		for name, hook := range parts {
			r.After[path][name] = hook
		}
	}
	var files []File
	for _, h := range harnesses {
		if !slices.Contains(cfg.Harnesses, h.name) && !(slices.Contains(cfg.Harnesses, config.Auto) && h.found(home)) {
			continue
		}
		if only != "" && !strings.HasPrefix(only, h.name+"/") {
			continue
		}
		f, c := h.plan(home, only, has[filepath.Join(h.root(home), h.file)])
		files = append(files, f)
		if f.Err != nil {
			continue
		}
		if r.After[c.Path] == nil {
			r.After[c.Path] = map[string]*Hook{}
		}
		for name, hook := range c.found { // they can be there without a note, as from another machine
			r.After[c.Path][name] = hook
		}
		for _, p := range c.Parts {
			r.After[c.Path][p.Name] = p.After
		}
		if len(c.Parts) > 0 {
			r.Files = append(r.Files, c)
		}
	}
	var last record
	if _, err := load(state(home, lastFile), &last); err == nil && len(r.Files) > 0 { // this run replaces that record
		for _, c := range last.Files {
			if c.Pending && !slices.ContainsFunc(r.Files, func(now change) bool { return now.Path == c.Path }) {
				r.Files = append(r.Files, c)
				r.Before = maps.Clone(r.Before)
				r.Before[c.Path] = last.Before[c.Path]
			}
		}
	}
	j := newJob(home, files, true)
	j.record = r
	for path, parts := range j.shown { // a run compares only the parts that it changes
		j.shown[path] = slices.DeleteFunc(slices.Clone(parts), func(p Part) bool { return p.State != Add && p.State != Update })
	}
	return j, nil
}

// Resume works out the rest of a run that was cut off.
func Resume(home string) (*Job, error) { return again(home, runFile, false) }

// Undo works out how to take back the run that was cut off, or else the last one. It gives
// nil when there is none.
func Undo(home string) (*Job, error) {
	if Unfinished(home) {
		return again(home, runFile, true)
	}
	return again(home, lastFile, true)
}

func again(home, name string, undo bool) (*Job, error) {
	var r record
	ok, err := load(state(home, name), &r)
	if err != nil || !ok {
		return nil, err
	}
	if r.Version != recordVersion {
		return nil, fmt.Errorf("%s is from another version of pf. Use that one", state(home, name))
	}
	var files []File
	for _, c := range r.Files {
		if !undo && r.waits(c) {
			continue
		}
		at := slices.IndexFunc(harnesses, func(h harness) bool { return h.name == c.Harness })
		if at < 0 {
			return nil, fmt.Errorf("%s names the harness %q, which this pf does not know", state(home, name), c.Harness)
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
		}
		if undo {
			for i, p := range f.Parts {
				if p.State == Update {
					f.Parts[i].State = PutBack
				}
			}
		} else {
			f.New, f.Next = text == nil && f.Err == nil, h.after
		}
		files = append(files, f)
	}
	j := newJob(home, files, false)
	j.record, j.undo, j.saved = r, undo, name
	return j, nil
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
	path := func(name string) string { return state(j.home, name) }
	do := func(err error) error {
		if err == nil {
			step()
		}
		return err
	}
	if j.saved == "" && len(j.record.Files) == 0 { // nothing to change, so keep the last run for a rollback
		if reflect.DeepEqual(j.record.Before, j.record.After) {
			return nil
		}
		return do(save(path(installedFile), j.record.After))
	}
	if j.saved == lastFile {
		if err := do(edit.Move(path(lastFile), path(runFile))); err != nil {
			return err
		}
	} else if j.saved == "" {
		if err := do(save(path(runFile), j.record)); err != nil {
			return err
		}
	}
	edit.Sweep(path(runFile))
	for i, c := range j.record.Files {
		edit.Sweep(c.Target)
		if j.skip[c.Path] || !j.undo && j.record.waits(c) {
			continue
		}
		if err := j.file(&j.record.Files[i], do); err != nil {
			return fmt.Errorf("%w. The run was cut off: %s", err, CutOff)
		}
	}
	// A skipped file keeps its old notes, and a rollback also keeps its record.
	from, to := j.record.Before, j.record.After
	if j.undo {
		from, to = to, from
	}
	installed := maps.Clone(to)
	left := slices.DeleteFunc(slices.Clone(j.record.Files), func(c change) bool {
		return !j.skip[c.Path] || !j.undo && j.record.waits(c)
	})
	if j.undo && len(left) > 0 && j.saved == runFile {
		// Nobody can tell whether the run got to those files, and last.json is still that of an
		// older run. So this one stays cut off, until a rollback or an apply gets to them.
		return do(save(path(installedFile), j.record.Before))
	}
	for _, c := range left {
		if delete(installed, c.Path); from[c.Path] != nil {
			installed[c.Path] = from[c.Path]
		}
	}
	if err := do(save(path(installedFile), installed)); err != nil {
		return err
	}
	if len(left) == 0 && !j.undo {
		return do(edit.Move(path(runFile), path(lastFile)))
	}
	if len(left) > 0 {
		j.record.After = installed
		if j.undo {
			for i := range left {
				left[i].Pending = true
			}
			j.record.Files = left
		}
		if err := do(save(path(lastFile), j.record)); err != nil {
			return err
		}
	}
	return do(edit.Remove(path(runFile)))
}

// file carries out one change. An app can save the file at any time, so it reads the file
// again and works from what is there. It stops when that is not what the user saw.
func (j *Job) file(stored *change, do func(error) error) error {
	c := *stored
	if j.undo {
		c = c.turned()
	}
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
			shown := j.shown[c.Path][i]
			if shown.State == PutBack {
				shown.State = Update
			}
			if p != shown {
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
		if !equal(text, c.Before) { // save the new texts first, so an undo keeps the app's change
			c.Before, c.After = text, result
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
