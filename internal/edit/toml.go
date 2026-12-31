package edit

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// SetTOML puts value at key, such as guard.root: over the old value, at the end of the key's table, or in a
// new table at the end.
func SetTOML(file, key, value string) (string, error) {
	text := []byte(file)
	line := "\n"
	if bytes.Contains(text, []byte("\r\n")) {
		line = "\r\n"
	}
	want := strings.Split(key, ".")
	parent, name := want[:len(want)-1], want[len(want)-1]
	p := unstable.Parser{KeepComments: true}
	p.Reset(text)
	var table []string
	inList := false // under [[...]]
	end := -1       // where the last line about parent ends
	for p.NextExpression() {
		e := p.Expression()
		if e.Kind == unstable.Comment {
			continue
		}
		var parts []string
		last := 0
		for it := e.Key(); it.Next(); {
			k := it.Node()
			parts = append(parts, string(k.Data))
			last = int(k.Raw.Offset + k.Raw.Length)
		}
		equals := last
		if e.Kind == unstable.KeyValue {
			last = int(e.Raw.Offset + e.Raw.Length)
			here := slices.Concat(table, parts)
			if !inList && slices.Equal(here, want) {
				for it := e.Value().Children(); it.Next(); {
					if it.Node().Kind == unstable.Comment {
						return "", fmt.Errorf("%s has comments inside its list, which pf would lose. Change it in the file", key)
					}
				}
				return string(text[:equals]) + " = " + value + string(text[last:]), nil
			}
			parts = here[:len(here)-1]
		} else {
			table, inList = parts, e.Kind == unstable.ArrayTable
		}
		if !inList && slices.Equal(parts, parent) {
			name = strings.Join(want[len(table):], ".") // a dotted key, as in guard.root = "allow"
			end = len(text)
			if i := bytes.IndexByte(text[last:], '\n'); i >= 0 {
				end = last + i + 1
			}
		}
	}
	if err := p.Error(); err != nil {
		return "", err
	}
	added := name + " = " + value + line
	head := string(text)
	if end >= 0 && end < len(head) {
		return head[:end] + added + head[end:], nil
	}
	if len(parent) == 0 && end < 0 { // the top of the file, before any table
		if head != "" {
			added += line
		}
		return added + head, nil
	}
	if head != "" && !strings.HasSuffix(head, "\n") {
		head += line
	}
	if end < 0 {
		if head != "" {
			head += line
		}
		head += "[" + strings.Join(parent, ".") + "]" + line
	}
	return head + added, nil
}

// RemoveTOML takes the line with key out, such as b = 1 under [a], or a.b = 1. A table that is empty after that goes too,
// unless keep says that it stays. A key that is written in another way, as in a = { b = 1 }, gives an error.
func RemoveTOML(text, key string, keep bool) (string, error) {
	want := strings.Split(key, ".")
	parent := want[:len(want)-1]
	p := unstable.Parser{KeepComments: true}
	p.Reset([]byte(text))
	line := func(at int) int { return strings.LastIndexByte(text[:at], '\n') + 1 }
	var table []string
	inList := false
	header, start, end, others := -1, -1, -1, 0 // others counts what else is in the table
	for p.NextExpression() {
		e := p.Expression()
		if e.Kind == unstable.Comment {
			if slices.Equal(table, parent) {
				others++
			}
			continue
		}
		var parts []string
		first := -1
		for it := e.Key(); it.Next(); {
			k := it.Node()
			parts = append(parts, string(k.Data))
			if first < 0 {
				first = int(k.Raw.Offset)
			}
		}
		switch {
		case e.Kind != unstable.KeyValue:
			if table, inList = parts, e.Kind == unstable.ArrayTable; slices.Equal(table, parent) {
				header = line(first)
				if head, _, _ := strings.Cut(text[first:], "\n"); strings.Contains(head, "#") {
					others++
				}
			}
		case !inList && slices.Equal(slices.Concat(table, parts), want):
			start, end = line(first), len(text)
			if i := strings.IndexByte(text[int(e.Raw.Offset+e.Raw.Length):], '\n'); i >= 0 {
				end = int(e.Raw.Offset+e.Raw.Length) + i + 1
			}
		case slices.Equal(table, parent):
			others++
		}
	}
	if err := p.Error(); err != nil {
		return "", err
	}
	if start < 0 {
		return "", fmt.Errorf("pf cannot take %s out of a file written this way", key)
	}
	if others > 0 || keep || header < 0 {
		return text[:start] + text[end:], nil
	}
	before, after := text[:header], text[end:]
	for _, line := range []string{"\r\n", "\n"} { // the empty line that came with the table
		if strings.HasSuffix(before, line+line) && (after == "" || strings.HasPrefix(after, line)) {
			before = strings.TrimSuffix(before, line)
			break
		} else if before == "" && strings.HasPrefix(after, line) {
			after = strings.TrimPrefix(after, line)
			break
		}
	}
	return before + after, nil
}
