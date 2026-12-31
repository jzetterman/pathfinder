package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// An agent finds its account in its folder, or in a variable of the shell. So to start one in a profile, every agent gets
// the folder of that profile, also those that the session starts later, and the variables with keys stay behind.

// accountVars are how the names of variables start with which an agent takes a key, another server or another folder.
var accountVars = []string{"ANTHROPIC_", "CLAUDE_", "CODEX_", "GROK_", "OPENAI_", "XAI_"}

// editorPort is how Claude Code finds the editor in whose terminal it runs.
const editorPort = "CLAUDE_CODE_SSE_PORT"

// t3Speaks are how the names of T3 Code's own variables start, such as CLAUDE_CODE_ENTRYPOINT. The shell can have some with
// the same start that are about the account, or choose a model.
var (
	t3Speaks = []string{"CLAUDE_CODE_", "CLAUDE_AGENT_", "CODEX_INTERNAL_"}
	secret   = regexp.MustCompile(`KEY|TOKEN|AUTH|SECRET|CREDENTIAL|URL|HEADER|USE_(BEDROCK|VERTEX|FOUNDRY)|MODEL`)
)

// Grok reads the files of these too. For each, a variable turns each of these off. See apart.go for what has none.
var (
	vendors = []string{"CLAUDE", "CODEX", "CURSOR"}
	reads   = []string{"AGENTS", "HOOKS", "MCPS", "RULES", "SESSIONS", "SKILLS"}
)

func hasPrefix(name string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}

// Environment gives the variables with which an agent starts in a profile, and the names of those that stay behind. env has
// those of the shell, and added the names of the added profiles. inT3 is for a start by T3 Code, which has something to say to
// the agent in variables of its own.
func Environment(home, profile string, added, env []string, inT3 bool) (clean, left []string) {
	var compat []string
	for _, vendor := range vendors {
		compat = append(compat, "GROK_"+vendor+"_")
	}
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		switch _, folder := byVariable(name); {
		case folder:
			// The user can keep the default folder in another place.
			if owner := Whose(home, name, value, added); profile != config.DefaultProfile || slices.Contains(added, owner) {
				continue
			}
		case name == editorPort, profile == config.DefaultProfile && hasPrefix(name, compat): // Setup counts on what Grok reads there
		case inT3 && hasPrefix(name, t3Speaks) && !secret.MatchString(name):
		case hasPrefix(name, accountVars):
			left = append(left, name)
			continue
		}
		clean = append(clean, entry)
	}
	if profile == config.DefaultProfile {
		return clean, left
	}
	for _, t := range tools {
		if t.folderVar != "" {
			clean = append(clean, t.folderVar+"="+called(t.name, profile).root(home))
		}
	}
	for _, prefix := range compat {
		for _, what := range reads {
			clean = append(clean, prefix+what+"_ENABLED=false")
		}
	}
	return clean, left
}

// byVariable gives the harness that finds its folder with this variable.
func byVariable(name string) (tool, bool) {
	i := slices.IndexFunc(tools, func(t tool) bool { return t.folderVar != "" && t.folderVar == name })
	if i < 0 {
		return tool{}, false
	}
	return tools[i], true
}

// ByProgram gives the harness that a command starts, by the name of its program.
func ByProgram(program string) (name, title, variable string, ok bool) {
	if program == "hermes-acp" || program == "hermes-agent" {
		program = "hermes"
	}
	for _, t := range tools {
		if t.program == program {
			return t.name, t.title, t.folderVar, true
		}
	}
	return "", "", "", false
}

// Whose gives the profile whose folder a harness's variable names with this value, or "" for any other folder. Without a
// value, the harness uses its default one. added are the added profiles.
func Whose(home, variable, value string, added []string) string {
	t, ok := byVariable(variable)
	if !ok {
		return ""
	}
	if rest, ok := strings.CutPrefix(value, "~/"); ok {
		value = filepath.Join(home, rest)
	}
	usual := filepath.Join(home, t.folder)
	if value == "" || sameFolder(value, usual) {
		return config.DefaultProfile
	}
	for _, name := range added {
		if sameFolder(value, usual+"-"+name) {
			return name
		}
	}
	return ""
}

// sameFolder compares two folders behind any links. Each can be missing.
func sameFolder(a, b string) bool {
	one, err := edit.Real(filepath.Clean(a))
	two, _ := edit.Real(filepath.Clean(b))
	return err == nil && one == two || sameFile(a, two)
}

// Guarded reports whether pf has set up a harness in a profile, so that it calls the hooks there.
func Guarded(home, harness, profile string) bool {
	notes, _, _ := loadNotes(home)
	return notes.guarded(harness, profile)
}

func (n Notes) guarded(harness, profile string) bool {
	for _, note := range n {
		if note.Harness == harness && note.Profile == profile && !note.Block && !note.Apart {
			return true
		}
	}
	return false
}

// Loose tells what keeps an added profile apart and is not in its files any more, since the user or an app took it out.
func Loose(home, name, profile string) (notes []string) {
	h := called(name, profile)
	for _, d := range docs([]harness{h}) {
		text, _, _, _ := edit.Read(d.path(home))
		switch {
		case d.block:
		case !d.apart && !slices.ContainsFunc(find(text, "guard"), func(s spot) bool { return s.hook.Event == hooks[0].event }):
			notes = append(notes, fmt.Sprintf("the guard is not in %s any more, so pf blocks nothing in this profile. To put it back: pf apply --overwrite %s/guard", d.path(home), h.id()))
		case d.apart && !slices.ContainsFunc(findApart(text), func(s spot) bool { return s.hook.same(apartHook()) }):
			notes = append(notes, fmt.Sprintf("%s is not true in %s, so Grok also loads the plugins of your default Claude Code. pf apply tells more", apartSetting, d.path(home)))
		}
	}
	return notes
}

// HomeProject reports whether an agent in this folder has the home folder as its project. It then takes a folder such as
// ~/.claude for that of the project, with the settings and the keys in it, and that one is the default profile's.
func HomeProject(home string) bool {
	here, err := os.Getwd()
	if err != nil || sameFile(here, home) {
		return err == nil
	}
	for { // a folder in a repo has the whole repo as its project
		if _, err := os.Lstat(filepath.Join(here, ".git")); err == nil {
			return sameFile(here, home)
		}
		up := filepath.Dir(here)
		if up == here {
			return false
		}
		here = up
	}
}
