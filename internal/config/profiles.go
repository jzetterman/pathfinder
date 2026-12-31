package config

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A profile is a second account of the same harnesses on one machine, with a folder of its own for each of them. The
// first one is called default, and uses the folder that the harness has by itself. Settings are shared, and a profile
// can have a file with what differs.

// DefaultProfile is the name of the profile that is always there.
const DefaultProfile = "default"

// ProfileHarnesses are those that can have more than one profile. Antigravity has no setting for another folder.
var ProfileHarnesses = []string{"claude", "codex", "grok"}

var profileName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ProfileName gives the reason why an added profile cannot have this name, or nil. The name is a part of the names of folders.
func ProfileName(name string) error {
	switch {
	case name == DefaultProfile:
		return errors.New("that profile is always there")
	case !profileName.MatchString(name) || len(name) > 40:
		return errors.New("use small letters, digits and single hyphens between them, 40 at most")
	}
	return nil
}

// Name gives the name of the profile that the settings are for.
func (c Config) Name() string {
	if c.Profile == "" {
		return DefaultProfile
	}
	return c.Profile
}

// ProfileFolder has the settings, rules and skills of one profile.
func ProfileFolder(home, name string) string {
	return filepath.Join(home, ".config/pathfinder/profiles", name)
}

// ProfilePath is the settings file of one profile. It has only what differs from the shared one.
func ProfilePath(home, name string) string {
	return filepath.Join(ProfileFolder(home, name), "config.toml")
}

// LoadProfile reads the settings of one profile: the shared ones, with its own over them.
func LoadProfile(home, name string) (Config, error) { return ReadProfile(home, name, nil) }

// ReadProfile is LoadProfile with files that are not saved yet, see All.
func ReadProfile(home, name string, unsaved map[string]string) (Config, error) {
	shared, err := load(Default(), "default", Path(home), unsaved)
	c, own := shared.with(home, name, unsaved)
	return c, errors.Join(err, own)
}

// All reads the settings of each profile, the default one first. unsaved has the text of files that are not saved yet,
// by their paths.
func All(home string, unsaved map[string]string) ([]Config, error) {
	shared, err := load(Default(), "default", Path(home), unsaved)
	all, errs := []Config{}, []error{err}
	for _, name := range append([]string{DefaultProfile}, shared.Profiles...) {
		c, err := shared.with(home, name, unsaved)
		all, errs = append(all, c), append(errs, err)
	}
	return all, errors.Join(errs...)
}

// with lays the file of a profile over the shared settings.
func (c Config) with(home, name string, unsaved map[string]string) (Config, error) {
	own, err := load(c, "shared", ProfilePath(home, name), unsaved)
	var wrong []string
	if own.T3 != c.T3 || !slices.Equal(own.Profiles, c.Profiles) {
		wrong = append(wrong, "t3 and profiles are not settings of one profile. Put them in "+Path(home))
		own.T3, own.Profiles = c.T3, c.Profiles
	}
	if name != DefaultProfile {
		own.Profile = name
		one := func(harness string) bool { return harness != Auto && !slices.Contains(ProfileHarnesses, harness) }
		if !slices.Equal(own.Harnesses, c.Harnesses) && slices.ContainsFunc(own.Harnesses, one) {
			wrong = append(wrong, "only "+strings.Join(ProfileHarnesses, ", ")+" can have more than one profile")
		}
		own.Harnesses = slices.DeleteFunc(slices.Clone(own.Harnesses), one)
	}
	if len(wrong) > 0 {
		err = errors.Join(err, errors.New(ProfilePath(home, name)+": "+strings.Join(wrong, "; ")))
	}
	return own, err
}
