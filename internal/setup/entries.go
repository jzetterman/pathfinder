package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// T3 Code has an entry for each account of an agent. With t3 on, pf gives each added profile one for Claude Code and one
// for Codex. T3 starts a program by its path and without arguments, so an entry names a link to pf that tells the agent and
// the profile, such as claude-work. The links are in pf's own folder, and that tells which entries are pf's. So there is
// nothing to write down: at the end of a run, the entries follow from the settings.

// t3Drivers are the names that T3 Code has for the agents. Grok is off there for everybody.
var t3Drivers = []struct{ harness, driver string }{{"claude", "claudeAgent"}, {"codex", "codex"}}

// T3Driver gives the name that T3 Code has for an agent, or "".
func T3Driver(harness string) string {
	for _, d := range t3Drivers {
		if d.harness == harness {
			return d.driver
		}
	}
	return ""
}

const (
	t3Entries = "providerInstances"
	entryHint = "T3 Code shows these as more agents to choose, each with the account of its profile"
)

// account is an agent in an added profile.
type account struct{ harness, profile string }

func (a account) name() string { return a.harness + "-" + a.profile }

const t3Folder = "t3"

func t3Links(home string) string { return state(home, t3Folder) }

// Linked tells which agent in which profile a program starts that is one of pf's links for T3 Code.
func Linked(home, program string) (harness, profile string, ok bool) {
	name, ok := strings.CutPrefix(program, t3Links(home)+"/")
	harness, profile, cut := strings.Cut(name, "-")
	return harness, profile, ok && cut
}

// InT3 reports whether this is the folder in which T3 Code looks what an agent can do, before it has a project for it.
func InT3(home string) bool {
	here, err := os.Getwd()
	data, _ := filepath.EvalSymlinks(t3Data(home))
	return err == nil && data != "" && (here == data || strings.HasPrefix(here, data+"/"))
}

// accounts gives those that should have an entry: the settings name them, and pf has set them up.
func accounts(home string, all []config.Config, notes Notes) (want []account) {
	for _, cfg := range all {
		for _, d := range t3Drivers {
			if cfg.T3 && cfg.Profile != "" && called(d.harness, cfg.Profile, cfg.Profiles...).chosen(home, cfg) && notes.guarded(d.harness, cfg.Profile) {
				want = append(want, account{d.harness, cfg.Profile})
			}
		}
	}
	return want
}

