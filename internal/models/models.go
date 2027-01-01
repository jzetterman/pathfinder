// Package models picks the model for each job that an agent hands to another agent, and writes
// the picks down for the skills.
//
// The settings name a family. pf uses the newest model of it that the harness offers, and never
// moves to an older one because a list got shorter: signing out does that too.
package models

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/setup"
)

// Pick is the model for one job.
type Pick struct {
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"` // "" when the job has none; Note tells why
	Effort  string `json:"effort,omitempty"`
	Was     string `json:"was,omitempty"` // the model before this one
	Note    string `json:"note,omitempty"`
	For     string `json:"for,omitempty"`  // the setting of this one
	Copy    bool   `json:"copy,omitempty"` // another model of the job is the same one, so this one does nothing
}

const (
	turnedOff = "you turned it off"
	elsewhere = "only the default profile has Antigravity" // an added one leaves it out, and that is no news
)

// auto is what pf picks by itself: the first that works in a harness that pf sets up. A review
// goes to another maker's model than most work, if there is one.
var auto = map[string][]config.Model{
	"hard":   {"claude/opus high", "codex/sol high", "grok/grok high"},
	"review": {"codex/sol high", "claude/opus high", "grok/grok high"},
	"quick":  {"codex/luna", "claude/sonnet", "grok/grok low"},
}

// Report is the outcome of an Update.
type Report struct {
	Changed bool        // some job got another model, or a harness has a new family
	Stale   bool        // agents still read something else in setup.ModelsFile
	files   [][2]string // to save: a name and its text
	moves   []string
	fresh   []string        // the new families
	jobs    []string        // the keys of picks, in order: review, then review 2 for the second reviewer
	picks   map[string]Pick // of each model of a job
	lists   []*list
	guard   config.Guard
	profile string // "" is the default one
}

// memory is what pf keeps between two updates.
type memory struct {
	Jobs     map[string]Pick     `json:"jobs"`
	Families map[string][]string `json:"families"`              // of each harness, all that pf ever saw
	More     map[string]Pick     `json:"antigravity,omitempty"` // jobs of Antigravity, apart since pf 0.4.0 and older stop at it
}

// remember gives what pf keeps of these picks.
func remember(picks map[string]Pick, families map[string][]string) memory {
	m := memory{map[string]Pick{}, families, map[string]Pick{}}
	for key, pick := range picks {
		if pick.Harness == antigravity {
			m.More[key] = pick
		} else {
			m.Jobs[key] = pick
		}
	}
	return m
}

// all gives the picks of each job.
func (m memory) all() map[string]Pick {
	all := map[string]Pick{}
	maps.Copy(all, m.Jobs)
	maps.Copy(all, m.More)
	return all
}

func state(home, name string) string { return filepath.Join(home, ".local/state/pathfinder", name) }

// file gives the name of a profile's file with this ending. That of an added one is in a folder, see setup.ModelsFile.
func file(profile, ending string) string {
	if profile == "" {
		return "models" + ending
	}
	return filepath.Join("models", profile+ending)
}

// Picked reports whether pf picked the models of a profile before.
func Picked(home, profile string) bool {
	_, err := os.Stat(state(home, file(profile, ".json")))
	return err == nil
}

// Drop removes the picks of each added profile that is not in the list. The caller holds the lock.
func Drop(home string, profiles []string) {
	there, _ := os.ReadDir(state(home, "models"))
	for _, d := range there {
		name, ending, _ := strings.Cut(d.Name(), ".")
		if (ending == "md" || ending == "json") && !slices.Contains(profiles, name) {
			_ = edit.Remove(state(home, filepath.Join("models", d.Name()))) // the next run tries again
		}
	}
	_ = edit.Remove(state(home, "models")) // fails when something is in it
}

// set is the command that changes a setting of the profile.
func (r *Report) set() string {
	if r.profile == "" {
		return "pf config set"
	}
	return "pf config set --profile " + r.profile
}

// Update picks the model for each job, and saves the picks if they changed. The caller holds the lock.
func Update(home string, cfg config.Config) (*Report, error) {
	r := Preview(home, cfg)
	return r, r.Save(home)
}

// Save writes the picks of the report. The caller holds the lock.
func (r *Report) Save(home string) error {
	for _, file := range r.files {
		name, text := file[0], file[1]
		if now, err := os.ReadFile(state(home, name)); err == nil && string(now) == text {
			continue
		}
		if err := edit.Write(state(home, name), text); err != nil {
			return err
		}
	}
	return nil
}

