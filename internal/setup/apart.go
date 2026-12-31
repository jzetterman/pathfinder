package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"

	"github.com/pelletier/go-toml/v2"

	"github.com/jzetterman/pathfinder/internal/edit"
)

// Grok loads the plugins that the user turned on for Claude Code, and follows the rules there that allow commands, whatever
// its folder is. No variable turns that off. One setting does, and Grok writes it itself after /import-claude. pf puts it in
// the settings of Grok in an added profile, since what is in ~/.claude is for the default one. For the other things that
// Grok reads there, see Environment.

const (
	grokSettings = "config.toml"
	apart        = "apart" // the name of the part
	apartTable   = "claude_compat"
	apartKey     = "imported"
	apartSetting = apartTable + "." + apartKey
	apartHint    = "this keeps the plugins of your default Claude Code out of Grok in this profile, and what that one allows"
)

// apartHook gives the setting the same form as a hook, so the notes and records can hold it. Grok writes the whole file anew,
// without its comments, so only the value tells that the part is there.
func apartHook() *Hook { return &Hook{Event: apartTable, Group: json.RawMessage("true")} }

func parseTOML(text string) (all map[string]any, err error) {
	if err = toml.Unmarshal([]byte(text), &all); err != nil {
		err = fmt.Errorf("it is not valid TOML: %w", err)
	}
	return all, err
}

func findApart(text string) []spot {
	all, _ := parseTOML(text) // valid reports the error
	table, _ := all[apartTable].(map[string]any)
	value, there := table[apartKey]
	if !there {
		return nil
	}
	group, err := json.Marshal(value)
	if err != nil { // such as a number that JSON does not have
		group = json.RawMessage("null")
	}
	return []spot{{hook: &Hook{Event: apartTable, Group: group}}}
}

// putApart makes the file hold the setting; nil takes it out. A table that is empty after that goes too, unless goal has it,
// see put.
func putApart(text string, want *Hook, goal string) (string, error) {
	if want == nil && findApart(text) == nil {
		return text, nil
	}
	var after string
	var err error
	if want != nil {
		after, err = edit.SetTOML(text, apartSetting, string(want.Group))
	} else {
		all, _ := parseTOML(goal)
		_, keep := all[apartTable]
		after, err = edit.RemoveTOML(text, apartSetting, keep)
	}
	if err == nil && !sameBut(text, after, want) {
		err = errors.New("pf cannot change this file")
	}
	if err != nil {
		return "", fmt.Errorf("%w. Set %s yourself, or take it out", err, apartSetting)
	}
	return after, nil
}

// sameBut reads both texts, and reports whether the second has the setting as want says, and all else as in the first.
func sameBut(before, after string, want *Hook) bool {
	now := findApart(after)
	if want == nil && now != nil || want != nil && (now == nil || !now[0].hook.same(want)) {
		return false
	}
	rest := func(text string) map[string]any {
		all, err := parseTOML(text)
		if err != nil {
			return map[string]any{"broken": text}
		}
		if table, ok := all[apartTable].(map[string]any); ok {
			table = maps.Clone(table)
			if delete(table, apartKey); len(table) == 0 {
				delete(all, apartTable)
			} else {
				all[apartTable] = table
			}
		}
		return all
	}
	a, b := rest(before), rest(after)
	return len(a)+len(b) == 0 || reflect.DeepEqual(a, b)
}

// sharedWith gives the title of Grok in another profile whose settings are this file too, through a link, or "".
func (d doc) sharedWith(home, target string) string {
	for _, profile := range append([]string{""}, d.others...) {
		other := doc{harness: called(d.name, profile, d.others...), apart: true}
		if _, real, _, err := edit.Read(other.path(home)); profile != d.profile && err == nil && real == target {
			return other.title
		}
	}
	return ""
}

// sharesSettings reports whether pf leaves this settings file as it is: it has the setting already, from pf or from the user,
// or it is that of another profile too, through a link.
func (p *planner) sharesSettings(d doc) (f File, skip bool) {
	path := d.path(p.home)
	text, target, _, err := edit.Read(path)
	if err != nil {
		return f, false // plan reports it
	}
	if now := findApart(text); len(now) == 1 && now[0].hook.same(apartHook()) {
		return f, true
	}
	if other := d.sharedWith(p.home, target); other != "" {
		return File{Harness: d.name, Title: d.title, Profile: d.profile, Path: path, Target: target,
			Hint: "through a link, this is also the file of " + other + ". So pf leaves it, and Grok here loads the plugins of your default Claude Code too"}, true
	}
	return f, false
}
