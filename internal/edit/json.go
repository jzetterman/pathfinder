// Package edit changes a part of a user's file and leaves every other byte as it is.
package edit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// node is a JSON value with its place in the text. An object has a key for each kid.
type node struct {
	start, end int
	kind       byte // '{', '[' or 0 for a value without kids
	keys       []string
	kids       []*node
}

// member is the value of a key, or nil. Of two members with one name, the last counts, as
// in JavaScript.
func (n *node) member(key string) *node {
	for i, k := range slices.Backward(n.keys) {
		if k == key {
			return n.kids[i]
		}
	}
	return nil
}

func parseJSON(text string) (*node, error) {
	if !json.Valid([]byte(text)) {
		return nil, errors.New("it is not valid JSON")
	}
	d := json.NewDecoder(strings.NewReader(text))
	return readNode(d, text)
}

// readNode reads the next value. The text is valid, so an error is a bug.
func readNode(d *json.Decoder, text string) (*node, error) {
	at := int(d.InputOffset())
	n := &node{start: at + len(text[at:]) - len(strings.TrimLeft(text[at:], " \t\r\n,:"))}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	if open, ok := token.(json.Delim); ok {
		n.kind = byte(open)
		for d.More() {
			if n.kind == '{' {
				key, err := d.Token()
				if err != nil {
					return nil, err
				}
				n.keys = append(n.keys, key.(string))
			}
			kid, err := readNode(d, text)
			if err != nil {
				return nil, err
			}
			n.kids = append(n.kids, kid)
		}
		if _, err := d.Token(); err != nil {
			return nil, err
		}
	}
	n.end = int(d.InputOffset())
	return n, nil
}

// AppendJSON adds value to the end of the list at path, and makes the list and the objects
// around it when they are missing. It follows the file's own indent and line ends.
func AppendJSON(text string, path []string, value any) (string, error) {
	if strings.TrimSpace(text) == "" {
		text = "{}\n"
	}
	at, err := parseJSON(text)
	if err != nil {
		return "", err
	}
	if at.kind != '{' {
		return "", errors.New("it does not hold a JSON object")
	}
	depth, key := 0, ""
	for i, name := range path {
		next := at.member(name)
		if next == nil { // put the rest of the path in one new member
			value = []any{value}
			for _, outer := range slices.Backward(path[i+1:]) {
				value = map[string]any{outer: value}
			}
			key = name
			break
		}
		want, kind := byte('{'), "an object"
		if i == len(path)-1 {
			want, kind = '[', "a list"
		}
		if next.kind != want {
			return "", fmt.Errorf("%s is not %s", strings.Join(path[:i+1], "."), kind)
		}
		at = next
		depth++
	}
	return insert(text, at, depth, key, value)
}

// insert puts value after the last kid of parent, under key when parent is an object.
func insert(text string, parent *node, depth int, key string, value any) (string, error) {
	unit, line := style(text)
	outer := strings.Repeat(unit, depth)
	inner := outer + unit
	if len(parent.kids) > 0 && parent.kind == '[' {
		first := parent.kids[0].start
		if lead := text[strings.LastIndex(text[:first], "\n")+1 : first]; line != "" && strings.TrimSpace(lead) == "" {
			inner = lead
		}
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if line != "" {
		e.SetIndent(inner, unit)
	}
	if err := e.Encode(value); err != nil {
		return "", err
	}
	item := strings.TrimSpace(b.String())
	if key != "" {
		name, _ := json.Marshal(key)
		item = string(name) + ": " + item
	}
	item = strings.ReplaceAll(item, "\n", line)
	if len(parent.kids) == 0 {
		return text[:parent.start+1] + line + inner + item + line + outer + text[parent.end-1:], nil
	}
	last := parent.kids[len(parent.kids)-1].end
	if line == "" {
		return text[:last] + ", " + item + text[last:], nil
	}
	return text[:last] + "," + line + inner + item + text[last:], nil
}

// style is the indent and the line end that a JSON text uses. Both are empty when an
// object with members is all on one line.
func style(text string) (unit, line string) {
	body := strings.TrimSpace(text)
	if !strings.Contains(body, "\n") && strings.Contains(body, ":") {
		return "", ""
	}
	unit, line = "  ", "\n"
	if strings.Contains(text, "\r\n") {
		line = "\r\n"
	}
	for l := range strings.SplitSeq(body, "\n") {
		if rest := strings.TrimLeft(l, " \t"); len(rest) < len(l) && strings.TrimSpace(rest) != "" {
			return l[:len(l)-len(rest)], line
		}
	}
	return unit, line
}
