package hook

import (
	"fmt"
	"os"
	"slices"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/setup"
	"github.com/jzetterman/pathfinder/internal/shell"
)

// standing gives the profile of a hook that does not name one. That is a hook of the default profile, but in the home folder
// Claude Code takes ~/.claude for the project's, so an agent of an added profile can call it too.
func (h *Hook) standing() string {
	for _, t := range config.ProfileHarnesses {
		if _, _, variable, _ := setup.ByProgram(t); t == h.agent && os.Getenv(variable) != "" {
			shared, _ := config.Load(h.home) // the caller reports a mistake in it
			if name := setup.Whose(h.home, variable, os.Getenv(variable), shared.Profiles); name != "" {
				return name
			}
		}
	}
	return config.DefaultProfile
}

var looks = []string{"--help", "--version", "-V", "-h", "-v"}

// checkProfile blocks a command that starts an agent of another profile, which has another account, or that changes the
// variables with which the agents find their folders.
func (g *guard) checkProfile(c shell.Command, s *space) string {
	added := g.profile != config.DefaultProfile
	if !g.cfg.Profiles || !added && len(g.added) == 0 {
		return ""
	}
	across := func(harness, name string) string {
		return fmt.Sprintf("Blocked: this session is in the profile %s, and this would run an agent of the profile %s, with its account. "+
			"Work with the agents of your own profile. If the user wants the other one, ask them to run: pf %s %s", g.profile, name, harness, name)
	}
	if c.Program == "pf" && len(c.Args) > 0 && slices.Contains(config.ProfileHarnesses, c.Args[0]) {
		name := config.DefaultProfile
		if len(c.Args) > 1 && (c.Args[1] == g.profile || slices.Contains(g.added, c.Args[1])) {
			name = c.Args[1]
		}
		if name != g.profile {
			return across(c.Args[0], name)
		}
		return ""
	}
	harness, title, variable, agent := setup.ByProgram(c.Program)
	agent = agent && !(len(c.Args) == 1 && slices.Contains(looks, c.Args[0]))
	set := false // the command itself says which folder the agent gets
	for _, v := range c.Vars {
		set = set || v.Name == variable
		for _, value := range s.expand(v.Value) {
			if value != "" {
				value = abs(value, s.pool[0])
			}
			if name := setup.Whose(g.home, v.Name, value, g.added); name != "" && name != g.profile {
				return fmt.Sprintf("Blocked: this session is in the profile %s, and this %s is the folder of the profile %s, with its account. Leave the variable as it is.",
					g.profile, v.Name, name)
			}
		}
	}
	if added {
		for _, name := range slices.Concat(c.Unset, unexported(c)) {
			if setup.Whose(g.home, name, "", nil) != "" {
				return fmt.Sprintf("Blocked: this session is in the profile %s. Without %s, an agent runs in the default one, with its account. Leave the variable as it is.", g.profile, name)
			}
		}
	}
	if !agent || set {
		return ""
	}
	name := config.DefaultProfile // that of Antigravity, which has no variable
	if variable != "" && !c.Cleared {
		name = setup.Whose(g.home, variable, os.Getenv(variable), g.added)
	}
	switch {
	case name == "" || name == g.profile:
		return ""
	case !slices.Contains(config.ProfileHarnesses, harness):
		return fmt.Sprintf("Blocked: this session is in the profile %s, and %s has only the default one, with its account. Use another agent.", g.profile, title)
	}
	return fmt.Sprintf("Blocked: this session is in the profile %s, and this would run %s in the profile %s, with its account. Run it as: pf %s %s", g.profile, title, name, harness, g.profile)
}
