package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/models"
	"github.com/jzetterman/pathfinder/internal/setup"
)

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
	{"Update local main when a session starts", func(c *config.Config) *bool { return &c.Hooks.SyncOnStart }},
}

// t3 is the part about T3 Code. An install asks about it only where it does something.
const t3 = "t3"

// parts are what "pf configure" can change, one at a time.
var parts = []struct {
	name, title string
	now         func(c cli, a *answers) string // the choices so far, for the menu
	page        func(c cli, a *answers, cfg config.Config) *huh.Group
}{
	{"harnesses", "Harnesses", harnessesNow, harnessPage},
	{"skills", "Skills", func(_ cli, a *answers) string { return fmt.Sprintf("%d of %d", len(a.skills), len(setup.SkillLines)) }, skillPage},
	{"guard", "Guard rules", func(_ cli, a *answers) string {
		return fmt.Sprintf("%d of %d, root: %s", len(a.rules), len(rules), a.root)
	}, guardPage},
	{"instructions", "Agent instructions", instructionsNow, instructionPage},
	{"models", "Models", func(_ cli, a *answers) string { return modelsNow(a.models) }, modelPage},
	{t3, "T3 Code", func(_ cli, a *answers) string {
		if a.t3 {
			return "for Antigravity and added profiles"
		}
		return "nothing extra there"
	}, t3Page},
	{"profiles", "Profiles", func(_ cli, a *answers) string {
		return strings.Join(append([]string{config.DefaultProfile}, names(a.profiles)...), ", ")
	}, profilePage},
}

// ofAll reports whether a part is about all profiles together, so it is not a setting of one of them.
func ofAll(part string) bool { return part == t3 || part == "profiles" }

func partNames() (names []string) {
	for _, part := range parts {
		names = append(names, part.name)
	}
	return names
}

// answers holds what a person chose in the wizard. It stays when they go back from the plan.
type answers struct {
	each         bool   // choose each part, instead of going straight to the plan
	part         string // the part to change, in "pf configure"
	harnesses    []string
	skills       []string
	rules        []int
	root         config.Root
	instructions config.Instructions
	models       config.Models
	start        config.Start // of a review
	t3           bool
	profiles     string // the added ones, with commas between them
	one          bool   // these are the settings of one profile
}

