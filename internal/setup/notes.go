package setup

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/jzetterman/pathfinder/internal/edit"
)

const notesFile = "installed.json"

// Note is what pf has put in one file, and what the file would be without it.
type Note struct {
	Harness   string           `json:"harness"`
	Profile   string           `json:"profile,omitempty"` // "" is the default one
	Block     bool             `json:"block,omitempty"`   // the file has the instructions, not the hooks
	Apart     bool             `json:"apart,omitempty"`   // the file has Grok's settings, see apart.go
	Target    string           `json:"target"`
	NewFolder bool             `json:"newFolder,omitempty"` // pf made the file's folder
	Unsure    bool             `json:"unsure,omitempty"`    // the run was cut off, and nobody can tell whether it wrote the file
	With      *string          `json:"with"`                // the file as pf left it
	Without   *string          `json:"without"`             // the same file without pf; nil when there would be none
	Hooks     map[string]*Hook `json:"hooks"`
}

// Notes has a note for each file, by its path.
type Notes map[string]*Note

type notesOnDisk struct {
	Version int        `json:"version"`
	Files   Notes      `json:"files"`
	Skills  skillNotes `json:"skills"`
}

func loadNotes(home string) (Notes, skillNotes, error) {
	disk := notesOnDisk{Version: fileVersion}
	path := state(home, notesFile)
	if _, err := load(path, &disk); err != nil {
		return nil, nil, err
	}
	if disk.Version != fileVersion {
		return nil, nil, fmt.Errorf("%s is from another version of pf. Use that one", path)
	}
	if disk.Files == nil {
		disk.Files = Notes{}
	}
	if disk.Skills == nil {
		disk.Skills = skillNotes{}
	}
	return disk.Files, disk.Skills, nil
}

// Applied reports whether pf has added something to a harness.
func Applied(home string) bool {
	notes, skills, _ := loadNotes(home)
	return len(notes)+len(skills) > 0
}

func saveNotes(home string, files Notes, skills skillNotes) error {
	return save(state(home, notesFile), notesOnDisk{fileVersion, files, skills})
}

// sameJSON compares two values by what pf would save of them.
func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// is reports whether the note is for this harness in this profile.
func (n *Note) is(h harness) bool { return n.Harness == h.name && n.Profile == h.profile }

// of gives the paths of a harness's files of one kind. One harness has more than one when it runs
// with different folders, as with CODEX_HOME. Harnesses can share a file with instructions, so
// those of every harness are together.
func (n Notes) of(h doc) (paths []string) {
	for path, note := range n {
		if note.Block == h.block && note.Apart == h.apart && (h.block || note.is(h.harness)) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths
}

// was gives what the user had in place of a part of ours, and gets back. Only Grok's setting can have that. A hook that the
// user changed calls pf too, so it goes.
func (n *Note) was(name string) *Hook {
	if name == apart {
		if spots := findApart(deref(n.Without)); len(spots) > 0 {
			return spots[0].hook
		}
	}
	return nil
}

// without takes the hooks in the note out of a file's text. If the text is still as pf left
// it, the result is the exact text that the user had.
func (n *Note) without(text *string) (parts []Part, result *string, err error) {
	c := change{Harness: n.Harness, Block: n.Block, Apart: n.Apart, Before: n.With, After: n.Without}
	for _, name := range n.names() {
		c.Parts = append(c.Parts, partChange{name, n.Hooks[name], n.was(name)})
	}
	return c.on(text)
}

// now gives a note for what is ours in a file at this moment: the hooks in n that are still
// there, and each one that is equal to what this pf writes. The file can have those from
// another machine, or from a pf that the user had before.
func (n *Note) now(wants []want, text *string) (*Note, error) {
	in := *n
	in.Hooks = map[string]*Hook{}
	var theirs []string // to pf they were the user's until now
	names := n.names()
	known := map[string]*Hook{}
	for _, want := range wants {
		names = append(names, want.name)
		known[want.name] = want.hook
	}
	for _, name := range names {
		spots := find(deref(text), name)
		if len(spots) != 1 {
			continue
		}
		at := spots[0].hook
		if at.same(n.Hooks[name]) {
			in.Hooks[name] = at
		} else if at.same(known[name]) && name != apart { // that one has no name of pf in it, so it is the user's
			in.Hooks[name] = at
			theirs = append(theirs, name)
		}
	}
	_, without, err := in.without(text)
	if err != nil {
		return nil, err
	}
	in.With, in.Without = text, without
	return &in, in.drop(theirs, n.Without)
}

// drop takes hooks out of the text that the note keeps for an uninstall, which must not
// bring back a hook that calls pf. goal is that text as it was before this run.
func (n *Note) drop(names []string, goal *string) error {
	for _, name := range names {
		if n.Without == nil {
			return nil
		}
		text, err := put(*n.Without, name, nil, deref(goal))
		if err != nil {
			return err
		}
		n.Without = &text
	}
	return nil
}

// names gives the hooks in the note: first those that this pf knows, in their order, and
// then those of a newer pf.
func (n *Note) names() []string {
	return slices.SortedFunc(maps.Keys(n.Hooks), func(a, b string) int {
		return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a, b))
	})
}

