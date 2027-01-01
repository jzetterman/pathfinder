package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Models says which model does each job that an agent hands to another agent.
type Models struct {
	Hard   Model     `toml:"hard"`   // difficult work, and a second opinion
	Review Reviewers `toml:"review"` // a review by agents that did not write the work
	Quick  Model     `toml:"quick"`  // clear, mechanical work
}

// Job is one setting in Models. Only a review can have more than one model, and then each of them does it.
type Job struct {
	Name   string
	Models []Model
}

// Jobs lists the jobs.
func (m Models) Jobs() []Job {
	return []Job{{"hard", []Model{m.Hard}}, {"review", m.Review}, {"quick", []Model{m.Quick}}}
}

// Reviewers are the models that review, each on its own. In the file they are one text with commas, since a pf that knows
// only one reviewer takes a real list for a broken file, and then drops the guard rules too. It reads both.
type Reviewers []Model

func (r *Reviewers) UnmarshalText(text []byte) error {
	*r = nil
	for _, item := range items(string(text)) {
		*r = append(*r, Model(item))
	}
	return nil
}

func (r Reviewers) String() string {
	var all []string
	for _, m := range r {
		all = append(all, string(m))
	}
	return strings.Join(all, ", ")
}

// check gives the reviewers that can count, and says what is wrong with the others.
func (r Reviewers) check() (good Reviewers, wrong []string) {
	for _, m := range r {
		_, err := m.Choice()
		switch {
		case err != nil:
			wrong = append(wrong, fmt.Sprintf("models.review is %q; %v", m, err))
		case m == NoModel && len(r) > 1:
			wrong = append(wrong, "models.review has none beside other models; use one or the other")
		case slices.ContainsFunc(good, func(g Model) bool { return g.Same(m) }):
			wrong = append(wrong, fmt.Sprintf("models.review has %s twice", m.name()))
		default:
			good = append(good, m)
		}
	}
	if len(r) == 0 {
		wrong = append(wrong, "models.review is empty; use auto to let pf pick, or none for no reviews")
	}
	if len(good) == 0 {
		good = Reviewers{Auto}
	}
	return good, wrong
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

// name is the model without its effort.
func (m Model) name() string {
	for word := range strings.FieldsSeq(string(m)) {
		return word
	}
	return ""
}

// Same reports whether two settings name the same model. They can differ in the effort.
func (m Model) Same(other Model) bool { return m.name() == other.name() }

// Choice takes the setting apart.
func (m Model) Choice() (c Choice, err error) {
	if m == Auto || m == NoModel {
		return c, nil
	}
	words := strings.Fields(string(m))
	if len(words) > 1 && (strings.Count(string(m), "/") > 1 || slices.Contains(words, Auto)) {
		return c, errors.New("write one harness and model, such as \"codex/sol high\". Only a review takes more, with a comma between two models")
	}
	bad := errors.New(`use auto, none, or a harness and a model, such as "codex/sol high"`)
	if len(words) == 0 || len(words) > 2 {
		return c, bad
	}
	harness, model, _ := strings.Cut(words[0], "/")
	if model != "" && !slices.Contains(ModelHarnesses, harness) {
		return c, fmt.Errorf("%w. The harnesses are: %s", bad, strings.Join(ModelHarnesses, ", "))
	}
	if model == "" || strings.Contains(model, "/") {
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