// entry is the part of one of T3 Code's entries that tells whose account it uses.
type entry struct {
	Driver string `json:"driver"`
	Config struct {
		Program string `json:"binaryPath"`
		Home    string `json:"homePath"`
		Shadow  string `json:"shadowHomePath"` // of Codex: only the account is from there
	} `json:"config"`
	Environment []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"environment"`
}

func readEntries(text string) (map[string]entry, error) {
	var there struct {
		Entries map[string]entry `json:"providerInstances"`
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(text), &there); err != nil {
		return nil, fmt.Errorf("pf cannot read T3 Code's entries: %w", err)
	}
	return there.Entries, nil
}

// owner gives the profile whose account the entry uses, or "" for a folder that pf does not know.
func (e entry) owner(home string, added []string) string {
	if _, profile, ok := Linked(home, e.Config.Program); ok {
		return profile
	}
	i := slices.IndexFunc(t3Drivers, func(d struct{ harness, driver string }) bool { return d.driver == e.Driver })
	if i < 0 { // the others have only one account
		return config.DefaultProfile
	}
	variable := called(t3Drivers[i].harness, "").folderVar
	folder := e.Config.Shadow
	if folder == "" {
		folder = e.Config.Home
	}
	for _, v := range e.Environment {
		if folder == "" && v.Name == variable {
			folder = v.Value
		}
	}
	return Whose(home, variable, folder, added)
}

// Entry is one of T3 Code's entries: the name of the agent there, and the profile whose account it uses, or "" when pf
// cannot tell.
type Entry struct{ Driver, Profile string }

// T3Entries gives T3 Code's entries by their ids, and its id for this machine.
func T3Entries(home string, added []string) (all map[string]Entry, machine string) {
	text, _, _, _ := edit.Read(filepath.Join(t3Data(home), "settings.json"))
	there, _ := readEntries(text)
	all = map[string]Entry{}
	for _, d := range t3Drivers { // T3 has these also without a line in the file
		all[d.driver] = Entry{d.driver, config.DefaultProfile}
	}
	for id, e := range there {
		all[id] = Entry{e.Driver, e.owner(home, added)}
	}
	id, _ := os.ReadFile(filepath.Join(t3Data(home), "environment-id"))
	return all, strings.TrimSpace(string(id))
}

// setEntries makes the text of T3's settings have an entry of pf's for each of these accounts, and no others of pf's. An
// account for which the user has an entry gets none.
func setEntries(home, text string, want []account) (after string, parts []Part, err error) {
	there, err := readEntries(text)
	if err != nil {
		return "", nil, err
	}
	ids := slices.Sorted(maps.Keys(there))
	var added []string
	for _, a := range want {
		added = append(added, a.profile)
	}
	after = text
	for _, a := range want {
		driver := T3Driver(a.harness)
		id, state := driver+"_"+a.profile, Add
		if slices.ContainsFunc(ids, func(id string) bool { return there[id].Driver == driver && there[id].owner(home, added) == a.profile }) {
			state = Present
		} else if slices.Contains(ids, id) {
			state = Taken
		}
		if parts = append(parts, Part{a.name(), state}); state != Add {
			continue
		}
		h := called(a.harness, a.profile)
		settings := map[string]any{"binaryPath": filepath.Join(t3Links(home), a.name()), "homePath": h.root(home)}
		if a.harness == "codex" {
			settings["setupMode"] = "existing" // and not a Codex that T3 installs
		}
		if after, err = edit.AddJSON(after, []string{t3Entries, id}, map[string]any{
			"driver": driver, "displayName": h.title, "enabled": true, "config": settings}); err != nil {
			return "", nil, err
		}
	}
	for _, id := range ids {
		harness, profile, ok := Linked(home, there[id].Config.Program)
		if a := (account{harness, profile}); ok && !slices.Contains(want, a) {
			if after, err = edit.RemoveJSON(after, t3Entries, id); err != nil {
				return "", nil, err
			}
			parts = append(parts, Part{a.name(), TakeOut})
		}
	}
	if len(there) > 0 && edit.GetJSON(after, t3Entries) == "{}" {
		after, err = edit.RemoveJSON(after, t3Entries)
	}
	return after, parts, err
}

// entriesFile tells what a run does to T3 Code's entries, or gives nil for nothing.
func entriesFile(home string, want []account) *File {
	if !T3(home) {
		return nil
	}
	f := &File{Harness: "t3", Title: "T3 Code", Path: filepath.Join(t3Data(home), "settings.json")}
	text, target, exists, err := edit.Read(f.Path)
	f.Target, f.New, f.Err = target, !exists, err
	if err == nil {
		_, f.Parts, f.Err = setEntries(home, text, want)
	}
	if f.Err != nil && len(want) == 0 && !strings.Contains(text, t3Links(home)) || f.Err == nil && len(f.Parts) == 0 {
		return nil
	}
	if slices.ContainsFunc(f.Parts, func(p Part) bool { return p.State == Add }) {
		f.Hint = entryHint
	}
	return f
}

// t3Rounds is how often pf tries again when T3 Code saves its settings at the same moment.
const t3Rounds = 3

// doEntries changes T3 Code's entries. T3 can be open: it reads the changed file by itself.
func doEntries(home string, want []account) error {
	f := entriesFile(home, want)
	if f == nil || f.Err != nil { // the plan told why
		return nil
	}
	for _, a := range want {
		if err := linkTo(filepath.Join(t3Links(home), a.name()), programPath(home)); err != nil {
			return err
		}
	}
	for range t3Rounds {
		text, target, _, err := edit.Read(f.Path)
		if err != nil {
			return err
		}
		after, _, err := setEntries(home, text, want)
		if err != nil || after == text {
			return err
		}
		if now, _, _, err := edit.Read(f.Path); err != nil || now != text {
			continue
		}
		err = edit.Write(target, after)
		step()
		return err
	}
	return errors.New("T3 Code keeps changing its settings. Close it, and run: pf apply")
}

// linkTo makes a link at path that leads to target.
func linkTo(path, target string) error {
	if now, err := os.Readlink(path); err == nil && now == target {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := edit.Remove(path); err != nil {
		return err
	}
	return os.Symlink(target, path)
}

// t3 adds to the plan what the run does to T3 Code's entries. want has the accounts that should have one after it.
func (j *Job) t3(want []account) {
	f := entriesFile(j.home, want)
	if f == nil {
		return
	}
	j.files = append(j.files, *f)
	j.Skipped = j.Skipped || f.Err != nil
	for _, p := range f.Parts {
		if p.State == Add || p.State == TakeOut {
			j.Changes++
		}
	}
}

// after gives the notes as they are once the run is done.
func (r *record) after(undo bool) Notes {
	notes := Notes{}
	maps.Copy(notes, r.Notes)
	for _, c := range r.Files {
		if undo {
			c = c.turned()
		}
		if c.NoteAfter != nil {
			notes[c.Path] = c.NoteAfter
		} else {
			delete(notes, c.Path)
		}
	}
	return notes
}