// place gives a hook's place in hooks, or the end for one that this pf does not know.
func place(name string) int {
	for i, hook := range hooks {
		if hook.name == name {
			return i
		}
	}
	return len(hooks)
}

// made reports whether pf made this folder, for another file in it.
func (n Notes) made(dir string) bool {
	for _, note := range n {
		if note.NewFolder && filepath.Dir(note.Target) == dir {
			return true
		}
	}
	return false
}

// at gives the note for h's file at path, which leads to target now. When the user has
// pointed a link at another file, the note of the first one stays, under its real path.
func (n Notes) at(home string, h doc, path, target string) *Note {
	text, _, _, _ := edit.Read(path)
	var here *Note // the best one for the file itself: of any link to it, or from before a link moved
	for _, path := range n.of(h) {
		if note := n[path]; note.Target == target {
			here = best(text, note, here)
		}
	}
	old := n[path]
	if old == nil || old.Target == target {
		return here
	}
	first, real, exists, err := edit.Read(old.Target)
	// Grok's setting has no mark of pf's. So the file has to be as pf left it, and not that of another profile.
	mine := func(text, target string) bool {
		return !h.apart || old.fits(text) > 0 && h.sharedWith(home, target) == ""
	}
	switch {
	case err == nil && (!exists || real == target): // the same file, or another one took its place
	case err != nil || real == old.Target:
		n[old.Target] = best(first, old, n[old.Target])
	case mine(first, real): // the first file has moved too, and a link to it is in its old place
		n[real] = best(first, old.moved(real), n[real])
	}
	gone := err == nil && (!exists || real == target)
	if here == nil && old.fits(text) > 0 && (gone || !h.apart) && mine(text, target) { // the first file in a new place, or a copy of it
		here = old.moved(target)
	}
	if here == nil { // a file that pf has not seen
		delete(n, path)
	}
	return here
}

// moved gives the note for the same file in another place, which the user chose. So the
// file and its folder are theirs, even if pf made the first ones.
func (n *Note) moved(target string) *Note {
	to := *n
	to.Target, to.NewFolder = target, false
	if to.Without == nil {
		to.Without = empty(to.Block || to.Apart)
	}
	return &to
}

// settle follows the links of a harness's files, and leaves one note for each real file.
func (n Notes) settle(home string, h doc) {
	for _, path := range n.of(h) {
		if _, target, _, err := edit.Read(path); err == nil {
			harness, profile := n[path].Harness, n[path].Profile
			if note := n.at(home, h, path, target); note != nil {
				own := *note // it can be the note of another harness that has the same file
				own.Harness, own.Profile = harness, profile
				n[path] = &own
			}
		}
	}
	first := map[string]string{}
	for _, path := range n.of(h) {
		text, target, _, err := edit.Read(path)
		if err != nil {
			continue
		}
		if kept, ok := first[target]; ok {
			// Another link needs the file, so it stays, even if pf made it.
			n[kept] = best(text, n[kept], n[path]).moved(target)
			delete(n, path)
		} else {
			first[target] = path
		}
	}
}

// fits counts the hooks in the note that a file with this text has. The exact text that pf
// left counts for more than any number of hooks.
func (n *Note) fits(text string) (count int) {
	if equal(&text, n.With) {
		count = 100 // more than there will be hooks
	}
	if n.Apart { // any file of Grok's can have the setting, such as that of another profile
		return count
	}
	for name, hook := range n.Hooks {
		if spots := find(text, name); len(spots) == 1 && spots[0].hook.same(hook) {
			count++
		}
	}
	return count
}

// best gives the one of two notes that fits a file's text better. The second can be nil.
func best(text string, a, b *Note) *Note {
	if b != nil && b.fits(text) > a.fits(text) {
		return b
	}
	return a
}
