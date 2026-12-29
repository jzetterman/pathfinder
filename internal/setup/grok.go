package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// Grok reads the hooks, instructions and skills in ~/.claude as well as its own, and the user can switch
// each of them off. So when pf sets up Claude Code there, a part of Grok's own would load twice: pf then gives
// Grok only what it does not get from Claude Code.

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

// grok is what Grok reads of Claude Code's.
type grok struct {
	reads  map[string]bool // by cell
	shares bool            // pf sets up Claude Code where Grok looks
	err    error           // Grok's settings do not say what it reads
}

func grokNow(home string, cfg config.Config) (g grok) {
	claude, own := called("claude"), called("grok")
	if !own.chosen(home, cfg) {
		return g
	}
	real := func(dir string) string { // the folder can be a link, or not be there yet
		at, _ := edit.Real(filepath.Join(dir, "x"))
		return at
	}
	g.shares = claude.chosen(home, cfg) && real(claude.root(home)) == real(filepath.Join(home, claudeFolder))
	var settings struct {
		Compat struct{ Claude map[string]any }
	}
	path := filepath.Join(own.root(home), "config.toml")
	text, _, _, err := edit.Read(path)
	if err == nil && toml.Unmarshal([]byte(text), &settings) != nil {
		err = errors.New("it is not valid TOML")
	}
	if err != nil && g.shares {
		g.err = fmt.Errorf("pf cannot see in it what Grok reads of Claude Code's: %w", err)
	}
	g.reads = map[string]bool{}
	for _, cell := range []string{hookCell, ruleCell, skillCell} {
		value, set := settings.Compat.Claude[cell]
		g.reads[cell] = !set || value == true
		switch strings.ToLower(strings.TrimSpace(os.Getenv("GROK_CLAUDE_" + strings.ToUpper(cell) + "_ENABLED"))) {
		case "true", "1", "on", "yes":
			g.reads[cell] = true
		case "false", "0", "off", "no":
			g.reads[cell] = false
		}
	}
	return g
}

// has reports whether the harness is Grok and gets the part from Claude Code.
func (g grok) has(h harness, cell string) bool {
	return h.name == "grok" && g.shares && g.reads[cell]
}

// skips reports whether the harness is Grok and pf cannot tell what it needs.
func (g grok) skips(h harness) bool { return h.name == "grok" && g.err != nil }

// file tells the user in the plan what Grok gets without a change, or why pf leaves it alone.
func (g grok) file(home string, cfg config.Config) *File {
	f := File{Harness: "grok", Title: called("grok").title, Path: filepath.Join(home, claudeFolder)}
	if g.err != nil {
		f.Path, f.Err = filepath.Join(called("grok").root(home), "config.toml"), g.err
		return &f
	}
	var parts []string
	for _, p := range []struct {
		cell, name string
		on         bool
	}{{hookCell, "hooks", true}, {ruleCell, "instructions", cfg.Instructions.Enabled}, {skillCell, "skills", len(cfg.Skills.On()) > 0}} {
		if p.on && g.shares && g.reads[p.cell] {
			parts = append(parts, p.name)
		}
	}
	if len(parts) == 0 {
		return nil
	}
	list := parts[0]
	if last := len(parts) - 1; last > 0 {
		list = strings.Join(parts[:last], ", ") + " and " + parts[last]
	}
	f.Target = f.Path
	f.Hint = fmt.Sprintf("Grok reads Claude Code's %s here, so pf does not add them a second time", list)
	if slices.Contains(parts, "hooks") {
		f.Hint += ". " + grokTrust
	}
	return &f
}

// grokTrust is what a user has to know about hooks in Grok.
const grokTrust = "In a new folder, Grok asks if you trust it, and runs no hooks there until you say yes"
