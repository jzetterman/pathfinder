// Package models picks the model for each job that an agent hands to another agent, and writes
// the picks down for the skills.
//
// The settings name a family. pf uses the newest model of it that the harness offers, and never
// moves to an older one because a list got shorter: signing out does that too.
package models

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/setup"
)

// Pick is the model for one job.
type Pick struct {
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"` // "" when the job has none; Note tells why
	Effort  string `json:"effort,omitempty"`
	Was     string `json:"was,omitempty"` // the model before a newer one of the family came
	Note    string `json:"note,omitempty"`
}

// auto is what pf picks by itself: the first that works in a harness that pf sets up. A review
// goes to another maker's model than most work, if there is one.
var auto = map[string][]config.Model{
	"hard":   {"claude/opus high", "codex/sol high"},
	"review": {"codex/sol high", "claude/opus high"},
	"quick":  {"codex/luna", "claude/sonnet"},
}

// Report is the outcome of an Update.
type Report struct {
	Changed bool // some job got another model
	jobs    []string
	picks   map[string]Pick
	lists   []*list
}

func state(home, name string) string { return filepath.Join(home, ".local/state/pathfinder", name) }

// File is what the skills read. pf can make it again at any time, so it is no part of a run.
const File = "~/.local/state/pathfinder/models.md"

// Picked reports whether pf picked the models before.
func Picked(home string) bool {
	_, err := os.Stat(state(home, "models.json"))
	return err == nil
}

// Update picks the model for each job, and saves the picks if they changed. The caller holds the lock.
func Update(home string, cfg config.Config) (*Report, error) {
	r := &Report{picks: map[string]Pick{}}
	for _, place := range setup.Places(home, cfg) {
		r.lists = append(r.lists, read(home, place))
	}
	old := map[string]Pick{}
	if data, err := os.ReadFile(state(home, "models.json")); err == nil {
		_ = json.Unmarshal(data, &old) // a broken file only means that pf picks as if for the first time
	}
	for _, job := range cfg.Models.Jobs() {
		pick := r.job(job, old[job.Name], cfg.Guard)
		r.jobs, r.picks[job.Name] = append(r.jobs, job.Name), pick
		r.Changed = r.Changed || pick.Model != old[job.Name].Model
	}
	data, err := json.MarshalIndent(r.picks, "", "  ")
	if err != nil {
		return r, err
	}
	for name, text := range map[string]string{"models.md": r.markdown(), "models.json": string(data) + "\n"} {
		if now, err := os.ReadFile(state(home, name)); err == nil && string(now) == text {
			continue
		}
		if err := edit.Write(state(home, name), text); err != nil {
			return r, err
		}
	}
	return r, nil
}

// job picks for one job, by its setting.
func (r *Report) job(job config.Job, old Pick, guard config.Guard) Pick {
	if *job.Model == config.NoModel {
		return Pick{Note: "you turned it off"}
	}
	if *job.Model != config.Auto {
		choice, _ := job.Model.Choice() // the settings are checked already
		return r.list(choice.Harness).pick(choice, old, guard)
	}
	var skipped []string
	harness := ""
	for _, model := range auto[job.Name] {
		choice, _ := model.Choice()
		l := r.list(choice.Harness)
		if !l.place.Chosen {
			continue
		}
		pick := l.pick(choice, old, guard)
		if pick.Model != "" {
			if pick.Note != "" {
				skipped = append(skipped, pick.Note)
			}
			pick.Note = strings.Join(skipped, "; ")
			return pick
		}
		harness = l.place.Name
		skipped = append(skipped, fmt.Sprintf("not %s: %s", choice.Family, pick.Note))
	}
	if harness == "" {
		return Pick{Note: "pf sets up no harness that it could use"}
	}
	return Pick{Harness: harness, Note: strings.Join(skipped, "; ")}
}

func (r *Report) list(harness string) *list {
	return r.lists[slices.IndexFunc(r.lists, func(l *list) bool { return l.place.Name == harness })]
}

