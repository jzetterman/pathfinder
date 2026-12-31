package setup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/jzetterman/pathfinder/internal/edit"
)

// Hook is one of our hooks as a harness's file holds it. A nil Hook is one that is not there. The
// block with the instructions has no Event, and its Group is the text.
type Hook struct {
	Event string          `json:"event"`
	Group json.RawMessage `json:"group"`
}

// same compares two hooks by their values, since an app can write a file its own way.
func (h *Hook) same(other *Hook) bool {
	if h == nil || other == nil {
		return h == other
	}
	plain := func(raw json.RawMessage) string {
		var value any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		_ = d.Decode(&value)
		data, _ := json.Marshal(value) // with sorted keys
		return string(data)
	}
	return h.Event == other.Event && plain(h.Group) == plain(other.Group)
}

// ours finds the name in a command that runs one of our hooks, wherever pf is.
var ours = regexp.MustCompile(`(?:^|[\s/])pf["']?\s+hook\s+([a-z-]+)`)

// spot is a place in a file that holds one of our hooks.
type spot struct {
	hook         *Hook
	group, entry int  // its place in the event's list, and in the group
	shared       bool // another tool has a hook in the same group
}

// find gives each place where a file calls our hook called name, or any of ours with "".
func find(text, name string) (spots []spot) {
	switch name {
	case block:
		return findBlock(text)
	case listed:
		return findListed(text)
	case apart:
		return findApart(text)
	}
	var events map[string]json.RawMessage
	_ = json.Unmarshal([]byte(edit.GetJSON(text, "hooks")), &events) // AppendJSON reports a wrong shape
	for event, raw := range events {
		var groups []json.RawMessage
		_ = json.Unmarshal(raw, &groups)
		for i, raw := range groups {
			var group map[string]json.RawMessage
			var entries []json.RawMessage
			_ = json.Unmarshal(raw, &group)
			_ = json.Unmarshal(group["hooks"], &entries)
			for j, entry := range entries {
				var line struct {
					Command string `json:"command"`
				}
				_ = json.Unmarshal(entry, &line)
				if m := ours.FindStringSubmatch(line.Command); m == nil || name != "" && m[1] != name {
					continue
				}
				if len(entries) > 1 { // leave the other tool's hook out
					group["hooks"], _ = json.Marshal([]json.RawMessage{entry})
					raw, _ = json.Marshal(group)
				}
				spots = append(spots, spot{&Hook{event, raw}, i, j, len(entries) > 1})
			}
		}
	}
	return spots
}

// put makes a file hold want as our hook called name; nil takes the hook out. A list or
// object that is empty after that goes too, unless goal has it: the text that the file
// should end up with when nobody else changes it.
func put(text, name string, want *Hook, goal string) (string, error) {
	switch name {
	case block:
		return putBlock(text, want)
	case listed:
		return putListed(text, want, goal)
	case apart:
		return putApart(text, want, goal)
	}
	spots := find(text, name)
	if len(spots) > 1 {
		return "", fmt.Errorf("%s is there more than once", name)
	}
	var err error
	if len(spots) == 1 {
		at := spots[0]
		if want != nil && want.Event == at.hook.Event && !at.shared {
			return edit.ReplaceJSON(text, want.Group, "hooks", want.Event, at.group)
		}
		path := []any{"hooks", at.hook.Event, at.group}
		if at.shared {
			path = append(path, "hooks", at.entry)
		}
		if text, err = edit.RemoveJSON(text, path...); err != nil {
			return "", err
		}
		for _, path := range [][]any{{"hooks", at.hook.Event}, {"hooks"}} {
			if left := edit.GetJSON(text, path...); (left == "[]" || left == "{}") && edit.GetJSON(goal, path...) == "" {
				if text, err = edit.RemoveJSON(text, path...); err != nil {
					return "", err
				}
			}
		}
	}
	if want == nil {
		return text, nil
	}
	return edit.AppendJSON(text, []string{"hooks", want.Event}, want.Group)
}
