package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/edit"
)

// field is one setting in a Config.
type field struct {
	key   string // such as guard.root
	value reflect.Value
}

// fields lists every setting of c, in the order of the struct.
func fields(c *Config) (out []field) {
	var walk func(prefix string, v reflect.Value)
	walk = func(prefix string, v reflect.Value) {
		for i := range v.NumField() {
			key := prefix + v.Type().Field(i).Tag.Get("toml")
			if key == "-" { // not in the file
				continue
			}
			if v.Field(i).Kind() == reflect.Struct {
				walk(key+".", v.Field(i))
			} else {
				out = append(out, field{key, v.Field(i)})
			}
		}
	}
	walk("", reflect.ValueOf(c).Elem())
	return out
}

func find(c *Config, key string) (reflect.Value, error) {
	var keys []string
	for _, f := range fields(c) {
		if f.key == key {
			return f.value, nil
		}
		keys = append(keys, f.key)
	}
	return reflect.Value{}, fmt.Errorf("there is no setting %q. The settings are: %s", key, strings.Join(keys, ", "))
}

// String gives every setting as a line of TOML.
func (c Config) String() string {
	var b strings.Builder
	for _, f := range fields(&c) {
		b.WriteString(f.key + " = " + literal(f.value) + "\n")
	}
	return b.String()
}

// Get gives one setting for a script to read: plain text, with each item of a list on a
// line of its own.
func (c Config) Get(key string) (string, error) {
	v, err := find(&c, key)
	if err != nil {
		return "", err
	}
	if v.Kind() != reflect.Slice {
		return fmt.Sprintln(v.Interface()), nil
	}
	var b strings.Builder
	for i := range v.Len() {
		if item := v.Index(i); item.Kind() == reflect.String {
			b.WriteString(item.String() + "\n")
		} else {
			b.WriteString(literal(item) + "\n")
		}
	}
	return b.String(), nil
}

// Setting is one setting and its value, as Set takes them.
type Setting struct{ Key, Value string }

// Diff gives the settings that change from a to b. It leaves out those that only the file can change.
func Diff(a, b Config) (all []Setting) {
	old := fields(&a)
	for i, f := range fields(&b) {
		if literal(f.value) == literal(old[i].value) {
			continue
		}
		switch f.value.Kind() {
		case reflect.Bool:
			value := "off"
			if f.value.Bool() {
				value = "on"
			}
			all = append(all, Setting{f.key, value})
		case reflect.String:
			all = append(all, Setting{f.key, f.value.String()})
		case reflect.Slice:
			names, ok := f.value.Interface().(Names)
			if ok && !slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, ",") }) {
				all = append(all, Setting{f.key, strings.Join(names, ",")})
			}
		}
	}
	return all
}

// literal writes a value as TOML.
func literal(v reflect.Value) string {
	var parts []string
	switch v.Kind() {
	case reflect.Slice:
		for i := range v.Len() {
			parts = append(parts, literal(v.Index(i)))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case reflect.Struct:
		for i := range v.NumField() {
			parts = append(parts, v.Type().Field(i).Tag.Get("toml")+" = "+literal(v.Field(i)))
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	case reflect.String: // a JSON string is a TOML string too
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(v.String()) // a string always encodes
		return strings.TrimSpace(b.String())
	}
	return fmt.Sprint(v.Interface())
}

// Set gives the text of a settings file with one setting changed. The rest of the text,
// comments too, stays as it is. A list takes its items with commas between them.
func Set(text, key, value string) (string, error) {
	before, had, err := parse(Default(), []byte(text))
	if err != nil {
		return "", fmt.Errorf("fix the file first: %w", err)
	}
	v, err := find(&before, key)
	if err != nil {
		return "", err
	}
	switch {
	case v.Kind() == reflect.Bool:
		on := slices.Contains([]string{"true", "on"}, value)
		if !on && value != "false" && value != "off" {
			return "", fmt.Errorf("%s is true or false, not %q", key, value)
		}
		v.SetBool(on)
	case v.Kind() == reflect.String:
		v.SetString(strings.TrimSpace(value)) // as parse does with the lines of text
	case v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.String:
		items := []string{}
		for item := range strings.SplitSeq(value, ",") {
			if item = strings.TrimSpace(item); item != "" {
				items = append(items, item)
			}
		}
		v.Set(reflect.ValueOf(items).Convert(v.Type()))
	default:
		return "", fmt.Errorf("%s has more than one part. Change it in the file", key)
	}
	out, err := edit.SetTOML(text, key, literal(v))
	if err != nil {
		return "", err
	}
	after, wrong, err := parse(Default(), []byte(out))
	for _, w := range wrong {
		if !slices.Contains(had, w) {
			return "", errors.New(w)
		}
	}
	// An unusual file, such as one with guard = { ... }, can end up wrong. Never write that.
	if err != nil || after.String() != before.String() {
		return "", fmt.Errorf("pf cannot change %s in a file written this way. Change it by hand", key)
	}
	return out, nil
}
