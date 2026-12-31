package hook

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/setup"
)

// checkT3 blocks a call to one of T3 Code's tools that hands work to an agent of another profile. Such a call names one of
// T3's entries, in target or modelSelection. Without an entry, T3 takes that of the session.
func (g *guard) checkT3(e Event) string {
	if !g.cfg.Profiles || g.profile == config.DefaultProfile && len(g.added) == 0 {
		return ""
	}
	// T3's own server has more than one name, such as t3-code and t3_code_direct.
	if server, ok := strings.CutPrefix(e.Tool, "mcp__"); ok && !strings.HasPrefix(server, "t3-code") && !strings.HasPrefix(server, "t3_code") {
		return ""
	}
	calls := []map[string]any{e.Input}
	threads, _ := e.Input["threads"].([]any) // of create_threads
	for _, thread := range threads {
		call, _ := thread.(map[string]any)
		calls = append(calls, call)
	}
	for _, call := range calls {
		target, _ := call["target"].(map[string]any)
		model, _ := call["modelSelection"].(map[string]any)
		id, _ := target["providerInstanceId"].(string)
		if id == "" {
			id, _ = model["instanceId"].(string)
		}
		driver, _ := target["driverKind"].(string)
		if id == "" && driver == "" {
			continue
		}
		machine, _ := target["environmentId"].(string)
		if machine == "" {
			machine, _ = call["environmentId"].(string)
		}
		if why := g.entry(id, driver, machine); why != "" {
			return why
		}
	}
	return ""
}

// entry checks one choice of an agent in T3 Code, by the id of an entry or only by the name of the agent.
func (g *guard) entry(id, driver, machine string) string {
	entries, here := setup.T3Entries(g.home, g.added)
	var own []string
	for name, e := range entries {
		if e.Profile == g.profile && !e.Off {
			own = append(own, name)
		}
	}
	slices.Sort(own)
	advice := "T3 Code has no entry of this profile. Ask the user."
	if len(own) > 0 {
		advice = "Name one of your own profile: " + strings.Join(own, ", ") + "."
	}
	if id == "" { // T3 takes the first one that works, and that of the session if it is the same agent
		for _, e := range entries {
			if e.Driver == driver && !e.Off && e.Profile != g.profile && e.Profile != "" && setup.T3Driver(g.agent) != driver {
				return fmt.Sprintf("Blocked: this session is in the profile %s, and with only driverKind, T3 Code can take an agent of the profile %s, with its account. %s", g.profile, e.Profile, advice)
			}
		}
		return ""
	}
	e, known := entries[id]
	if !known || machine != "" && machine != here { // pf cannot see that one, but gives the same names on each machine
		e.Profile = config.DefaultProfile
		for _, name := range append([]string{g.profile}, g.added...) {
			if strings.HasSuffix(id, "_"+name) {
				e.Profile = name
			}
		}
	}
	if e.Profile == g.profile || e.Profile == "" {
		return ""
	}
	return fmt.Sprintf("Blocked: this session is in the profile %s, and %s in T3 Code is an agent of the profile %s, with its account. %s", g.profile, id, e.Profile, advice)
}
