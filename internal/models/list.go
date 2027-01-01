package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jzetterman/pathfinder/internal/setup"
	"github.com/jzetterman/pathfinder/internal/wsl"
)

// model is one entry in a harness's list.
type model struct {
	id, family string
	version    []int
	efforts    []string // nil when the list does not tell
	hidden     bool     // the harness does not offer it to people
	gone       bool     // the harness marks it retired or disabled
	needs      []int    // the oldest version of the harness that can run it
}

func (m model) offers(effort string) bool { return effort == "" || slices.Contains(m.efforts, effort) }

// bars tells why the harness cannot run a model, or "". What pf does not know bars nothing: a
// job must not lose its model because a list changed its form.
func (l *list) bars(m model, effort string) string {
	switch {
	case m.gone:
		return fmt.Sprintf("%s does not offer %s any more", l.place.Title, m.id)
	case len(m.needs) > 0 && l.version() != nil && slices.Compare(l.version(), m.needs) < 0:
		return fmt.Sprintf("%s is too old for %s", l.place.Title, m.id)
	case m.efforts != nil && !m.offers(effort):
		return fmt.Sprintf("%s has no effort %s. It has: %s", m.id, effort, strings.Join(m.efforts, ", "))
	}
	return ""
}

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
var readers = map[string]func(folder string) ([]model, time.Time, error){"antigravity": readAntigravity, "claude": readClaude,
	"codex": readCodex, "grok": readGrok}

func read(home string, place setup.Place) *list {
	l := &list{place: place}
	folder := place.Folder
	if place.Name == antigravity {
		folder = setup.T3Models(home)
	}
	l.models, l.saved, l.err = readers[place.Name](folder)
	if l.err == nil && len(l.models) == 0 {
		l.err = errors.New("the list is empty")
		if place.Name == antigravity {
			l.err = errors.New("there is no list of models yet. To get one, turn Antigravity on in T3 Code, under Providers")
		}
	}
	l.version = sync.OnceValue(func() []int { return programVersion(home, place.Program) })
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
		found, full := []model{}, len(f.Catalog.Config.Models) == 0
		for _, m := range f.Catalog.Config.Models {
			var efforts []string
			if m.Runtime != nil {
				efforts, full = m.Runtime.Efforts, true
			}
			family, version := split(m.ID)
			gone := m.Disabled != nil && m.Disabled != false || m.Section == "deprecated"
			found = append(found, model{m.ID, family, version, efforts, false, gone, numbers(m.Needs)})
		}
		if full {
			models, saved, err = found, at, nil
		}
	}
	return models, saved, err
}

const antigravity = "antigravity"

var errNoT3 = errors.New("pf reads the models of Antigravity from T3 Code, and there is no list yet. Without T3 Code, name one model with its version, such as \"antigravity/gemini-4-neon high\"")

// readAntigravity reads the list that T3 Code keeps.
func readAntigravity(path string) (models []model, saved time.Time, err error) {
	var f struct {
		CheckedAt time.Time
		Models    []struct {
			Slug         string
			Capabilities struct {
				Options []struct {
					ID      string
					Options []struct{ ID string }
				} `json:"optionDescriptors"`
			}
		}
	}
	if err := readFile(path, &f); err != nil {
		if err == errNoList {
			err = errNoT3
		}
		return nil, saved, err
	}
	for _, m := range f.Models {
		family, version := split(m.Slug)
		var efforts []string
		for _, option := range m.Capabilities.Options {
			if option.ID == "thought_level" {
				for _, level := range option.Options {
					efforts = append(efforts, level.ID)
				}
			}
		}
		if slices.Contains(efforts, "") { // it calls them something else now
			efforts = nil
		}
		models = append(models, model{id: m.Slug, family: family, version: version, efforts: efforts})
	}
	return models, f.CheckedAt, nil
}

// readCache reads the one file in which a harness keeps its list.
func readCache(folder string, into any) error {
	return readFile(filepath.Join(folder, "models_cache.json"), into)
}

func readFile(path string, into any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return errNoList
	}
	if err == nil {
		err = json.Unmarshal(data, into)
	}
	if err != nil {
		return unreadable(path, err)
	}
	return nil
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
	if err := readCache(folder, &f); err != nil {
		return nil, saved, err
	}
	for _, m := range f.Models {
		family, version := split(m.Slug)
		gone := m.Upgrade != nil && !m.Upgrade.Retires.IsZero() && m.Upgrade.Retires.Before(time.Now())
		var efforts []string
		if m.Efforts != nil {
			efforts = []string{}
		}
		for _, e := range m.Efforts {
			efforts = append(efforts, e.Effort)
		}
		if slices.Contains(efforts, "") { // it calls them something else now
			efforts = nil
		}
		models = append(models, model{m.Slug, family, version, efforts, m.Visibility != "list", gone, numbers(string(m.Needs))})
	}
	return models, f.FetchedAt, nil
}

func readGrok(folder string) (models []model, saved time.Time, err error) {
	var f struct {
		FetchedAt time.Time `json:"fetched_at"`
		Models    map[string]struct {
			Info struct {
				Hidden  bool
				Effort  *bool                    `json:"supports_reasoning_effort"`
				Efforts []struct{ Value string } `json:"reasoning_efforts"`
			}
		}
	}
	if err := readCache(folder, &f); err != nil {
		return nil, saved, err
	}
	for _, id := range slices.Sorted(maps.Keys(f.Models)) {
		info := f.Models[id].Info
		family, version := split(id)
		var efforts []string
		if info.Effort != nil && !*info.Effort {
			efforts = []string{}
		}
		for _, e := range info.Efforts {
			efforts = append(efforts, e.Value)
		}
		if slices.Contains(efforts, "") { // it calls them something else now
			efforts = nil
		}
		models = append(models, model{id: id, family: family, version: version, efforts: efforts, hidden: info.Hidden})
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
	program = regexp.MustCompile(`\d+(\.\d+)+`) // 3.10.0, also in v3.10.0-beta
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
func programVersion(home, name string) []int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second) // a session waits for it
	defer cancel()
	path, err := wsl.LookPath(name)
	if err != nil {
		return nil
	}
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = append(os.Environ(), "HOME="+home)
	cmd.WaitDelay = 100 * time.Millisecond // the program can be a script whose child keeps the pipe open
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return numbers(program.FindString(string(out)))
}
