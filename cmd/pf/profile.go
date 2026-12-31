package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/setup"
)

// takeProfile takes "--profile NAME" out of the words of a command. The name is "" when it is not there.
func (c cli) takeProfile(args []string) (rest []string, name string, err error) {
	const option = "--profile"
	for i := 0; i < len(args); i++ {
		value, joined := strings.CutPrefix(args[i], option+"=")
		switch {
		case joined:
			name = value
		case args[i] == option && i+1 < len(args):
			i++
			name = args[i]
		case args[i] == option:
			return nil, "", errors.New("--profile needs the name of a profile")
		default:
			rest = append(rest, args[i])
			continue
		}
		shared, _ := config.Load(c.home) // the command itself reports a mistake in the file
		if name != config.DefaultProfile && !slices.Contains(shared.Profiles, name) {
			return nil, "", noProfile(name, shared)
		}
	}
	return rest, name, nil
}

func noProfile(name string, shared config.Config) error {
	return fmt.Errorf("there is no profile %q. The profiles are: %s. To make one: pf profile add NAME", name,
		strings.Join(append([]string{config.DefaultProfile}, shared.Profiles...), ", "))
}

// profile does "pf profile": it shows the profiles, or adds or removes one. A profile is a name in the settings, so adding
// one is an apply with that name in them, and removing one is an apply without it.
func (c cli) profile(args []string) error {
	what := strings.Join(args[:min(1, len(args))], "")
	if (what == "" || what == "list") && len(args) < 2 {
		return c.profiles()
	}
	if what != "add" && what != "remove" || len(args) < 2 {
		return errors.New("I do not know that command. Use pf profile list, pf profile add NAME or pf profile remove NAME")
	}
	name := args[1]
	if open, err := setup.Cut(c.home); err != nil || open != "" {
		if err == nil {
			err = errors.New(setup.Ways(open))
		}
		return err
	}
	shared, err := config.Load(c.home)
	if err != nil {
		return err
	}
	there := slices.Contains(shared.Profiles, name)
	run := request{command: setup.Apply, saves: true, profile: name}
	chosen, err := installOptions(args[2:], shared.Skills.Enabled, &run)
	switch {
	case err != nil:
		return err
	case what == "remove" && !there:
		return noProfile(name, shared)
	case what == "remove" && len(chosen) > 0:
		return errors.New("pf profile remove takes no settings")
	case what == "add" && config.ProfileName(name) != nil:
		return fmt.Errorf("a profile cannot have the name %q: %w", name, config.ProfileName(name))
	}

	file, err := c.saving("")
	if err != nil {
		return err
	}
	names := slices.DeleteFunc(slices.Clone(shared.Profiles), func(other string) bool { return other == name })
	if what == "add" {
		names = append(names, name)
	}
	if there != (what == "add") {
		if file.after, err = config.Set(file.before, "profiles", strings.Join(names, ",")); err != nil {
			return err
		}
	}
	run.files = []saving{file}
	if what == "remove" {
		cfg, _ := config.LoadProfile(c.home, name)
		run.then = c.stays(cfg)
		return c.do(run)
	}

	own, err := c.saving(name)
	if err != nil {
		return err
	}
	before, err := c.load(name, run.unsaved())
	if err != nil {
		return err
	}
	after, err := c.choose(&own, run.unsaved(), before, chosen)
	if err != nil {
		return err
	}
	run.files, run.must = append(run.files, own), true
	run.then = c.start(after)
	return c.do(run)
}

// profiles shows each profile and where its harnesses live.
func (c cli) profiles() error {
	all, broken := config.All(c.home, nil)
	for _, cfg := range all {
		fmt.Fprintln(c.out, cfg.Name())
		none := true
		for _, place := range setup.Places(c.home, cfg) {
			if place.Chosen {
				none = false
				fmt.Fprintf(c.out, "  %-11s  %s\n", tool(place.Title), c.short(place.Folder))
			}
		}
		if none {
			fmt.Fprintln(c.out, "  no harness")
		}
	}
	if len(all) == 1 {
		fmt.Fprintln(c.out, "\nFor a second account of Claude Code, Codex or Grok: pf profile add work")
	}
	return broken
}

// tool takes the profile out of a title.
func tool(title string) string {
	name, _, _ := strings.Cut(title, " (")
	return name
}

// start tells how to use a new profile.
func (c cli) start(cfg config.Config) string {
	var lines strings.Builder
	inT3 := false
	for _, place := range setup.Places(c.home, cfg) {
		if place.Chosen {
			inT3 = inT3 || setup.T3Driver(place.Name) != ""
			fmt.Fprintf(&lines, "  pf %s %s\n", place.Name, cfg.Profile)
		}
	}
	if lines.Len() == 0 {
		return ""
	}
	text := "To start an agent in this profile. It asks you to sign in the first time:\n" + lines.String()
	if inT3 && !cfg.T3 && setup.T3(c.home) {
		text += "To choose it in T3 Code too: pf configure --t3\n"
	}
	return text
}

// stays tells what is left of a profile that goes.
func (c cli) stays(cfg config.Config) string {
	var left []string
	for _, place := range setup.Places(c.home, cfg) {
		if _, err := os.Stat(place.Folder); err == nil {
			left = append(left, c.short(place.Folder))
		}
	}
	if _, err := os.Stat(config.ProfileFolder(c.home, cfg.Profile)); err == nil {
		left = append(left, c.short(config.ProfileFolder(c.home, cfg.Profile)))
	}
	if len(left) == 0 {
		return ""
	}
	return "pf leaves what is yours, such as your sign-in, sessions and settings. If you do not need them, you can delete:\n  " + strings.Join(left, "\n  ") + "\n"
}