// Choices gives a setting for each family that a harness here can run, with high effort if it has that.
func (r *Report) Choices() (all []string) {
	for _, l := range r.lists {
		if l.place.Name == antigravity && !l.place.Chosen {
			continue
		}
		for _, item := range l.families(r.guard) {
			family, _, _ := strings.Cut(item, " ")
			if strings.ContainsFunc(family, unicode.IsDigit) { // a setting would read it as one model
				continue
			}
			has := func(effort string) bool {
				return l.pick(config.Choice{Harness: l.place.Name, Family: family, Effort: effort}, Pick{}, r.guard).Model != ""
			}
			if choice := l.place.Name + "/" + family; has("high") {
				all = append(all, choice+" high")
			} else if has("") {
				all = append(all, choice)
			}
		}
	}
	return all
}

// Preview picks the models as Update would, and saves nothing.
func Preview(home string, cfg config.Config) *Report {
	r := &Report{picks: map[string]Pick{}, guard: cfg.Guard, profile: cfg.Profile}
	for _, place := range setup.Places(home, cfg) {
		if slices.Contains(config.ModelHarnesses, place.Name) {
			r.lists = append(r.lists, read(home, place))
		}
	}
	var old memory
	if data, err := os.ReadFile(state(home, file(r.profile, ".json"))); err == nil {
		_ = json.Unmarshal(data, &old) // a broken file only means that pf picks as if for the first time
	}
	before := old.all()
	for _, job := range cfg.Models.Jobs() {
		picks := r.job(job, before)
		for i, last := range lasts(job, picks, before) {
			pick := &picks[i]
			if last.Copy && last.Model != pick.Model { // it did nothing before
				last = Pick{}
			}
			if pick.Was = last.Was; last.Model != "" && last.Model != pick.Model {
				pick.Was = last.Model
			}
			known := last.Model == "" && (pick.Copy || had(job.Name, *pick, before)) // only the setting is new
			if pick.Model != last.Model && !known {
				r.moves = append(r.moves, r.move(job, i, *pick, last))
			}
			key := job.Name
			if i > 0 {
				key = fmt.Sprintf("%s %d", job.Name, i+1)
			}
			r.jobs, r.picks[key] = append(r.jobs, key), *pick
		}
	}
	seen := r.families(old.Families)
	r.Changed = len(r.moves)+len(r.fresh) > 0
	data, _ := json.MarshalIndent(remember(r.picks, seen), "", "  ") // plain text and lists always encode
	// The memory goes last. If the other write fails, the next update has the same news.
	r.files = [][2]string{{file(r.profile, ".md"), r.markdown()}, {file(r.profile, ".json"), string(data) + "\n"}}
	now, err := os.ReadFile(state(home, file(r.profile, ".md")))
	r.Stale = string(now) != r.markdown() && (err == nil || Picked(home, r.profile)) // for a first pick, there is Changed
	return r
}

// job picks each model of a job. old has all earlier picks.
func (r *Report) job(job config.Job, old map[string]Pick) (picks []Pick) {
	for _, setting := range job.Models {
		pick := r.one(job.Name, setting, old)
		pick.For = string(setting)
		picks = append(picks, pick)
	}
	for i := range picks {
		picks[i].Copy = isCopy(picks, i)
	}
	return picks
}

