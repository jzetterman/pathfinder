package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"golang.org/x/term"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/models"
	"github.com/jzetterman/pathfinder/internal/setup"
)

// skillLines says in a few words what each skill is for, in the order of the wizard.
var skillLines = []struct{ name, line string }{
	{"peer-review", "a second agent reviews the work"},
	{"babysit-pr", "follow a pull request until it can merge"},
	{"full-stop", "take a change to a finished pull request"},
	{"catch-up", "get back into an old thread"},
	{"unslop", "write like a person"},
	{"blast-radius", "what a change could break elsewhere"},
	{"correct", "make repeated mistakes impossible"},
	{"create-verification-skill", "drive your app as a user does"},
	{"context7", "current docs for a library; asks a service"},
	{"rails-patterns", "Rails 8 idioms"},
	{"active-record-patterns", "Rails models and queries"},
	{"rspec-tdd", "tests with RSpec"},
}

// rules are the switches on the page with the guard rules.
var rules = []struct {
	line string
	of   func(*config.Config) *bool
}{
	{"Block force-push: it can replace commits on the server", func(c *config.Config) *bool { return &c.Guard.ForcePush }},
	{"Block showing or copying a private key in ~/.ssh", func(c *config.Config) *bool { return &c.Guard.PrivateKeys }},
	{"Block changes to how commits are signed", func(c *config.Config) *bool { return &c.Guard.Signing }},
	{"Block branch switches in the main checkout", func(c *config.Config) *bool { return &c.Guard.Checkouts }},
	{"Block stock AI wording in commits and pull requests", func(c *config.Config) *bool { return &c.Guard.CommitText }},
	{"Run the repo's bin/check before an agent ends its turn", func(c *config.Config) *bool { return &c.Hooks.Check }},
	{"Update local main after a merge", func(c *config.Config) *bool { return &c.Hooks.SyncMain }},
}

// answers holds what a person chose in the wizard. It stays when they go back from the plan.
type answers struct {
	each      bool // choose each part, instead of going straight to the plan
	harnesses []string
	skills    []string
	rules     []int
	root      config.Root
	models    config.Models
}

func newAnswers(home string, cfg config.Config) *answers {
	a := &answers{skills: cfg.Skills.On(), root: cfg.Guard.Root, models: cfg.Models}
	for _, place := range setup.Places(home, cfg) {
		if place.Chosen {
			a.harnesses = append(a.harnesses, place.Name)
		}
	}
	for i, rule := range rules {
		if *rule.of(&cfg) {
			a.rules = append(a.rules, i)
		}
	}
	return a
}

// settings gives cfg with the answers in it. was is what the wizard started with. What a person left as
// it was keeps its form: "auto" does not turn into the harnesses that are here today.
func (a *answers) settings(cfg config.Config, was *answers) config.Config {
	if !a.each {
		return cfg
	}
	if !same(a.harnesses, was.harnesses) {
		cfg.Harnesses = slices.Clone(a.harnesses)
	}
	if !same(a.skills, was.skills) {
		cfg.Skills.Choose(a.skills)
	}
	for i, rule := range rules {
		*rule.of(&cfg) = slices.Contains(a.rules, i)
	}
	cfg.Guard.Root, cfg.Models = a.root, a.models
	return cfg
}

// same compares two lists without their order.
func same[T ~string](a, b []T) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

var errQuit = errors.New("the user left the wizard")

// ask shows the wizard, and puts what the person chose in a. cfg is what they start from.
func (c cli) ask(a *answers, cfg config.Config) error {
	places := setup.Places(c.home, cfg)
	var found []string
	harnesses := []huh.Option[string]{}
	for _, p := range places {
		label := p.Title + " (not on this machine)"
		if p.Found {
			label = p.Title
			found = append(found, p.Title)
		}
		harnesses = append(harnesses, huh.NewOption(label, p.Name))
	}
	here := "pf found no harness here."
	if len(found) > 0 {
		here = "pf found " + strings.Join(found, " and ") + "."
	}
	quick := "Recommended: go straight to the plan"
	if len(config.Diff(config.Default(), cfg)) > 0 {
		quick = "Keep your settings: go straight to the plan"
	}
	width := 0
	for _, s := range skillLines {
		width = max(width, len(s.name))
	}
	var skills []huh.Option[string]
	for _, s := range skillLines {
		skills = append(skills, huh.NewOption(c.fit(fmt.Sprintf("%-*s  %s", width, s.name, s.line)), s.name))
	}
	var switches []huh.Option[int]
	for i, rule := range rules {
		switches = append(switches, huh.NewOption(c.fit(rule.line), i))
	}
	first := huh.NewGroup(huh.NewSelect[bool]().
		Title("How do you want to set up pf?").
		Description(here+"\nNothing is written before you say yes to the plan.\n"+summary(cfg)).
		Options(huh.NewOption(quick, false), huh.NewOption("Choose each part: harnesses, skills, guard rules, models", true)).
		Value(&a.each))
	// Each list needs a height: without one, huh leaves out as many rows as the title and the description have.
	parts := []*huh.Group{
		huh.NewGroup(huh.NewMultiSelect[string]().
			Title("Harnesses").
			Description("Which coding agents should pf set up?").
			Options(harnesses...).Height(2 + len(harnesses)).Filterable(false).Value(&a.harnesses)),
		huh.NewGroup(huh.NewMultiSelect[string]().
			Title("Skills").
			Description("Instructions that your agents load when a task needs them.").
			Options(skills...).Height(2 + len(skills)).Filterable(false).Value(&a.skills)),
		huh.NewGroup(huh.NewMultiSelect[int]().
			Title("Guard rules").
			Description("These prevent accidents. They are not a security boundary.").
			Options(switches...).Height(2+len(switches)).Filterable(false).Value(&a.rules),
			huh.NewSelect[config.Root]().
				Title("Commands that take root, such as sudo").
				Options(huh.NewOption("allow", config.RootAllow), huh.NewOption("only pkexec, which asks you in a dialog", config.RootPkexec),
					huh.NewOption("block", config.RootBlock)).
				Value(&a.root)),
		huh.NewGroup(c.modelFields(a, cfg)...).
			Title("Models").
			Description("Which model does the work that one agent hands to another?\nWith auto, pf chooses. It follows new versions of a family."),
	}
	if plain() { // huh has no hidden pages there
		if err := c.show(first); err != nil || !a.each {
			return err
		}
		return c.show(parts...)
	}
	for _, g := range parts {
		g.WithHideFunc(func() bool { return !a.each })
	}
	return c.show(append([]*huh.Group{first}, parts...)...)
}

