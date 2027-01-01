// Package config reads and changes the settings in ~/.config/pathfinder/config.toml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/pelletier/go-toml/v2"
)

// Root says what the guard does with a command that takes root.
type Root string

const (
	RootAllow  Root = "allow"  // let it run
	RootPkexec Root = "pkexec" // only through pkexec, which asks the user in a dialog
	RootBlock  Root = "block"  // never
)

// Deny is a rule of the user's own: a program that agents may not run.
type Deny struct {
	Program string `toml:"program"`
	Reason  string `toml:"reason"`
	Except  Names  `toml:"except"` // the harnesses that may run it
}

// Guard switches the rules that can block a tool call.
type Guard struct {
	ForcePush    bool   `toml:"force-push"`
	PrivateKeys  bool   `toml:"private-keys"`
	Paths        Names  `toml:"paths"` // more files and folders that agents may not open
	Root         Root   `toml:"root"`
	Signing      bool   `toml:"signing"`
	Checkouts    bool   `toml:"checkouts"`
	BannedModels Names  `toml:"banned-models"`
	CommitText   bool   `toml:"commit-text"`
	Profiles     bool   `toml:"profiles"` // no agent of another profile; it does something only when there are two
	Deny         []Deny `toml:"deny"`
}

// Banned reports whether a model is on the user's list. It compares whole parts of the
// name: "mini" matches gpt-5-mini and not gemini.
func (g Guard) Banned(model string) bool {
	parts := func(name string) string {
		return "-" + strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}), "-") + "-"
	}
	return slices.ContainsFunc(g.BannedModels, func(b string) bool {
		return parts(b) != "--" && strings.Contains(parts(model), parts(b))
	})
}

// Hooks switches the hooks that do work instead of blocking a call.
type Hooks struct {
	Check       bool `toml:"check"`         // bin/check and bin/check-file
	SyncMain    bool `toml:"sync-main"`     // update local main after a merge
	SyncOnStart bool `toml:"sync-on-start"` // update local main when a session starts
	Models      bool `toml:"models"`        // look for newer models when a session starts
}

// Instructions is about the text that pf adds to what agents read. An empty line of text is left out.
type Instructions struct {
	Enabled  bool   `toml:"enabled"`
	Name     string `toml:"name"`     // the user's
	Timezone string `toml:"timezone"` // the user's
	Style    string `toml:"style"`    // how agents should write, in one line
}

// Skills switches the skills that pf adds, by their names. New ones in a new version are on or off
// as Default says.
type Skills struct {
	Enabled                 bool `toml:"enabled"` // off means none of them
	BabysitPR               bool `toml:"babysit-pr"`
	BlastRadius             bool `toml:"blast-radius"`
	CatchUp                 bool `toml:"catch-up"`
	Correct                 bool `toml:"correct"`
	CreateVerificationSkill bool `toml:"create-verification-skill"`
	FullStop                bool `toml:"full-stop"`
	PeerReview              bool `toml:"peer-review"`
	Unslop                  bool `toml:"unslop"`
	Context7                bool `toml:"context7"` // sends questions to a service
	RailsPatterns           bool `toml:"rails-patterns"`
	ActiveRecordPatterns    bool `toml:"active-record-patterns"`
	RspecTDD                bool `toml:"rspec-tdd"`
}

// SkillNames gives the name of each skill.
func SkillNames() (names []string) {
	kind := reflect.TypeFor[Skills]()
	for i := range kind.NumField() {
		if name := kind.Field(i).Tag.Get("toml"); name != "enabled" {
			names = append(names, name)
		}
	}
	return names
}

// On gives the names of the skills to add.
func (s Skills) On() []string {
	c := Config{Skills: s}
	return slices.DeleteFunc(SkillNames(), func(name string) bool {
		value, _ := find(&c, "skills."+name)
		return !s.Enabled || !value.Bool()
	})
}