func newAnswers(home string, cfg config.Config) *answers {
	a := &answers{skills: cfg.Skills.On(), root: cfg.Guard.Root, instructions: cfg.Instructions, models: cfg.Models, start: cfg.Reviews.Start, t3: cfg.T3, profiles: strings.Join(cfg.Profiles, ", ")}
	for _, place := range setup.Places(home, cfg) {
		if place.Chosen {
			a.harnesses = append(a.harnesses, place.Name)
		}
	}
	if slices.Contains(a.models.Review, config.NoModel) { // the page shows that as no box
		a.models.Review = nil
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
	cfg.T3 = a.t3
	if !a.each {
		return cfg
	}
	if !same(a.harnesses, was.harnesses) {
		cfg.Harnesses = slices.Clone(a.harnesses)
	}
	if a.profiles != was.profiles {
		cfg.Profiles = names(a.profiles)
	}
	if !same(a.skills, was.skills) {
		cfg.Skills.Choose(a.skills)
	}
	for i, rule := range rules {
		*rule.of(&cfg) = slices.Contains(a.rules, i)
	}
	cfg.Reviews.Start = a.start
	reviewers := cfg.Models.Review
	cfg.Guard.Root, cfg.Models, cfg.Instructions.Enabled = a.root, a.models, a.instructions.Enabled
	if cfg.Models.Review = a.models.Review; same(a.models.Review, was.models.Review) {
		cfg.Models.Review = reviewers // in the order of the user
	} else if len(a.models.Review) == 0 {
		cfg.Models.Review = config.Reviewers{config.NoModel}
	}
	about, is, old := &cfg.Instructions, a.instructions, was.instructions
	for _, line := range []struct {
		of       *string
		now, was string
	}{{&about.Name, is.Name, old.Name}, {&about.Timezone, is.Timezone, old.Timezone}, {&about.Style, is.Style, old.Style}} {
		field := textinput.New() // it shows a tab as a space, which is not a change that a person made
		if field.SetValue(line.was); line.now != line.was && line.now != field.Value() {
			*line.of = line.now
		}
	}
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

// ask shows the questions of an install, and puts what the person chose in a. cfg is what they start from.
func (c cli) ask(a *answers, cfg config.Config) error {
	var found []string
	for _, p := range setup.Places(c.home, cfg) {
		if p.Found {
			found = append(found, p.Title)
		}
	}
	here := "pf found no harness here."
	if len(found) > 0 {
		here = "pf found " + strings.Join(found, " and ") + "."
	}
	quick := "Recommended: go straight to the plan"
	if len(config.Diff(config.Default(), cfg)) > 0 {
		quick = "Keep your settings: go straight to the plan"
	}
	first := huh.NewGroup(huh.NewSelect[bool]().
		Title("How do you want to set up pf?").
		Description(here+"\nNothing is written before you say yes to the plan.\n"+summary(cfg)).
		Options(huh.NewOption(quick, false), huh.NewOption("Choose each part: harnesses, skills, guard rules, models", true)).
		Value(&a.each))
	var pages []*huh.Group
	for _, part := range parts {
		if part.name != "instructions" && !ofAll(part.name) { // a first install does without; "pf configure" has it
			pages = append(pages, part.page(c, a, cfg))
		}
	}
	last := t3Page(c, a, cfg)
	asks := func() bool {
		chosen := a.harnesses
		if !a.each { // they can have gone back from other choices
			chosen = newAnswers(c.home, cfg).harnesses
		}
		return setup.T3(c.home) && (slices.Contains(chosen, "antigravity") ||
			len(cfg.Profiles) > 0 && slices.ContainsFunc(chosen, func(harness string) bool { return setup.T3Driver(harness) != "" }))
	}
	defer func() {
		if !asks() { // an answer from before they went back
			a.t3 = cfg.T3
		}
	}()
	if plain() { // huh has no hidden pages there
		if err := c.show(first); err != nil {
			return err
		}
		if a.each {
			if err := c.show(pages...); err != nil {
				return err
			}
		}
		if !asks() {
			return nil
		}
		return c.show(last)
	}
	for _, g := range pages {
		g.WithHideFunc(func() bool { return !a.each })
	}
	last.WithHideFunc(func() bool { return !asks() })
	return c.show(append(append([]*huh.Group{first}, pages...), last)...)
}

// askPart shows one part of the settings. If none is given, a menu asks which one.
func (c cli) askPart(a *answers, cfg config.Config, given string) error {
	pages := []*huh.Group{}
	add := func(name string) {
		for _, part := range parts {
			if name == "" && !(a.one && ofAll(part.name)) || name == part.name {
				pages = append(pages, part.page(c, a, cfg).WithHideFunc(func() bool { return part.name != a.part }))
			}
		}
	}
	if given != "" {
		a.part = given
		add(given)
		return c.show(pages...)
	}
	menu := huh.NewSelect[string]().
		Title("What do you want to change?").
		Description("Nothing is written before you say yes to the plan.").
		Value(&a.part)
	var shown []huh.Option[string]
	rows := func() bool {
		var options []huh.Option[string]
		for _, part := range parts {
			if a.one && ofAll(part.name) {
				continue
			}
			options = append(options, huh.NewOption(c.fit(fmt.Sprintf("%-18s  %s", part.title, part.now(c, a))), part.name))
		}
		if !slices.Equal(options, shown) { // huh also asks after each key, and new options move the cursor
			shown = options
			menu.Options(options...)
		}
		return false
	}
	rows()
	first := huh.NewGroup(menu)
	if plain() {
		if err := c.show(first); err != nil {
			return err
		}
		add(a.part)
		return c.show(pages...)
	}
	add("")
	// huh asks this when a person goes back to the menu, so the rows show what they chose by then.
	first.WithHideFunc(rows)
	return c.show(append([]*huh.Group{first}, pages...)...)
}

// Each list on a page needs a height: without one, huh leaves out as many rows as the title and the description have.

func harnessPage(c cli, a *answers, cfg config.Config) *huh.Group {
	var options []huh.Option[string]
	for _, p := range setup.Places(c.home, cfg) {
		label := p.Title + " (not on this machine)"
		if p.Found {
			label = p.Title
		}
		options = append(options, huh.NewOption(label, p.Name))
	}
	return huh.NewGroup(huh.NewMultiSelect[string]().
		Title("Harnesses").
		Description("Which coding agents should pf set up?").
		Options(options...).Height(2 + len(options)).Filterable(false).Value(&a.harnesses))
}

func harnessesNow(c cli, a *answers) string {
	var titles []string
	for _, p := range setup.Places(c.home, config.Config{}) {
		if slices.Contains(a.harnesses, p.Name) {
			titles = append(titles, p.Title)
		}
	}
	return cmp.Or(strings.Join(titles, ", "), "none")
}

func skillPage(c cli, a *answers, _ config.Config) *huh.Group {
	width := 0
	for _, s := range setup.SkillLines {
		width = max(width, len(s.Name))
	}
	var options []huh.Option[string]
	for _, s := range setup.SkillLines {
		options = append(options, huh.NewOption(c.fit(fmt.Sprintf("%-*s  %s", width, s.Name, s.Line)), s.Name))
	}
	return huh.NewGroup(huh.NewMultiSelect[string]().
		Title("Skills").
		Description("Instructions that your agents load when a task needs them.\nYour own go in ~/.config/pathfinder/skills, and are always on.").
		Options(options...).Height(3 + len(options)).Filterable(false).Value(&a.skills))
}

func guardPage(c cli, a *answers, _ config.Config) *huh.Group {
	var options []huh.Option[int]
	for i, rule := range rules {
		options = append(options, huh.NewOption(c.fit(rule.line), i))
	}
	return huh.NewGroup(huh.NewMultiSelect[int]().
		Title("Guard rules").
		Description("These prevent accidents. They are not a security boundary.").
		Options(options...).Height(2+len(options)).Filterable(false).Value(&a.rules),
		huh.NewSelect[config.Root]().
			Title("Commands that take root, such as sudo").
			Options(huh.NewOption("allow", config.RootAllow), huh.NewOption("only pkexec, which asks you in a dialog", config.RootPkexec),
				huh.NewOption("block", config.RootBlock)).
			Value(&a.root))
}

func instructionPage(_ cli, a *answers, _ config.Config) *huh.Group {
	about := &a.instructions
	line := func(title string, value *string) huh.Field {
		if plain() && *value != "" { // huh does not show it there
			title += " (now " + *value + "; Enter keeps it)"
		}
		return huh.NewInput().Title(title).Value(value)
	}
	return huh.NewGroup(
		huh.NewSelect[bool]().
			Title("Add pf's text to what your agents read? ").
			Options(huh.NewOption("yes", true), huh.NewOption("no", false)).Inline(true).Value(&about.Enabled),
		line("Your name", &about.Name),
		line("Your timezone, such as Europe/Paris", &about.Timezone),
		line("How agents should write, in one line", &about.Style)).
		Title("Agent instructions").
		Description("To see the text: pf instructions. A line that you leave empty stays out.")
}

func instructionsNow(_ cli, a *answers) string {
	if !a.instructions.Enabled {
		return "off"
	}
	var set []string
	for _, line := range []string{a.instructions.Name, a.instructions.Timezone, a.instructions.Style} {
		if line = strings.TrimSpace(line); line != "" {
			set = append(set, line)
		}
	}
	return cmp.Or(strings.Join(set, ", "), "on, without your name or timezone")
}

func modelPage(c cli, a *answers, cfg config.Config) *huh.Group {
	return huh.NewGroup(c.modelFields(a, cfg)...).
		Title("Models").
		Description("Which model does the work that one agent hands to another?\nWith auto, pf chooses. It follows new versions of a family.")
}

func t3Page(_ cli, a *answers, _ config.Config) *huh.Group {
	return huh.NewGroup(huh.NewSelect[bool]().
		Title("Also set up T3 Code?").
		Description("T3 Code gives Antigravity a folder of its own, without your hooks and skills. With yes, pf adds its plugin\nthere too. If you add profiles, the Claude Code and the Codex of each one also get an entry in T3 Code.\nYour other agents need nothing more there.").
		Options(huh.NewOption("yes", true), huh.NewOption("no", false)).Value(&a.t3))
}

func profilePage(_ cli, a *answers, _ config.Config) *huh.Group {
	title := "Added profiles, with commas between them"
	if plain() && a.profiles != "" { // huh does not show it there
		title += " (now " + a.profiles + "; Enter keeps it)"
	}
	return huh.NewGroup(huh.NewInput().Title(title).Value(&a.profiles).Validate(func(text string) error {
		for _, name := range names(text) {
			if err := config.ProfileName(name); err != nil {
				return fmt.Errorf("%q: %w", name, err)
			}
		}
		return nil
	})).
		Title("Profiles").
		Description("A profile is a second account of Claude Code, Codex or Grok, with folders of its own.\nThe profile work, for one, uses ~/.claude-work. The profile default is always there. Empty means only that one.")
}

// names takes a list with commas apart.
func names(list string) (all config.Names) {
	for name := range strings.SplitSeq(list, ",") {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(all, name) {
			all = append(all, name)
		}
	}
	return all
}

// modelsNow gives the models of each job in one line.
func modelsNow(m config.Models) string {
	if len(m.Review) == 0 {
		m.Review = config.Reviewers{config.NoModel}
	}
	return fmt.Sprintf("hard %s, review %s, quick %s", m.Hard, strings.ReplaceAll(m.Review.String(), ", ", " and "), m.Quick)
}

// modelFields asks for the model of each job, and for all that review. It offers the families that the harnesses here list.
func (c cli) modelFields(a *answers, cfg config.Config) []huh.Field {
	families := models.Preview(c.home, cfg).Choices()
	// options has auto, the families and what is chosen now. That one takes the place of its family with another effort.
	options := func(now ...config.Model) []huh.Option[config.Model] {
		all := []config.Model{config.Auto}
		for _, family := range families {
			all = append(all, config.Model(family))
		}
		for _, m := range now {
			if i := slices.IndexFunc(all, m.Same); i >= 0 {
				all[i] = m
			} else if m != config.NoModel {
				all = append(all, m)
			}
		}
		return huh.NewOptions(all...)
	}
	one := func(title string, model *config.Model) huh.Field {
		return huh.NewSelect[config.Model]().Title(title).
			Options(append(options(*model), huh.NewOption("none: agents do it themselves", config.Model(config.NoModel)))...).
			Inline(true).Value(model)
	}
	reviewers := options(a.models.Review...)
	return []huh.Field{
		one("hard   difficult work", &a.models.Hard),
		one("quick  simple, mechanical work", &a.models.Quick),
		huh.NewMultiSelect[config.Model]().Title("review  by another agent. Each one that you check reviews; check none for no reviews").
			Options(reviewers...).Height(1 + len(reviewers)).Filterable(false).Value((*[]config.Model)(&a.models.Review)),
		huh.NewSelect[config.Start]().Title("After a substantial change").
			Options(huh.NewOption("the agent asks you if you want a review", config.StartAsk),
				huh.NewOption("the agent gets a review without asking", config.StartAlways)).
			Inline(true).Value(&a.start),
	}
}

// fit cuts a row to the width of the window. In a list with rows that wrap, the cursor can leave the page.
func (c cli) fit(row string) string {
	const around = 8 // the border, the cursor and the box
	if out, ok := c.out.(*os.File); ok && !plain() {
		if width, _, err := term.GetSize(int(out.Fd())); err == nil && width > around {
			return ansi.Truncate(row, width-around, "…")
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
	keys.Select.Prev, keys.MultiSelect.Prev, keys.Input.Prev = back, back, back
	keys.Select.Next, keys.MultiSelect.Next, keys.Input.Next = next, next, next
	keys.Select.Submit, keys.MultiSelect.Submit, keys.Input.Submit = next, next, next
	keys.Select.Filter = key.NewBinding() // without a key, huh cannot turn it on again
	keys.MultiSelect.Toggle = key.NewBinding(key.WithKeys("space", "x"), key.WithHelp("space", "choose"))
	theme := huh.ThemeBase16
	if plain() {
		theme = func(bool) *huh.Styles { return &huh.Styles{} } // no color codes
	}
	err = huh.NewForm(pages...).WithKeyMap(keys).WithTheme(huh.ThemeFunc(theme)).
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
	for _, s := range setup.SkillLines {
		if slices.Contains(cfg.Skills.On(), s.Name) {
			on = append(on, s.Name)
		} else {
			off = append(off, s.Name)
		}
	}
	skills := fmt.Sprintf("%d of %d", len(on), len(setup.SkillLines))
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
	return strings.Join(append(lines, "Models  "+modelsNow(cfg.Models)), "\n")
}
