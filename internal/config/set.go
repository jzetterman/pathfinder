package config

import (
	"bytes"
	"cmp"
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
			if reviewers, ok := f.value.Interface().(Reviewers); ok {
				all = append(all, Setting{f.key, reviewers.String()})
			}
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
	if reviewers, ok := v.Interface().(Reviewers); ok {
		text := reviewers.String()
		if len(strings.Fields(text)) == 2 && len(reviewers) == 2 {
			// A pf that knows one reviewer would read the second one as the effort of the first. It refuses three words.
			text = strings.Replace(text, ",", " ,", 1)
		}
		v = reflect.ValueOf(text)
	}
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

// items takes a list with commas apart.
func items(list string) (all []string) {
	for item := range strings.SplitSeq(list, ",") {
		if item = strings.TrimSpace(item); item != "" {
			all = append(all, item)
		}
	}
	return all
}

// Set gives the text of a settings file with one setting changed. The rest of the text,
// comments too, stays as it is. A list takes its items with commas between them.
func Set(text, key, value string) (string, error) {
	return change(text, key, func(v reflect.Value) error {
		switch {
		case v.Kind() == reflect.Bool:
			on := slices.Contains([]string{"true", "on"}, value)
			if !on && value != "false" && value != "off" {
				return fmt.Errorf("%s is true or false, not %q", key, value)
			}
			v.SetBool(on)
		case v.Kind() == reflect.String:
			v.SetString(strings.TrimSpace(value)) // as parse does with the lines of text
		case isList(v):
			setList(v, items(value))
		default:
			return fmt.Errorf("%s has more than one part. Change it in the file", key)
		}
		return nil
	})
}

// Add gives the text of a settings file with more items in a list. now has the settings that count, since the file of a
// profile may not have the list yet, and then it starts from the shared one. A reviewer that is there gets the new effort.
func Add(text string, now Config, key, value string) (string, error) {
	return edited(text, now, key, value, func(list []string, item string) ([]string, error) {
		if key == reviewKey && slices.Equal(list, []string{NoModel}) {
			list = nil
		}
		if i := place(list, key, item); i >= 0 {
			list[i] = item
			return list, nil
		}
		return append(list, item), nil
	})
}

// Remove gives the text of a settings file without some items of a list. A reviewer needs no effort. See Add for now.
func Remove(text string, now Config, key, value string) (string, error) {
	return edited(text, now, key, value, func(list []string, item string) ([]string, error) {
		i := place(list, key, item)
		if i < 0 {
			return nil, fmt.Errorf("%s does not have %q. It has: %s", key, item, cmp.Or(strings.Join(list, ", "), "nothing"))
		}
		if _, err := Model(item).Choice(); key == reviewKey && err != nil { // such as two models without a comma
			return nil, fmt.Errorf("%q: %w", item, err)
		}
		if key == reviewKey && len(list) == 1 {
			return nil, fmt.Errorf("%s is the only reviewer. Use `pf config set %s auto` to let pf pick one, or none for no reviews", list[i], key)
		}
		return slices.Delete(list, i, i+1), nil
	})
}

const reviewKey = "models.review"

// place finds an item in a list, or gives -1.
func place(list []string, key, item string) int {
	return slices.IndexFunc(list, func(there string) bool {
		return there == item || key == reviewKey && Model(there).Same(Model(item))
	})
}

// edited changes a list with each item of value.
func edited(text string, now Config, key, value string, step func(list []string, item string) ([]string, error)) (string, error) {
	now = now.clone()
	v, err := find(&now, key)
	switch {
	case err != nil:
		return "", err
	case v.Kind() != reflect.Slice:
		return "", fmt.Errorf("%s has one value and is no list. Use pf config set", key)
	case !isList(v):
		return "", fmt.Errorf("%s has more than one part. Change it in the file", key)
	case len(items(value)) == 0:
		return "", errors.New("say which one")
	}
	var list []string
	for i := range v.Len() {
		list = append(list, v.Index(i).String())
	}
	for _, item := range items(value) {
		if list, err = step(list, item); err != nil {
			return "", err
		}
	}
	return change(text, key, func(v reflect.Value) error { setList(v, list); return nil })
}

// isList reports whether a setting is a list of plain texts.
func isList(v reflect.Value) bool {
	return v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.String
}

func setList(v reflect.Value, list []string) {
	v.Set(reflect.MakeSlice(v.Type(), len(list), len(list)))
	for i, item := range list {
		v.Index(i).SetString(item)
	}
}

// change gives the text of a settings file after set gave one setting its new value.
func change(text, key string, set func(reflect.Value) error) (string, error) {
	before, had, err := parse(Default(), []byte(text))
	if err != nil {
		return "", fmt.Errorf("fix the file first: %w", err)
	}
	v, err := find(&before, key)
	if err != nil {
		return "", err
	}
	if err := set(v); err != nil {
		return "", err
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
