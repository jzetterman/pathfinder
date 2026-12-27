package setup

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/jzetterman/pathfinder/internal/edit"
)

const notesFile = "installed.json"

// Note is what pf has put in one file, and what the file would be without it.
type Note struct {
	Harness   string           `json:"harness"`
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
	Version int   `json:"version"`
	Files   Notes `json:"files"`
}

func loadNotes(home string) (Notes, error) {
	disk := notesOnDisk{Version: fileVersion}
	path := state(home, notesFile)
	if _, err := load(path, &disk); err != nil {
		return nil, err
	}
	if disk.Version != fileVersion {
		return nil, fmt.Errorf("%s is from another version of pf. Use that one", path)
	}
	if disk.Files == nil {
		disk.Files = Notes{}
	}
	return disk.Files, nil
}

func (n Notes) save(home string) error {
	return save(state(home, notesFile), notesOnDisk{fileVersion, n})
}

func (n Notes) same(other Notes) bool {
	a, _ := json.Marshal(n)
	b, _ := json.Marshal(other)
	return bytes.Equal(a, b)
}

// of gives the paths of a harness's files. One harness has more than one when it runs with
// different folders, as with CODEX_HOME.
func (n Notes) of(h harness) (paths []string) {
	for path, note := range n {
		if note.Harness == h.name {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths
}

// without takes the hooks in the note out of a file's text. If the text is still as pf left
// it, the result is the exact text that the user had.
func (n *Note) without(text *string) (parts []Part, result *string, err error) {
	c := change{Before: n.With, After: n.Without}
	for _, name := range n.names() {
		c.Parts = append(c.Parts, partChange{name, n.Hooks[name], nil})
	}
	return c.on(text)
}

// names gives the hooks in the note: first those that this pf knows, in their order, and
// then those of a newer pf.
func (n *Note) names() []string {
	place := func(name string) int {
		for i, hook := range hooks {
			if hook.name == name {
				return i
			}
		}
		return len(hooks)
	}
	return slices.SortedFunc(maps.Keys(n.Hooks), func(a, b string) int {
		return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a, b))
	})
}

// at gives the note for the file at path, which leads to target now. When the user has
// pointed a link at another file, the note of the first one stays, under its real path.
func (n Notes) at(path, target string) *Note {
	old := n[path]
	if old == nil || old.Target == target {
		return old
	}
	if _, real, exists, err := edit.Read(old.Target); err != nil || !exists || real != old.Target {
		return old // the same file, in another place
	}
	n[old.Target] = old
	other := n[target]
	delete(n, path)
	delete(n, target)
	return other
}

// settle follows the links of a harness's files, and leaves one note for each real file.
func (n Notes) settle(h harness) {
	seen := map[string]bool{}
	for _, again := range []bool{false, true} {
		for _, path := range n.of(h) {
			_, target, _, err := edit.Read(path)
			if err != nil {
				continue
			}
			if !again {
				if note := n.at(path, target); note != nil {
					n[path] = note
				}
			} else if seen[target] {
				delete(n, path)
			}
			seen[target] = again
		}
	}
}
