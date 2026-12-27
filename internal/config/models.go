package config

import (
	"errors"
	"slices"
	"strings"
	"unicode"
)

// Models says which model does each job that an agent hands to another agent.
type Models struct {
	Hard   Model `toml:"hard"`   // difficult work, and a second opinion
	Review Model `toml:"review"` // a review by an agent that did not write the work
	Quick  Model `toml:"quick"`  // clear, mechanical work
}

// Job is one setting in Models.
type Job struct {
	Name  string
	Model *Model
}

// Jobs lists the jobs, to read or to change.
func (m *Models) Jobs() []Job {
	return []Job{{"hard", &m.Hard}, {"review", &m.Review}, {"quick", &m.Quick}}
}

// Model is a harness, a family or one model in it, and maybe an effort: "codex/sol high" is the
// newest Sol that Codex has, and "codex/gpt-6.1-sol" stays on that one. Auto leaves it to pf.
type Model string

// NoModel turns a job off.
const NoModel = "none"

// Choice is a Model taken apart. It is empty for Auto and NoModel.
type Choice struct {
	Harness string
	Family  string // the newest model of this family, or
	Pin     string // exactly this model
	Effort  string // "" for the model's own default
}

// Choice takes the setting apart.
func (m Model) Choice() (c Choice, err error) {
	if m == Auto || m == NoModel {
		return c, nil
	}
	words := strings.Fields(string(m))
	bad := errors.New(`use auto, none, or a harness and a model, such as "codex/sol high"`)
	if len(words) == 0 || len(words) > 2 {
		return c, bad
	}
	harness, model, _ := strings.Cut(words[0], "/")
	if harness == Auto || !slices.Contains(Harnesses, harness) || model == "" || strings.Contains(model, "/") {
		return c, bad
	}
	c.Harness = harness
	if strings.ContainsFunc(model, unicode.IsDigit) { // a version, so it is one model
		c.Pin = model
	} else {
		c.Family = strings.ToLower(model)
	}
	if len(words) == 2 {
		c.Effort = strings.ToLower(words[1])
	}
	return c, nil
}