// lasts finds for each pick of a job what it was before. Models can have come, gone or changed places since.
func lasts(job config.Job, picks []Pick, old map[string]Pick) []Pick {
	var keys []string
	for key := range old {
		if name(key) == job.Name {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	out, done := make([]Pick, len(picks)), make([]bool, len(picks))
	for _, fits := range []func(i int, last Pick) bool{ // the surest sign first
		func(i int, last Pick) bool { return last.For != "" && word(last.For) == word(string(job.Models[i])) },
		func(i int, last Pick) bool { return last.Model != "" && last.Model == picks[i].Model },
		func(i int, last Pick) bool { return sameFamily(last, picks[i]) },
		func(i int, last Pick) bool { // one took the place of another that is gone
			return !picks[i].Copy && !last.Copy && !slices.ContainsFunc(picks, func(p Pick) bool { return p.Model == last.Model && p.Model != "" })
		},
	} {
		for i := range picks {
			at := slices.IndexFunc(keys, func(key string) bool { return fits(i, old[key]) })
			if !done[i] && at >= 0 {
				out[i], done[i] = old[keys[at]], true
				keys = slices.Delete(keys, at, at+1)
			}
		}
	}
	return out
}

// had reports whether a model did the job before.
func had(job string, pick Pick, old map[string]Pick) bool {
	for key, last := range old {
		if name(key) == job && last.Model != "" && last.Model == pick.Model && last.Harness == pick.Harness {
			return true
		}
	}
	return false
}

func sameFamily(a, b Pick) bool {
	one, _ := split(a.Model)
	two, _ := split(b.Model)
	return a.Model != "" && a.Harness == b.Harness && one == two
}

// newest gives the newest model of a family that the job had before, as any of its models. One that the user named with
// its version does not count, since that can be a mistake.
func newest(job string, choice config.Choice, old map[string]Pick) (best Pick) {
	var top []int
	for key, pick := range old {
		family, version := split(pick.Model)
		if named, _ := config.Model(pick.For).Choice(); named.Pin != "" {
			continue
		}
		if name(key) == job && pick.Harness == choice.Harness && family == choice.Family && slices.Compare(version, top) > 0 {
			best, top = pick, version
		}
	}
	return best
}

// name gives the job of a key in Report.picks.
func name(key string) string { return word(key) }

func word(text string) string {
	first, _, _ := strings.Cut(text, " ")
	return first
}

// isCopy reports whether another model of the job is the same one. The first one stays, but what pf picked by itself gives
// way to what the user chose.
func isCopy(picks []Pick, i int) bool {
	others := picks[:i]
	if picks[i].For == config.Auto {
		others = picks
	}
	return picks[i].Model != "" && slices.ContainsFunc(others, func(other Pick) bool {
		return other.For != config.Auto && other.Harness == picks[i].Harness && other.Model == picks[i].Model
	})
}

// move tells a person about the new model of a job, its number i, and how to go back if that still works.
func (r *Report) move(j config.Job, i int, p, last Pick) string {
	job := j.Name
	if p.Model == "" && len(j.Models) > 1 {
		return fmt.Sprintf("%s has no model for %s now: %s.", job, j.Models[i], p.Note)
	}
	if p.Model == "" {
		return fmt.Sprintf("%s has no model now: %s.", job, p.Note)
	}
	if p.Copy {
		return fmt.Sprintf("%s: %s now picks %s (was %s). Another reviewer uses it already, so it reviews once.", job, j.Models[i], p.Model, last.Model)
	}
	text := fmt.Sprintf("%s now uses %s", job, p.Model)
	if last.Model == "" {
		return text + "."
	}
	text += " (was " + last.Model + ")."
	l := r.list(last.Harness)
	if m := l.entry(last.Model); m == nil || l.bars(*m, last.Effort) != "" || r.guard.Banned(m.id) {
		return text
	}
	back := config.Reviewers(slices.Clone(j.Models)) // the command sets all of them
	back[i] = config.Model(strings.TrimSpace(last.Harness + "/" + last.Model + " " + last.Effort))
	if _, err := config.Set("", "models."+job, back.String()); err != nil { // such as one model twice
		return text
	}
	return fmt.Sprintf("%s To go back: %s models.%s \"%s\"", text, r.set(), job, back)
}

// families notes the families that are new since the last update, and gives all that pf ever saw. A
// new one is only news: its name does not tell whether it is better.
func (r *Report) families(old map[string][]string) map[string][]string {
	seen := map[string][]string{}
	uses := slices.ContainsFunc(slices.Collect(maps.Values(r.picks)), func(p Pick) bool { return p.Harness == antigravity })
	for _, l := range r.lists {
		name := l.place.Name
		before, known := old[name]
		seen[name] = slices.Clone(before)
		if l.err != nil {
			if !known {
				delete(seen, name) // the first list is no news
			}
			continue
		}
		allowed := l.families(r.guard)
		for _, item := range l.families(config.Guard{}) {
			family, _, _ := strings.Cut(item, " ")
			if slices.Contains(before, family) {
				continue
			}
			seen[name] = append(seen[name], family)
			job := "hard"
			if name == antigravity {
				if job = "review"; !uses { // it does nothing by itself, so its news is only for those who chose it
					continue
				}
			}
			if i := slices.IndexFunc(allowed, func(a string) bool { return strings.HasPrefix(a, family+" ") }); known && i >= 0 {
				r.fresh = append(r.fresh, fmt.Sprintf("%s has a new family, %s. To use it for a job: %s models.%s %s/%s",
					l.place.Title, allowed[i], r.set(), job, name, family))
			}
		}
	}
	return seen
}

// News tells what changed, in one line for each thing.
func (r *Report) News() string { return strings.Join(append(slices.Clone(r.moves), r.fresh...), "\n") }

// one picks for one model in the setting of a job.
func (r *Report) one(job string, setting config.Model, old map[string]Pick) Pick {
	if setting == config.NoModel {
		return Pick{Note: turnedOff}
	}
	if setting != config.Auto {
		choice, _ := setting.Choice() // the settings are checked already
		if choice.Harness == antigravity && r.profile != "" {
			return Pick{Harness: choice.Harness, Note: elsewhere}
		}
		return r.list(choice.Harness).pick(choice, newest(job, choice, old), r.guard)
	}
	var skipped []string
	harness := ""
	for _, model := range auto[job] {
		choice, _ := model.Choice()
		l := r.list(choice.Harness)
		if !l.place.Chosen {
			continue
		}
		pick := l.pick(choice, newest(job, choice, old), r.guard)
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
		return Pick{Note: "pf sets up no harness that it picks models for: Claude Code, Codex or Grok"}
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
	if c.Pin != "" {
		m := l.entry(c.Pin)
		pick := Pick{Harness: c.Harness, Model: c.Pin, Effort: c.Effort}
		switch {
		case guard.Banned(c.Pin):
			return none("your setting guard.banned-models bans %s", c.Pin)
		case l.err != nil: // nothing to check it against
		case m == nil:
			pick.Note = l.place.Title + " does not list it"
		case l.bars(*m, c.Effort) != "":
			return none("%s", l.bars(*m, c.Effort))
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
	keep(fmt.Sprintf("%s has no family %s. It has: %s", l.place.Title, c.Family, strings.Join(l.families(guard), ", ")),
		func(m model) bool { return m.family == c.Family && len(m.version) > 0 })
	keep(fmt.Sprintf("%s offers no %s any more", l.place.Title, c.Family), func(m model) bool { return !m.hidden && !m.gone })
	keep("your setting guard.banned-models bans "+c.Family, func(m model) bool { return !guard.Banned(m.id) })
	keep(l.place.Title+" is too old for it", func(m model) bool { return len(m.needs) == 0 || slices.Compare(l.version(), m.needs) >= 0 })
	newest := func() (best model) { // the first of the list, if two have one version
		for _, m := range left {
			if slices.Compare(m.version, best.version) > 0 {
				best = m
			}
		}
		return best
	}
	latest := newest()
	keep(fmt.Sprintf("%s lists no %s with the effort %s", l.place.Title, c.Family, c.Effort), func(m model) bool { return m.offers(c.Effort) })
	best := newest()
	if l.err != nil {
		if why = l.err.Error(); l.err == errNoList {
			why += fmt.Sprintf(". Open %s once, then run `pf models`", l.place.Title)
		}
	}

	pick := Pick{Harness: c.Harness, Effort: c.Effort}
	family, version := split(old.Model)
	same := old.Harness == c.Harness && family == c.Family && old.Model != ""
	listed := l.entry(old.Model)
	usable := same && !guard.Banned(old.Model) && (listed == nil || l.bars(*listed, c.Effort) == "")
	switch {
	case usable && (slices.Compare(version, best.version) > 0):
		pick.Model = old.Model
		if listed == nil {
			pick.Note = l.place.Title + " does not list it now, so pf keeps it"
			if l.err != nil {
				pick.Note = "pf keeps it: " + why
			}
		}
	case best.id == "":
		return none("%s", why)
	default:
		pick.Model = best.id
	}
	if pick.Model == best.id && latest.id != best.id {
		pick.Note = fmt.Sprintf("%s has no effort %s", latest.id, c.Effort)
	}
	return pick
}

// entry finds a model in the list, or gives nil.
func (l *list) entry(id string) *model {
	if i := slices.IndexFunc(l.models, func(m model) bool { return m.id == id }); i >= 0 {
		return &l.models[i]
	}
	return nil
}

// families names each family that the harness offers and the user does not ban, with its newest version.
func (l *list) families(guard config.Guard) (names []string) {
	newest := map[string][]int{}
	var order []string
	for _, m := range l.models {
		if m.hidden || m.gone || len(m.version) == 0 || guard.Banned(m.id) {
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

// unread names the harnesses that pf sets up and that have no list of models yet. It gives nothing as soon as some job
// has a model, or has none for another reason.
func (r *Report) unread() (titles []string) {
	for _, name := range r.jobs {
		if p := r.picks[name]; p.Note != elsewhere && (p.Model != "" || !strings.Contains(p.Note, errNoList.Error())) {
			return nil
		}
	}
	for _, l := range r.lists {
		if l.place.Chosen && l.err == errNoList {
			titles = append(titles, l.place.Title)
		}
	}
	return titles
}

// Lines gives a line for each job, and one for each new family.
func (r *Report) Lines() string {
	if titles := r.unread(); len(titles) > 0 {
		return fmt.Sprintf("none yet. First use %s once, since pf reads the models from there.\nThen run `pf models`, or let pf look when you start the next session.\n",
			strings.Join(titles, " or "))
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for i, key := range r.jobs {
		name, p := name(key), r.picks[key]
		if p.Copy {
			continue
		}
		one := !strings.Contains(key, " ") && (i+1 == len(r.jobs) || !strings.Contains(r.jobs[i+1], " "))
		var notes []string
		if p.Was != "" {
			notes = append(notes, "was "+p.Was)
		}
		if p.Note != "" {
			notes = append(notes, p.Note)
		}
		if p.Model == "" && !one {
			notes = append(notes, "your setting names "+p.For)
		}
		if p.Model == "" {
			fmt.Fprintf(w, "%s\tnone\t\t\t%s\n", name, strings.Join(notes, "; "))
		} else {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", name, p.Harness, p.Model, p.effort(), strings.Join(notes, "; "))
		}
	}
	w.Flush()
	for _, key := range r.jobs {
		if p := r.picks[key]; p.Copy {
			fmt.Fprintf(&b, "\n%s picks %s too, so it reviews once.\n", p.For, p.Model)
		}
	}
	lines := strings.Split(b.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	for _, line := range r.fresh {
		lines = append(lines, line, "")
	}
	return strings.Join(lines, "\n")
}

// another gives a model that could review too, or "". It is no family that reviews already.
func (r *Report) another() string {
	var choices []string
	for _, m := range auto["review"] {
		choices = append(choices, string(m))
	}
	all := r.Choices()
	for _, choice := range append(choices, all...) {
		c, _ := config.Model(choice).Choice()
		used := slices.ContainsFunc(r.jobs, func(key string) bool {
			family, _ := split(r.picks[key].Model)
			return name(key) == "review" && (r.picks[key].Note == turnedOff || r.picks[key].Harness == c.Harness && family == c.Family)
		})
		if r.list(c.Harness).place.Chosen && slices.Contains(all, choice) && !used {
			return choice
		}
	}
	return ""
}

// String is the whole report for a person.
func (r *Report) String() string {
	var b strings.Builder
	b.WriteString(r.Lines() + "\nFamilies that you can choose:\n")
	for _, l := range r.lists {
		if l.err != nil && l.place.Name == antigravity { // a job that names it has the reason
			continue
		}
		if l.err != nil {
			fmt.Fprintf(&b, "  %s: %v\n", l.place.Name, l.err)
			continue
		}
		fmt.Fprintf(&b, "  %s: %s (list of %s)\n", l.place.Name, strings.Join(l.families(r.guard), ", "), l.saved.Local().Format("2006-01-02 15:04"))
	}
	b.WriteString("\nTo change one: " + r.set() + " models.review \"claude/opus high\"\n")
	if more := r.another(); more != "" {
		b.WriteString("To add a reviewer: " + strings.Replace(r.set(), "set", "add", 1) + " models.review \"" + more + "\"\n")
	}
	return b.String()
}

// markdown is the text of setup.ModelsFile. pf can make it again at any time, so it is no part of a run.
func (r *Report) markdown() string {
	var b strings.Builder
	b.WriteString("# Models for work that you hand to another agent\n\n" +
		"`pf` writes this file. To change a job: `" + r.set() + " models.review \"claude/opus high\"`.\n\n" +
		"| Job | Harness | Model | Effort |\n|---|---|---|---|\n")
	var off strings.Builder
	count, told := map[string]int{}, map[string]bool{} // told: another model of the job, or its reason, is in the text
	for _, key := range r.jobs {
		p := r.picks[key]
		if p.Model != "" && !p.Copy {
			count[name(key)]++
		}
		told[name(key)] = told[name(key)] || p.Note != elsewhere
	}
	for _, key := range r.jobs {
		name, p := name(key), r.picks[key]
		switch {
		case p.Copy:
		case p.Model != "":
			fmt.Fprintf(&b, "| %s | %s | `%s` | %s |\n", name, p.Harness, p.Model, p.effort())
		case told[name] && p.Note == elsewhere:
		case count[name] > 0:
			fmt.Fprintf(&off, "\nOne model for %s is missing, %s: %s. Use the others, and tell the user.\n", name, p.For, p.Note)
		default:
			fmt.Fprintf(&off, "\nNo model for %s: %s. Do not hand that work to another agent.\n", name, p.Note)
			told[name] = true
		}
	}
	if count["review"] > 1 {
		fmt.Fprintf(&b, "\nEach of the %d models for review does every review, on its own.\n", count["review"])
	}
	return b.String() + off.String()
}