// Choose turns on the named skills and no others.
func (s *Skills) Choose(names []string) {
	c := Config{Skills: *s}
	c.Skills.Enabled = len(names) > 0
	for _, name := range SkillNames() {
		value, _ := find(&c, "skills."+name)
		value.SetBool(slices.Contains(names, name))
	}
	*s = c.Skills
}

// Config is the settings of one profile, or those that every profile shares.
type Config struct {
	Harnesses    Names        `toml:"harnesses"` // names from Harnesses
	Profiles     Names        `toml:"profiles"`  // the added ones; each has its own folder for a harness
	T3           bool         `toml:"t3"`        // also set up T3 Code: Antigravity's folder there, and an entry for each added profile
	Instructions Instructions `toml:"instructions"`
	Guard        Guard        `toml:"guard"`
	Hooks        Hooks        `toml:"hooks"`
	Skills       Skills       `toml:"skills"`
	Models       Models       `toml:"models"`
	Reviews      Reviews      `toml:"reviews"`

	Profile string `toml:"-"` // the added profile that these are for; "" is the default one
	Adopt   bool   `toml:"-"` // the user said that the profile can use a folder that was there before it
}

// Names is a list that can also be one name without the brackets. A plain list would make
// that an error, and the whole file would count as broken, guard rules too.
type Names []string

func (n *Names) UnmarshalText(text []byte) error {
	*n = Names{string(text)}
	return nil
}

// Auto stands for each harness that pf finds on this machine.
const Auto = "auto"

// Harnesses are the names that the setting harnesses can hold.
var Harnesses = []string{Auto, "antigravity", "claude", "codex", "grok", "hermes", "pi"}

// ModelHarnesses are those that can do a job in Models. Hermes and Pi reach one model through several providers, so a
// name such as "pi/opus" would not tell who gets the bill.
var ModelHarnesses = []string{"antigravity", "claude", "codex", "grok"}

// Default is what a machine with no settings file gets.
func Default() Config {
	return Config{
		Harnesses:    Names{Auto},
		Instructions: Instructions{Enabled: true},
		Guard:        Guard{ForcePush: true, PrivateKeys: true, Root: RootAllow, Profiles: true},
		Hooks:        Hooks{Check: true, Models: true},
		Skills: Skills{Enabled: true, BabysitPR: true, BlastRadius: true, CatchUp: true, Correct: true,
			CreateVerificationSkill: true, FullStop: true, PeerReview: true, Unslop: true},
		Models:  Models{Auto, Reviewers{Auto}, Auto},
		Reviews: Reviews{Start: StartAsk},
	}
}

// Path is the settings file of the user with this home folder. It counts for every profile.
func Path(home string) string { return filepath.Join(home, ".config/pathfinder/config.toml") }

// Load reads the settings that every profile shares. A missing file gives the defaults, and so does one that does
// not parse. The error says what is wrong and which rules apply, so the caller can go on
// and still show it.
func Load(home string) (Config, error) { return load(Default(), "default", Path(home), nil, "") }

// load lays the settings of one file over base. unsaved has the text of a file that is not saved yet, by its path. shared
// is the file for every profile, when this one is for one profile. Some settings go only there.
func load(base Config, rules, path string, unsaved map[string]string, shared string) (Config, error) {
	data, err := os.ReadFile(path)
	if text, ok := unsaved[path]; ok {
		data, err = []byte(text), nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return base, nil
	}
	var wrong []string
	c := base
	if err == nil {
		c, wrong, err = parse(base, data)
	}
	if shared != "" && err == nil {
		var there map[string]any
		_ = toml.Unmarshal(data, &there)
		_, one := there["t3"]
		_, two := there["profiles"]
		if one || two { // also with the same value, which would be another one after a change of the shared file
			wrong = append(wrong, "t3 and profiles are not settings of one profile. Put them in "+shared)
			c.T3, c.Profiles = base.T3, base.Profiles
		}
	}
	if err != nil {
		return base, fmt.Errorf("%s: %w. The %s rules apply until you fix it", path, err, rules)
	}
	if len(wrong) > 0 {
		return c, fmt.Errorf("%s: %s. The other settings apply", path, strings.Join(wrong, "; "))
	}
	return c, nil
}