// modelFields asks for the model of each job. It offers the families that the harnesses here list.
func (c cli) modelFields(a *answers, cfg config.Config) (fields []huh.Field) {
	families := models.Preview(c.home, cfg).Choices()
	lines := map[string]string{"hard": "difficult work", "review": "a review by another agent", "quick": "simple, mechanical work"}
	for _, job := range a.models.Jobs() {
		options := []huh.Option[config.Model]{huh.NewOption("auto", config.Model(config.Auto))}
		for _, family := range families {
			options = append(options, huh.NewOption(family, config.Model(family)))
		}
		options = append(options, huh.NewOption("none: agents do it themselves", config.Model(config.NoModel)))
		if !slices.ContainsFunc(options, func(o huh.Option[config.Model]) bool { return o.Value == *job.Model }) {
			options = append(options, huh.NewOption(string(*job.Model), *job.Model))
		}
		fields = append(fields, huh.NewSelect[config.Model]().
			Title(fmt.Sprintf("%-7s%s", job.Name, lines[job.Name])).
			Options(options...).Inline(true).Value(job.Model))
	}
	return fields
}

// fit cuts a row to the width of the window. In a list with rows that wrap, the cursor can leave the page.
func (c cli) fit(row string) string {
	const around = 8 // the border, the cursor and the box
	if out, ok := c.out.(*os.File); ok && !plain() {
		if width, _, err := term.GetSize(int(out.Fd())); err == nil && width > around && len(row) > width-around {
			return strings.TrimRight(row[:width-around-1], " ") + "…"
		}
	}
	return row
}

// plain asks simple questions, one line at a time, for a screen reader.
func plain() bool { return os.Getenv("ACCESSIBLE") != "" }

// show runs the pages, and puts the answers where their fields point.
func (c cli) show(pages ...*huh.Group) (err error) {
	defer func() { // huh panics when the plain questions end after a wrong answer
		if plain() && recover() != nil {
			err = errQuit
		}
	}()
	keys := huh.NewDefaultKeyMap()
	back := key.NewBinding(key.WithKeys("esc", "shift+tab"), key.WithHelp("esc", "back"))
	next := key.NewBinding(key.WithKeys("enter", "tab"), key.WithHelp("enter", "next"))
	keys.Select.Prev, keys.MultiSelect.Prev = back, back
	keys.Select.Next, keys.MultiSelect.Next = next, next
	keys.Select.Submit, keys.MultiSelect.Submit = next, next
	keys.Select.Filter = key.NewBinding() // without a key, huh cannot turn it on again
	keys.MultiSelect.Toggle = key.NewBinding(key.WithKeys("space", "x"), key.WithHelp("space", "choose"))
	err = huh.NewForm(pages...).WithKeyMap(keys).WithTheme(huh.ThemeFunc(huh.ThemeBase16)).
		WithInput(c.in).WithOutput(c.out).WithAccessible(plain()).
		// A page that is too tall for the window makes the normal screen redraw without end.
		WithViewHook(func(v tea.View) tea.View { v.AltScreen = true; return v }).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return errQuit
	}
	return err
}

// summary says in a few lines what the settings do.
func summary(cfg config.Config) string {
	var on, off []string
	for _, s := range skillLines {
		if slices.Contains(cfg.Skills.On(), s.name) {
			on = append(on, s.name)
		} else {
			off = append(off, s.name)
		}
	}
	skills := fmt.Sprintf("%d of %d", len(on), len(skillLines))
	if len(off) > 0 && len(on) > 0 {
		skills += ", without " + strings.Join(off, ", ")
	}
	var guard []string
	for _, g := range []struct {
		on   bool
		what string
	}{{cfg.Guard.ForcePush, "blocks force-push"}, {cfg.Guard.PrivateKeys, "blocks showing private keys"}, {cfg.Hooks.Check, "runs bin/check"}} {
		if g.on {
			guard = append(guard, g.what)
		}
	}
	lines := []string{"", "Skills  " + skills}
	if cfg.Instructions.Enabled {
		lines = append(lines, "Rules   a short text in CLAUDE.md and AGENTS.md; your own text stays")
	}
	if len(guard) > 0 {
		lines = append(lines, "Guard   "+strings.Join(guard, ", "))
	}
	jobs := []string{}
	for _, job := range cfg.Models.Jobs() {
		jobs = append(jobs, job.Name+" "+string(*job.Model))
	}
	return strings.Join(append(lines, "Models  "+strings.Join(jobs, ", ")), "\n")
}
