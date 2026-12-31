package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/setup"
	"github.com/jzetterman/pathfinder/internal/wsl"
)

// signIn has the commands of the agents that are about the account, and not about a project.
var signIn = []string{"--help", "--version", "auth", "login", "logout", "setup-token"}

// codexServer is the command with which T3 Code starts one Codex for all its threads, in the folder where T3 itself
// runs. Each thread says later in which folder it works.
const codexServer = "app-server"

// launch does "pf claude [PROFILE] [ARGUMENTS]": it starts an agent in a profile, in place of pf. A first word that is a
// profile is always the profile. All others go to the agent as they are.
func (c cli) launch(harness string, args []string) error {
	shared, broken := config.Load(c.home)
	name := config.DefaultProfile
	if len(args) > 0 && config.ProfileName(args[0]) == nil || len(args) > 0 && args[0] == name {
		first := args[0]
		known := first == name || slices.Contains(shared.Profiles, first)
		switch _, err := os.Stat(c.place(harness, first).Folder); {
		case known:
			name, args = first, args[1:]
		case broken != nil: // it can be a profile, and the default one is another account
			return broken
		case err == nil: // the folder of a profile that is gone
			return fmt.Errorf("%w. If you mean the word as it is: pf %s default %s", noProfile(first, shared), harness, strings.Join(args, " "))
		}
	}
	if broken != nil {
		fmt.Fprintf(c.log, "pf: %v\n", broken)
	}
	return c.begin(harness, name, args, shared.Profiles, false)
}

// launchT3 starts an agent through one of the links that T3 Code has as its program. The name of the link has the profile.
func (c cli) launchT3(harness, profile string, args []string) error {
	shared, broken := config.Load(c.home)
	if !slices.Contains(shared.Profiles, profile) {
		return errors.Join(noProfile(profile, shared), broken)
	}
	return c.begin(harness, profile, args, shared.Profiles, true)
}

// begin starts an agent in the profile called name. added has the names of all added ones.
func (c cli) begin(harness, name string, args, added []string, inT3 bool) error {
	profile := ""
	if name != config.DefaultProfile {
		profile = name
	}
	place := c.place(harness, profile)
	if profile != "" && !setup.Guarded(c.home, harness, profile) {
		cfg, _ := config.LoadProfile(c.home, profile)
		if !slices.Contains(cfg.Harnesses, config.Auto) && !slices.Contains(cfg.Harnesses, harness) {
			return fmt.Errorf("the settings of the profile %s leave %s out. To add it: pf configure harnesses --profile %[1]s", profile, tool(place.Title))
		}
		return fmt.Errorf("pf has not set up %s in the profile %s yet. To do that: pf profile add %[2]s", tool(place.Title), profile)
	}
	asks := len(args) > 0 && slices.Contains(signIn, args[0])
	if profile != "" && !asks && setup.HomeProject(c.home) {
		if inT3 && (len(args) > 0 && args[0] == codexServer || setup.InT3(c.home)) { // no project yet
			if err := os.Chdir("/"); err != nil {
				return err
			}
			os.Setenv("PWD", "/")
		} else {
			return fmt.Errorf("the project here is your home folder, so %s would also use %s, the folder of the default profile. Go to another folder first", tool(place.Title), c.short(c.place(harness, "").Folder))
		}
	}
	path, err := wsl.LookPath(place.Program)
	if err != nil {
		return fmt.Errorf("%s is not on your PATH", place.Program)
	}
	env, left := setup.Environment(c.home, name, added, os.Environ(), inT3)
	if len(left) > 0 && c.terminal {
		fmt.Fprintf(c.log, "pf: these variables of your shell stay behind, since they can lead to another account: %s\n", strings.Join(left, ", "))
	}
	if profile != "" {
		for _, note := range setup.Loose(c.home, harness, profile) {
			fmt.Fprintf(c.log, "pf: %s\n", strings.ReplaceAll(note, c.home+"/", "~/"))
		}
	}
	return errors.Join(errors.New("pf could not start "+path), syscall.Exec(path, append([]string{place.Program}, args...), env))
}

// place gives a harness as it is in a profile; "" is the default one.
func (c cli) place(harness, profile string) (found setup.Place) {
	for _, place := range setup.Places(c.home, config.Config{Profile: profile}) {
		if place.Name == harness {
			found = place
		}
	}
	return found
}
