package setup

import (
	_ "embed"
	"encoding/json"
	"path/filepath"

	"github.com/jzetterman/pathfinder/internal/edit"
)

// Antigravity has a hooks.json for the user, and one mistake in it turns off every hook there. A plugin can have a
// hooks.json of its own, so pf adds a plugin. That is a folder of pf's own, as Pi's extension is: see pi.go.

//go:embed antigravity.json
var antigravityHooks string

const antigravityManifest = `{
  "name": "pathfinder"
}
`

// turnedOff tells the user when Antigravity does not load the plugin. It keeps that choice in a file of its own.
func (h harness) turnedOff(home string) string {
	if h.name != "antigravity" {
		return ""
	}
	var settings struct {
		Plugins map[string]struct{ Enabled *bool }
	}
	text, _, _, _ := edit.Read(filepath.Join(h.root(home), "config.json"))
	if json.Unmarshal([]byte(text), &settings) != nil {
		return ""
	}
	if on := settings.Plugins[extension].Enabled; on == nil || *on {
		return ""
	}
	return "you turned the plugin off, so its hooks do not run. To turn it on: agy plugin enable " + extension
}
