package setup

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"unicode/utf8"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// The instructions are one block of text in the file that a harness reads at the start of every
// session. Two marked lines hold the block, and all outside them is the user's.

//go:embed instructions.md
var instructionsText string

var instructions = template.Must(template.New("instructions").Parse(instructionsText))

// block is the name of the part that holds the instructions.
const block = "instructions"

// OwnRules is the user's file with rules for every harness. They go into the block, after ours. Those of one profile
// come after them.
const OwnRules = "~/.config/pathfinder/AGENTS.md"

// ModelsFile tells agents which model to use for work that they hand to another agent.
func ModelsFile(cfg config.Config) string {
	if cfg.Profile != "" {
		return "~/.local/state/pathfinder/models/" + cfg.Profile + ".md"
	}
	return "~/.local/state/pathfinder/models.md"
}

// Instructions gives the block for these settings, with its marked lines.
func Instructions(home string, cfg config.Config) (string, error) {
	var rules []string
	for _, path := range ownRules(home, cfg) {
		own, _, _, err := edit.Read(path)
		if err == nil && !utf8.ValidString(own) {
			err = errors.New("it is not UTF-8 text")
		}
		own = emptyStart.ReplaceAllString(strings.TrimPrefix(unixLines(own), "\ufeff"), "") // an indent stays
		if err == nil && marks.MatchString(own) {
			err = errors.New("it has a line that starts with <!-- pathfinder:, which marks pf's own block")
		}
		if err != nil {
			return "", fmt.Errorf("pf cannot use your rules in %s: %w", strings.Replace(path, home+"/", "~/", 1), err)
		}
		if own = strings.TrimRight(own, " \t\n"); own != "" {
			rules = append(rules, own)
		}
	}
	about := struct {
		config.Instructions
		Root, Models, Own string
		Start, AskProject string // when to get a review, or the command that tells it for a project
		ForcePush         bool
	}{cfg.Instructions, string(cfg.Guard.Root), "", strings.Join(rules, "\n\n"), string(cfg.Reviews.Start), "", cfg.Guard.ForcePush}
	if slices.Contains(cfg.Models.Review, config.NoModel) { // nothing can review, so an agent does not start one
		about.Start = string(config.StartAsk)
	} else if len(cfg.Reviews.AskIn)+len(cfg.Reviews.AlwaysIn) > 0 {
		about.AskProject = Program + " config get --project " + config.StartKey
		if cfg.Profile != "" {
			about.AskProject += " --profile " + cfg.Profile
		}
	}
	if slices.ContainsFunc(cfg.Models.Jobs(), func(job config.Job) bool { return !slices.Contains(job.Models, config.NoModel) }) {
		about.Models = ModelsFile(cfg)
	}
	var b strings.Builder
	err := instructions.Execute(&b, about)
	return strings.TrimSpace(b.String()), err
}

// ownRules gives the user's files with rules for a profile: the shared one, and that of the profile.
func ownRules(home string, cfg config.Config) []string {
	return []string{filepath.Join(home, strings.TrimPrefix(OwnRules, "~/")), filepath.Join(config.ProfileFolder(home, cfg.Name()), "AGENTS.md")}
}

var emptyStart = regexp.MustCompile(`\A(?:[ \t]*\n)+`)

func unixLines(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

// marks finds the first and the last line of the block.
var marks = regexp.MustCompile(`(?m)^<!-- pathfinder:(begin|end)\b[^\r\n]*`)

// span gives the place of the block in a file's text. start is -1 when there is none.
func span(text string) (start, end int, err error) {
	at := marks.FindAllStringSubmatchIndex(text, -1)
	name := func(i int) string {
		if _, rest, closed := strings.Cut(text[at[i][0]:at[i][1]], "-->"); !closed || strings.TrimSpace(rest) != "" {
			return "" // a comment that goes on, or text of the user's after it
		}
		return text[at[i][2]:at[i][3]]
	}
	switch {
	case len(at) == 0:
		return -1, -1, nil
	case len(at) == 2 && name(0) == "begin" && name(1) == "end":
		return at[0][0], at[1][1], nil
	}
	return -1, -1, errors.New("its lines <!-- pathfinder:begin and <!-- pathfinder:end are not one pair, " +
		"so pf cannot tell which text is its own")
}

// blockHook gives a block the same form as a hook, so the notes and records can hold it.
func blockHook(text string) *Hook {
	group, _ := json.Marshal(unixLines(text)) // a string always encodes
	return &Hook{Group: group}
}

func findBlock(text string) []spot {
	start, end, err := span(text)
	if err != nil || start < 0 { // valid reports the error
		return nil
	}
	return []spot{{hook: blockHook(text[start:end])}}
}

// putBlock makes a file hold want as its block, at the end if there is none yet; nil takes it out.
func putBlock(text string, want *Hook) (string, error) {
	start, end, err := span(text)
	if err != nil {
		return "", err
	}
	line := "\n"
	if strings.Contains(text, "\r\n") {
		line = "\r\n"
	}
	if want != nil {
		var block string
		if err := json.Unmarshal(want.Group, &block); err != nil {
			return "", err
		}
		block = strings.ReplaceAll(block, "\n", line)
		if start >= 0 {
			return text[:start] + block + text[end:], nil
		}
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += line
		}
		if text != "" {
			text += line // always one, since a take out removes one
		}
		return text + block + line, nil
	}
	if start < 0 {
		return text, nil
	}
	before, after := text[:start], strings.TrimPrefix(text[end:], line)
	if (after == "" || strings.HasPrefix(after, line)) && strings.HasSuffix(before, line+line) {
		before = strings.TrimSuffix(before, line) // the empty line that came with the block
	}
	return before + after, nil
}
