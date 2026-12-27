package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jzetterman/pathfinder/internal/setup"
)

// model is one entry in a harness's list.
type model struct {
	id, family string
	version    []int
	efforts    []string
	hidden     bool  // the harness does not offer it to people
	gone       bool  // the harness marks it retired or disabled
	needs      []int // the oldest version of the harness that can run it
}

func (m model) offers(effort string) bool { return effort == "" || slices.Contains(m.efforts, effort) }

// list is what one harness offers.
type list struct {
	place  setup.Place
	models []model
	saved  time.Time
	err    error // why there is no list

	version func() []int // of the harness itself
}

// readers read the list that each harness keeps on disk. The harness refreshes it by itself, so pf
// never uses the network. The files are private to the harness and can change. pf then has no
// list, and keeps the models that it had.
var readers = map[string]func(folder string) ([]model, time.Time, error){"claude": readClaude, "codex": readCodex}

func read(home string, place setup.Place) *list {
	l := &list{place: place}
	l.models, l.saved, l.err = readers[place.Name](place.Folder)
	if l.err == nil && len(l.models) == 0 {
		l.err = errors.New("the list is empty")
	}
	var known []int
	l.version = func() []int {
		if known == nil {
			known = programVersion(home, place.Program)
		}
		return known
	}
	return l
}

func readClaude(folder string) (models []model, saved time.Time, err error) {
	files, _ := filepath.Glob(filepath.Join(folder, "cache/model-catalog/*.json"))
	err = errNoList
	for _, file := range files { // one for each account, and next to it one with only the names
		var f struct {
			FetchedAt int64
			Catalog   struct {
				Surface string
				Config  struct {
					Models []struct {
						ID       string
						Disabled any
						Section  string
						Needs    string `json:"min_claude_code_version"`
						Runtime  *struct {
							Efforts []string `json:"effort_levels"`
						}
					}
				}
			}
		}
		data, readErr := os.ReadFile(file)
		if readErr == nil {
			readErr = json.Unmarshal(data, &f)
		}
		if readErr != nil {
			if models == nil {
				err = unreadable(file, readErr)
			}
			continue
		}
		at := time.UnixMilli(f.FetchedAt)
		if f.Catalog.Surface != "cc" || !at.After(saved) {
			continue
		}
		var found []model
		for _, m := range f.Catalog.Config.Models {
			if m.Runtime == nil {
				continue
			}
			family, version := split(m.ID)
			gone := m.Disabled != nil && m.Disabled != false || m.Section == "deprecated"
			found = append(found, model{m.ID, family, version, m.Runtime.Efforts, false, gone, numbers(m.Needs)})
		}
		if len(found) > 0 {
			models, saved, err = found, at, nil
		}
	}
	return models, saved, err
}

func readCodex(folder string) (models []model, saved time.Time, err error) {
	var f struct {
		FetchedAt time.Time `json:"fetched_at"`
		Models    []struct {
			Slug       string
			Visibility string
			Needs      json.RawMessage           `json:"minimal_client_version"`
			Efforts    []struct{ Effort string } `json:"supported_reasoning_levels"`
			Upgrade    *struct {
				Retires time.Time `json:"retirement_at"`
			}
		}
	}
	path := filepath.Join(folder, "models_cache.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, saved, errNoList
	}
	if err == nil {
		err = json.Unmarshal(data, &f)
	}
	if err != nil {
		return nil, saved, unreadable(path, err)
	}
	for _, m := range f.Models {
		family, version := split(m.Slug)
		gone := m.Upgrade != nil && !m.Upgrade.Retires.IsZero() && m.Upgrade.Retires.Before(time.Now())
		entry := model{m.Slug, family, version, nil, m.Visibility != "list", gone, numbers(string(m.Needs))}
		for _, e := range m.Efforts {
			entry.efforts = append(entry.efforts, e.Effort)
		}
		models = append(models, entry)
	}
	return models, f.FetchedAt, nil
}

var errNoList = errors.New("there is no list of models yet")

func unreadable(path string, err error) error {
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) { // the JSON package's own words help nobody
		err = errors.New("pf does not know its format")
	}
	return fmt.Errorf("pf cannot read %s: %w", path, err)
}

var (
	number  = regexp.MustCompile(`\d+`)
	version = regexp.MustCompile(`^\d+(\.\d+)*$`)
)

// numbers gives the numbers in a version, without zeros at the end: 5.0 is 5.
func numbers(text string) (out []int) {
	for _, digits := range number.FindAllString(text, -1) {
		n, _ := strconv.Atoi(digits)
		out = append(out, n)
	}
	for len(out) > 0 && out[len(out)-1] == 0 {
		out = out[:len(out)-1]
	}
	return out
}

// split takes a model's name apart: gpt-6.2-sol and claude-sol-6-2-20261001 are version 6.2 of the
// family sol. The first word is the maker's. Every other word counts, so the family of
// gpt-6.2-sol-fast is sol-fast, and it is no upgrade of sol.
func split(id string) (family string, parts []int) {
	var words, digits []string
	dated := false
	for part := range strings.SplitSeq(strings.ToLower(id), "-") {
		switch {
		case !version.MatchString(part):
			words = append(words, part)
		case dated || len(part) >= 4 && !strings.Contains(part, "."): // 20261001, or 2026-10-01
			dated = true
		default:
			digits = append(digits, part)
		}
	}
	if len(words) > 1 {
		words = words[1:]
	}
	return strings.Join(words, "-"), numbers(strings.Join(digits, "."))
}

// programVersion asks a harness for its version. It gives nil when there is no answer.
func programVersion(home, program string) []int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "--version")
	cmd.Env = append(os.Environ(), "HOME="+home)
	cmd.WaitDelay = time.Second // the program can be a script whose child keeps the pipe open
	out, _ := cmd.Output()
	for word := range strings.FieldsSeq(string(out)) {
		if strings.Contains(word, ".") && version.MatchString(word) {
			return numbers(word)
		}
	}
	return nil
}
