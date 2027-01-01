package setup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// T3 Code starts the harnesses with the user's own folders, so what pf adds there works in its threads too. Antigravity
// is the exception. It gets a folder of its own for each account in T3, to which T3 links the user's instructions, but
// no plugins, and not the shared folder with skills. So there pf adds its plugin once more, with the skills in it.

const (
	inT3          = " in T3 Code" // follows the name of a harness in the plan
	t3Antigravity = "providers/antigravity"
)

// t3Data is the folder in which T3 Code keeps its settings.
func t3Data(home string) string {
	dir := strings.TrimSpace(os.Getenv("T3CODE_HOME"))
	if rest, ok := strings.CutPrefix(dir, "~"); ok && (rest == "" || rest[0] == '/') {
		dir = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(home, ".t3")
	}
	return filepath.Join(dir, "userdata")
}

// T3Models is the file in which T3 Code keeps the models of Antigravity, which has no such list itself.
func T3Models(home string) string {
	return filepath.Join(filepath.Dir(t3Data(home)), "caches/antigravity.json")
}

// T3 reports whether T3 Code is on this machine.
func T3(home string) bool {
	info, err := os.Stat(t3Data(home))
	return err == nil && info.IsDir()
}

// t3Shelves gives the places for the plugin in T3's folders for Antigravity: those that are there, and the one that T3
// makes when Antigravity is turned on. skills go into the plugin.
func (h harness) t3Shelves(home string, skills []string) (all []shelf) {
	if h.name != "antigravity" || !T3(home) {
		return nil
	}
	first := sha256.Sum256([]byte(h.name))
	names := append(t3Accounts(home), hex.EncodeToString(first[:]))
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		all = append(all, shelf{[]string{filepath.Join(t3Data(home), t3Antigravity, name, "config/plugins")}, []string{extension}, true, skills})
	}
	return all
}

// t3Accounts gives the names of T3's folders for Antigravity that are there. Each is a hash of the account's id.
func t3Accounts(home string) (names []string) {
	there, _ := os.ReadDir(filepath.Join(t3Data(home), t3Antigravity))
	for _, account := range there {
		if id, err := hex.DecodeString(account.Name()); err == nil && len(id) == sha256.Size && account.IsDir() {
			names = append(names, account.Name())
		}
	}
	return names
}

// t3Skills gives the skills for the plugin there: those that pf has for the harness, and not one that the user
// changed, took out or has their own of.
func (p *planner) t3Skills(h harness, cfg config.Config) (names []string) {
	try := *p // it only looks
	try.only = ""
	for _, shelf := range h.shelves(p.home, skillsOn(p.home, cfg), p.common) {
		if slices.Contains(shelf.names, extension) {
			continue
		}
		try.skills, try.states = maps.Clone(p.skills), map[string]State{}
		f, _ := try.planSkills(h, shelf, cfg, grok{})
		for _, part := range f.Parts {
			if (part.State == Add || part.State == Update || part.State == Present) && !p.taken(shelf.dirs[1:], part.Name) {
				names = append(names, part.Name)
			}
		}
	}
	return names
}

// t3Hint has what the user should know about T3 Code when they want pf there.
func (h harness) t3Hint(home string) string {
	switch {
	case h.name != "antigravity" && h.name != "pi": // T3 starts out with the other ones, or cannot use them
		return ""
	case T3(home):
		return h.t3Off(home)
	case h.name == "antigravity":
		return "pf does not find T3 Code on this machine. Once it is here, run: pf apply"
	}
	return ""
}

// t3Off tells the user when T3 Code does not offer a harness, which is how it starts out with some.
func (h harness) t3Off(home string) string {
	if on, err := h.t3On(home); on || err != nil {
		return ""
	}
	return h.title + " is off in T3 Code. To use it there, turn it on in its settings, under Providers"
}

// t3On reports whether the harness is on in T3 Code's settings.
func (h harness) t3On(home string) (bool, error) {
	type entry struct {
		Driver  string
		Enabled *bool
	}
	var settings struct {
		ProviderInstances map[string]entry
		Providers         map[string]entry // from older versions
	}
	text, _, _, err := edit.Read(filepath.Join(t3Data(home), "settings.json"))
	if err == nil && text != "" {
		err = json.Unmarshal([]byte(text), &settings)
	}
	if err != nil {
		return false, err
	}
	on := func(e entry) bool { return e.Enabled != nil && *e.Enabled }
	if on(settings.Providers[h.name]) {
		return true, nil
	}
	for _, e := range settings.ProviderInstances {
		if e.Driver == h.name && on(e) {
			return true, nil
		}
	}
	return false, nil
}
