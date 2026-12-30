package setup

import (
	_ "embed"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/edit"
)

// Pi has no settings for hooks. It loads extensions, and the one of pf calls each hook. That is a folder of
// pf's own, so it is added, updated and taken out as a skill is: see skills.go.

//go:embed pi.ts
var piExtension string

// extension is the name of the part, and of its folder among the extensions of Pi or the plugins of Hermes and Antigravity.
const extension = "pathfinder"

// extensionDir is the folder with the extension, or "" for a harness with settings for hooks.
func (h harness) extensionDir(home string) string {
	if h.extensions == "" {
		return ""
	}
	return filepath.Join(h.root(home), h.extensions, extension)
}

// callsPf reports whether the extension in this folder still runs our hooks. A user can have changed it.
func callsPf(dir string) bool {
	return slices.ContainsFunc([]string{"index.ts", "__init__.py", "hooks.json"}, func(name string) bool {
		text, _, _, _ := edit.Read(filepath.Join(dir, name))
		return strings.Contains(text, ".local/bin/pf")
	})
}

// rulesPath is the file with the instructions. Pi reads only the first one of these names that is there, so a
// new AGENTS.md would hide the CLAUDE.md of a user who has only that.
func (h harness) rulesPath(home string) string {
	if h.name == "pi" {
		for _, name := range []string{"AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"} {
			path := filepath.Join(h.root(home), name)
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				return path
			}
		}
	}
	return filepath.Join(h.root(home), h.rules)
}

// replaced reports whether the harness reads another file in place of its instructions. For Codex, an empty one does
// not count.
func (h harness) replaced(home string) bool {
	if h.instead == "" {
		return false
	}
	text, _, exists, _ := edit.Read(filepath.Join(h.root(home), h.instead))
	return exists && (h.name == "pi" || strings.TrimSpace(text) != "")
}