// Parse reads settings from the text of a file, over the defaults.
func Parse(text string) (Config, error) {
	c, wrong, err := parse(Default(), []byte(text))
	if err == nil && len(wrong) > 0 {
		err = errors.New(strings.Join(wrong, "; "))
	}
	return c, err
}

// parse lays the text of a settings file over base. wrong names each setting that has no effect.
func parse(base Config, data []byte) (c Config, wrong []string, err error) {
	c = base.clone()
	var unknown *toml.StrictMissingError
	err = toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&c)
	if err != nil && !errors.As(err, &unknown) {
		return base, nil, err
	}
	if unknown != nil {
		for _, e := range unknown.Errors {
			wrong = append(wrong, "there is no setting "+strings.Join(e.Key(), "."))
		}
	}
	switch c.Guard.Root {
	case RootAllow, RootPkexec, RootBlock:
	default:
		wrong = append(wrong, fmt.Sprintf("guard.root is %q; use allow, pkexec or block", c.Guard.Root))
		c.Guard.Root = base.Guard.Root
	}
	for _, p := range c.Guard.Paths {
		if err := fullPath(p); err != nil {
			wrong = append(wrong, fmt.Sprintf("guard.paths has %q; %v", p, err))
		}
	}
	for _, d := range c.Guard.Deny {
		for _, name := range d.Except {
			if name == Auto || !slices.Contains(Harnesses, name) {
				wrong = append(wrong, fmt.Sprintf("guard.deny has except = %q; use %s", name, strings.Join(Harnesses[1:], ", ")))
			}
		}
	}
	about := &c.Instructions
	for key, line := range map[string]*string{"name": &about.Name, "timezone": &about.Timezone, "style": &about.Style} {
		if *line = strings.TrimSpace(*line); strings.ContainsAny(*line, "\r\n") {
			wrong = append(wrong, fmt.Sprintf("instructions.%s has more than one line", key))
			*line = ""
		}
	}
	for key, model := range map[string]*Model{"hard": &c.Models.Hard, "quick": &c.Models.Quick} {
		if _, err := model.Choice(); err != nil {
			wrong = append(wrong, fmt.Sprintf("models.%s is %q; %v", key, *model, err))
			*model = Auto
		}
	}
	reviewers, mistakes := c.Models.Review.check()
	c.Models.Review, wrong = reviewers, append(wrong, mistakes...)
	wrong = append(wrong, c.Reviews.check(base.Reviews.Start)...)
	c.Harnesses = slices.DeleteFunc(c.Harnesses, func(name string) bool {
		if slices.Contains(Harnesses, name) {
			return false
		}
		wrong = append(wrong, fmt.Sprintf("harnesses has %q; use %s", name, strings.Join(Harnesses, ", ")))
		return true
	})
	var names Names
	for _, name := range c.Profiles {
		if err := ProfileName(name); err != nil {
			wrong = append(wrong, fmt.Sprintf("profiles has %q; %v", name, err))
		} else if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	c.Profiles = names
	return c, wrong, nil
}

// clone gives a copy that shares no list with c, since a file that is laid over it writes in its lists.
func (c Config) clone() Config {
	c.Harnesses, c.Profiles = slices.Clone(c.Harnesses), slices.Clone(c.Profiles)
	c.Guard.Paths, c.Guard.BannedModels, c.Guard.Deny = slices.Clone(c.Guard.Paths), slices.Clone(c.Guard.BannedModels), slices.Clone(c.Guard.Deny)
	c.Models.Review = slices.Clone(c.Models.Review)
	c.Reviews.AskIn, c.Reviews.AlwaysIn = slices.Clone(c.Reviews.AskIn), slices.Clone(c.Reviews.AlwaysIn)
	return c
}
