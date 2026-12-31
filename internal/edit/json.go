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
	from       []int // where each kid starts, with its key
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
	d.UseNumber() // a number can be too large for Go's own types
	return readNode(d, text)
}

// readNode reads the next value. The text is valid, so an error is a bug.
func readNode(d *json.Decoder, text string) (*node, error) {
	n := &node{start: next(d, text)}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	if open, ok := token.(json.Delim); ok {
		n.kind = byte(open)
		for d.More() {
			n.from = append(n.from, next(d, text))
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

// next is where the next token starts.
func next(d *json.Decoder, text string) int {
	at := int(d.InputOffset())
	return at + len(text[at:]) - len(strings.TrimLeft(text[at:], " \t\r\n,:"))
}

// walk gives the node at path, whose steps are keys and indexes, and those above it. It
// gives nil when there is none.
func walk(text string, path []any) (nodes []*node) {
	at, err := parseJSON(text)
	if err != nil {
		return nil
	}
	nodes = []*node{at}
	for _, step := range path {
		switch step := step.(type) {
		case string:
			at = at.member(step)
		case int:
			if at.kind != '[' || step >= len(at.kids) {
				return nil
			}
			at = at.kids[step]
		}
		if at == nil {
			return nil
		}
		nodes = append(nodes, at)
	}
	return nodes
}

// GetJSON gives the text of the value at path, or "" when there is none.
func GetJSON(text string, path ...any) string {
	nodes := walk(text, path)
	if nodes == nil {
		return ""
	}
	n := nodes[len(nodes)-1]
	return text[n.start:n.end]
}

// ReplaceJSON puts value over the value at path, which must be there.
func ReplaceJSON(text string, value any, path ...any) (string, error) {
	nodes := walk(text, path)
	if nodes == nil {
		return "", fmt.Errorf("there is no %v", path)
	}
	n := nodes[len(nodes)-1]
	unit, line := style(text)
	begin := text[strings.LastIndex(text[:n.start], "\n")+1 : n.start]
	item, err := format(value, begin[:len(begin)-len(strings.TrimLeft(begin, " \t"))], unit, line)
	if err != nil {
		return "", err
	}
	return text[:n.start] + item + text[n.end:], nil
}

// RemoveJSON takes out the value at path, which must be there, with its key and one comma.
func RemoveJSON(text string, path ...any) (string, error) {
	nodes := walk(text, path)
	if len(nodes) < 2 {
		return "", fmt.Errorf("there is no %v", path)
	}
	n, parent := nodes[len(nodes)-1], nodes[len(nodes)-2]
	i := slices.Index(parent.kids, n)
	switch {
	case len(parent.kids) == 1:
		return text[:parent.start+1] + text[parent.end-1:], nil
	case i == 0:
		return text[:parent.from[0]] + text[parent.from[1]:], nil
	}
	return text[:parent.kids[i-1].end] + text[n.end:], nil
}

// AppendJSON adds value to the end of the list at path, and makes the list and the objects
// around it when they are missing. It follows the file's own indent and line ends.
func AppendJSON(text string, path []string, value any) (string, error) {
	keys := make([]any, len(path))
	for i, name := range path {
		keys[i] = name
	}
	nodes := walk(text, keys)
	if nodes == nil {
		return AddJSON(text, path, []any{value})
	}
	list := nodes[len(nodes)-1]
	if list.kind != '[' {
		return "", fmt.Errorf("%s is not a list", strings.Join(path, "."))
	}
	return insert(text, list, len(path), "", value)
}

// AddJSON puts value at path, which is not there yet: under the last name, in the object that the names before it lead
// to. It makes the objects that are missing, and follows the file's own indent and line ends.
func AddJSON(text string, path []string, value any) (string, error) {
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
	for depth, name := range path {
		next := at.member(name)
		if next == nil {
			for _, outer := range slices.Backward(path[depth+1:]) { // put the rest of the path in one new member
				value = map[string]any{outer: value}
			}
			return insert(text, at, depth, name, value)
		}
		if next.kind != '{' && depth < len(path)-1 {
			return "", fmt.Errorf("%s is not an object", strings.Join(path[:depth+1], "."))
		}
		at = next
	}
	return "", fmt.Errorf("%s is there already", strings.Join(path, "."))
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
	item, err := format(value, inner, unit, line)
	if err != nil {
		return "", err
	}
	if parent.kind == '{' {
		name, _ := json.Marshal(key)
		item = string(name) + ": " + item
	}
	if len(parent.kids) == 0 {
		return text[:parent.start+1] + line + inner + item + line + outer + text[parent.end-1:], nil
	}
	last := parent.kids[len(parent.kids)-1].end
	if line == "" {
		return text[:last] + ", " + item + text[last:], nil
	}
	return text[:last] + "," + line + inner + item + text[last:], nil
}

// format writes a value whose first line stands at indent.
func format(value any, indent, unit, line string) (string, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if line != "" {
		e.SetIndent(indent, unit)
	}
	if err := e.Encode(value); err != nil {
		return "", err
	}
	return strings.ReplaceAll(strings.TrimSpace(b.String()), "\n", line), nil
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