// pick finds the model for a choice. old is the job's last pick.
func (l *list) pick(c config.Choice, old Pick, guard config.Guard) Pick {
	none := func(format string, args ...any) Pick {
		return Pick{Harness: c.Harness, Note: fmt.Sprintf(format, args...)}
	}
	entry := func(id string) *model {
		if i := slices.IndexFunc(l.models, func(m model) bool { return m.id == id }); i >= 0 {
			return &l.models[i]
		}
		return nil
	}
	if c.Pin != "" {
		m := entry(c.Pin)
		pick := Pick{Harness: c.Harness, Model: c.Pin, Effort: c.Effort}
		switch {
		case guard.Banned(c.Pin):
			return none("your setting guard.banned-models bans %s", c.Pin)
		case l.err != nil: // nothing to check it against
		case m == nil:
			pick.Note = l.place.Title + " does not list it"
		case m.gone:
			return none("%s does not offer %s any more", l.place.Title, c.Pin)
		case !m.offers(c.Effort):
			return none("%s has no effort %s. It has: %s", c.Pin, c.Effort, strings.Join(m.efforts, ", "))
		}
		return pick
	}

	// Each test leaves some models out. The first that leaves none is the reason for no model.
	left, why := slices.Clone(l.models), ""
	keep := func(reason string, ok func(model) bool) {
		if left = slices.DeleteFunc(left, func(m model) bool { return !ok(m) }); len(left) == 0 && why == "" {
			why = reason
		}
	}
	keep(fmt.Sprintf("%s has no family %s. It has: %s", l.place.Title, c.Family, strings.Join(l.families(), ", ")),
		func(m model) bool { return m.family == c.Family && len(m.version) > 0 })
	keep(fmt.Sprintf("%s offers no %s any more", l.place.Title, c.Family), func(m model) bool { return !m.hidden && !m.gone })
	keep("your setting guard.banned-models bans "+c.Family, func(m model) bool { return !guard.Banned(m.id) })
	keep(l.place.Title+" is too old for it", l.runs)
	newest := func() (best model) { // the first of the list, if two have one version
		for _, m := range left {
			if slices.Compare(m.version, best.version) > 0 {
				best = m
			}
		}
		return best
	}
	latest := newest()
	keep("no "+c.Family+" has the effort "+c.Effort, func(m model) bool { return m.offers(c.Effort) })
	best := newest()
	if l.err != nil {
		if why = l.err.Error(); l.err == errNoList {
			why += fmt.Sprintf(". Open %s once, then run `pf models`", l.place.Title)
		}
	}

	pick := Pick{Harness: c.Harness, Effort: c.Effort}
	family, version := split(old.Model)
	same := old.Harness == c.Harness && family == c.Family && old.Model != ""
	usable := same && !guard.Banned(old.Model)
	if m := entry(old.Model); usable && m != nil {
		usable = !m.gone && l.runs(*m) && m.offers(c.Effort)
	}
	switch {
	case usable && (slices.Compare(version, best.version) > 0):
		pick.Model, pick.Was = old.Model, old.Was
		if entry(old.Model) == nil {
			pick.Note = l.place.Title + " does not list it now, so pf keeps it"
			if l.err != nil {
				pick.Note = "pf keeps it: " + why
			}
		}
	case best.id == "":
		return none("%s", why)
	default:
		pick.Model = best.id
		switch {
		case same && best.id != old.Model:
			pick.Was = old.Model
		case same:
			pick.Was = old.Was
		}
	}
	if best.id != "" && latest.id != best.id {
		pick.Note = fmt.Sprintf("%s has no effort %s", latest.id, c.Effort)
	}
	return pick
}

// runs reports whether the harness is new enough for a model.
func (l *list) runs(m model) bool {
	return len(m.needs) == 0 || slices.Compare(l.version(), m.needs) >= 0
}

// families names each family that the harness offers, with its newest version.
func (l *list) families() (names []string) {
	newest := map[string][]int{}
	var order []string
	for _, m := range l.models {
		if m.hidden || m.gone || len(m.version) == 0 {
			continue
		}
		if newest[m.family] == nil {
			order = append(order, m.family)
		}
		if slices.Compare(m.version, newest[m.family]) > 0 {
			newest[m.family] = m.version
		}
	}
	for _, family := range order {
		names = append(names, family+" "+strings.ReplaceAll(strings.Trim(fmt.Sprint(newest[family]), "[]"), " ", "."))
	}
	return names
}

func (p Pick) effort() string {
	if p.Effort == "" {
		return "default"
	}
	return p.Effort
}

// Lines gives a line for each job.
func (r *Report) Lines() string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, name := range r.jobs {
		p := r.picks[name]
		var notes []string
		if p.Was != "" {
			notes = append(notes, "was "+p.Was)
		}
		if p.Note != "" {
			notes = append(notes, p.Note)
		}
		if p.Model == "" {
			fmt.Fprintf(w, "%s\tnone\t\t\t%s\n", name, strings.Join(notes, "; "))
		} else {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", name, p.Harness, p.Model, p.effort(), strings.Join(notes, "; "))
		}
	}
	w.Flush()
	lines := strings.Split(b.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

// String is the whole report for a person.
func (r *Report) String() string {
	var b strings.Builder
	b.WriteString(r.Lines() + "\nFamilies that you can choose:\n")
	for _, l := range r.lists {
		if l.err != nil {
			fmt.Fprintf(&b, "  %s: %v\n", l.place.Name, l.err)
			continue
		}
		fmt.Fprintf(&b, "  %s: %s (list of %s)\n", l.place.Name, strings.Join(l.families(), ", "), l.saved.Local().Format("2006-01-02 15:04"))
	}
	b.WriteString("\nTo change one: pf config set models.review \"claude/opus high\"\n")
	return b.String()
}

// markdown is the text of File.
func (r *Report) markdown() string {
	var b strings.Builder
	b.WriteString("# Models for work that you hand to another agent\n\n" +
		"`pf` writes this file. To change a job: `pf config set models.review \"claude/opus high\"`.\n\n" +
		"| Job | Harness | Model | Effort |\n|---|---|---|---|\n")
	var off strings.Builder
	for _, name := range r.jobs {
		if p := r.picks[name]; p.Model != "" {
			fmt.Fprintf(&b, "| %s | %s | `%s` | %s |\n", name, p.Harness, p.Model, p.effort())
		} else {
			fmt.Fprintf(&off, "\nNo model for %s: %s. Do not hand that work to another agent.\n", name, p.Note)
		}
	}
	return b.String() + off.String()
}
