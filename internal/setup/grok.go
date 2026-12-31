package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// Grok reads the hooks, instructions and skills in ~/.claude as well as its own, and the user can switch
// each of them off. So where pf's parts are there, the same ones in Grok's own files would load twice: pf then
// gives Grok only what it does not get from Claude Code.

// claudeFolder is where Grok looks. It does not follow CLAUDE_CONFIG_DIR.
const claudeFolder = ".claude"

// The names that Grok has for the parts, in [compat.claude] of its config.toml.
const (
	hookCell  = "hooks"
	ruleCell  = "agents" // not "rules", which is another folder
	skillCell = "skills"
)

// cell gives Grok's name for what is in the file.
func (d doc) cell() string {
	if d.block {
		return ruleCell
	}
	return hookCell
}

// grok is what Grok gets of Claude Code's.
type grok struct {
	reads  map[string]bool // by cell: Grok looks there
	gets   map[string]bool // by cell: and pf's part is there
	broken bool            // Grok cannot read its own settings. Then it does not look at all
}

func grokNow(home string, cfg config.Config) grok {
	g := grok{reads: map[string]bool{}, gets: map[string]bool{}}
	h := called("grok", cfg.Profile, cfg.Profiles...)
	if cfg.Profile != "" || !h.chosen(home, cfg) { // what is in ~/.claude is for the default profile
		return g
	}
	var settings struct {
		Compat struct{ Claude map[string]any }
	}
	text, _, _, err := edit.Read(filepath.Join(h.root(home), "config.toml"))
	g.broken = err != nil || toml.Unmarshal([]byte(text), &settings) != nil
	for _, cell := range []string{hookCell, ruleCell, skillCell} {
		value, set := settings.Compat.Claude[cell]
		g.reads[cell] = !g.broken && (!set || value == true)
		switch strings.ToLower(strings.TrimSpace(os.Getenv("GROK_CLAUDE_" + strings.ToUpper(cell) + "_ENABLED"))) {
		case "true", "1", "on", "yes":
			g.reads[cell] = true
		case "false", "0", "off", "no":
			g.reads[cell] = false
		}
	}
	return g
}

// has reports whether d is a file of Grok's, and Grok gets the same from Claude Code's. stays tells what is in Claude
// Code's file after the run. The settings do not tell that, since pf can have to skip the file.
func (g grok) has(home string, d doc, stays func(path string, d doc, part string) bool) bool {
	if d.name != "grok" || !g.reads[d.cell()] {
		return false
	}
	theirs := doc{harness: called("claude", ""), block: d.block}
	name, part := theirs.hooks, "" // any of the hooks
	if d.block {
		name, part = theirs.rules, block
	}
	g.gets[d.cell()] = stays(filepath.Join(home, claudeFolder, name), theirs, part)
	return g.gets[d.cell()]
}

// file tells the user in the plan what Grok gets without a change of pf's.
func (g grok) file(home string, cfg config.Config) *File {
	h := called("grok", "", cfg.Profiles...)
	f := File{Harness: "grok", Title: h.title, Path: filepath.Join(home, claudeFolder)}
	f.Target = f.Path
	if g.broken {
		f.Path = filepath.Join(h.root(home), "config.toml")
		f.Target, f.Hint = f.Path, "it is not valid. Until you fix it, Grok reads nothing of Claude Code's. After that, run `pf apply` again"
		return &f
	}
	var parts []string
	for _, p := range [][2]string{{hookCell, "hooks"}, {ruleCell, "instructions"}, {skillCell, "skills"}} {
		if g.gets[p[0]] {
			parts = append(parts, p[1])
		}
	}
	if len(parts) == 0 {
		return nil
	}
	list := parts[0]
	if last := len(parts) - 1; last > 0 {
		list = strings.Join(parts[:last], ", ") + " and " + parts[last]
	}
	f.Hint = fmt.Sprintf("Grok reads Claude Code's %s here, so pf does not add them a second time", list)
	if g.gets[hookCell] {
		f.Hint += ". " + grokTrust
	}
	return &f
}

// grokTrust is what a user has to know about hooks in Grok.
const grokTrust = "In a new folder, Grok asks if you trust it, and runs no hooks there until you say yes"
