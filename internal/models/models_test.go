package models

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/wsl"
)

// machine has both harnesses, and lists that a test can change.
type machine struct {
	*testing.T
	home string
	cfg  config.Config
}

func newMachine(t *testing.T) *machine {
	home := t.TempDir()
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GROK_HOME", "PI_CODING_AGENT_DIR", "HERMES_HOME", "GROK_CLAUDE_HOOKS_ENABLED", "GROK_CLAUDE_AGENTS_ENABLED",
		"GROK_CLAUDE_SKILLS_ENABLED", "T3CODE_HOME"} {
		t.Setenv(name, "")
	}
	t.Setenv("PATH", home+"/bin")
	m := &machine{t, home, config.Default()}
	m.claude("claude-opus-5-6", "claude-opus-5-5", "claude-sonnet-5-6", "claude-haiku-4-5-20251001 -")
	m.codex("gpt-6.2-sol", "gpt-6.10-sol-fast", "gpt-6-luna low")
	return m
}

func (m *machine) write(path, text string) {
	m.Helper()
	path = filepath.Join(m.home, path)
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		m.Fatal(err)
	}
}

// each entry is "id EFFORTS KEY=VALUE": the efforts with commas, or - for none; the default is low,high.
func entries(list []string, build func(id string, efforts []string, extra map[string]any) map[string]any) string {
	out := []any{}
	for _, item := range list {
		words, efforts, extra := strings.Fields(item), []string{"low", "high"}, map[string]any{}
		for _, word := range words[1:] {
			if key, value, ok := strings.Cut(word, "="); ok {
				extra[key] = value
				if value == "true" {
					extra[key] = true
				}
			} else if efforts = strings.Split(word, ","); word == "-" {
				efforts = nil
			}
		}
		out = append(out, build(words[0], efforts, extra))
	}
	data, _ := json.Marshal(out)
	return string(data)
}

func (m *machine) claude(list ...string) {
	full := entries(list, func(id string, efforts []string, extra map[string]any) map[string]any {
		if extra["id"] = id; extra["bare"] == nil {
			extra["runtime"] = map[string]any{"effort_levels": efforts}
		}
		return extra
	})
	names := entries(list, func(id string, _ []string, _ map[string]any) map[string]any { return map[string]any{"id": id} })
	const file = `{"fetchedAt": %d, "catalog": {"surface": "%s", "config": {"models": %s}}}`
	m.write(".claude/cache/model-catalog/a-cc.badges.json", fmt.Sprintf(file, 2000, "cc", names))
	m.write(".claude/cache/model-catalog/a-cc.json", fmt.Sprintf(file, 2000, "cc", full))
	m.write(".claude/cache/model-catalog/b-cc.json", fmt.Sprintf(file, 1000, "cc", `[{"id": "claude-opus-9", "runtime": {}}]`))
	m.write(".claude/cache/model-catalog/c.json", fmt.Sprintf(file, 3000, "web", `[{"id": "claude-opus-9", "runtime": {}}]`))
}

func (m *machine) codex(list ...string) {
	m.write(".codex/models_cache.json", `{"fetched_at": "2026-01-02T03:04:05.678Z", "models": `+
		entries(list, func(id string, efforts []string, extra map[string]any) map[string]any {
			levels := []any{}
			for _, e := range efforts {
				levels = append(levels, map[string]string{"effort": e})
			}
			entry := map[string]any{"slug": id, "visibility": "list", "supported_reasoning_levels": levels, "upgrade": nil}
			for key, value := range extra {
				if entry[key] = value; key == "retires" {
					entry["upgrade"] = map[string]any{"model": "x", "retirement_at": value}
				}
			}
			return entry
		})+`}`)
}

func (m *machine) grok(list ...string) {
	models := map[string]any{}
	entries(list, func(id string, efforts []string, extra map[string]any) map[string]any {
		levels := []any{}
		for _, e := range efforts {
			levels = append(levels, map[string]string{"value": e})
		}
		extra["supports_reasoning_effort"], extra["reasoning_efforts"] = efforts != nil, levels
		models[id] = map[string]any{"info": extra}
		return nil
	})
	data, _ := json.Marshal(map[string]any{"fetched_at": "2026-01-02T03:04:05.678Z", "models": models})
	m.write(".grok/models_cache.json", string(data))
}

// neon writes the list that T3 Code keeps for Antigravity.
func (m *machine) neon(list ...string) {
	m.write(".t3/caches/antigravity.json", `{"checkedAt": "2026-01-02T03:04:05.678Z", "models": `+
		entries(list, func(id string, efforts []string, extra map[string]any) map[string]any {
			options := []any{}
			for _, e := range efforts {
				options = append(options, map[string]string{"id": e})
			}
			return map[string]any{"slug": id, "capabilities": map[string]any{"optionDescriptors": []any{
				map[string]any{"id": "other"}, map[string]any{"id": "thought_level", "options": options}}}}
		})+`}`)
}

// expect updates, and compares a job with "model effort". note is a part of the note, or "" for none.
func (m *machine) expect(job, want, note string) *Report {
	m.Helper()
	r, err := Update(m.home, m.cfg)
	if err != nil {
		m.Fatal(err)
	}
	p := r.picks[job]
	if got := strings.TrimSpace(p.Model + " " + p.Effort); got != want {
		m.Errorf("%s is %q, not %q (%s)", job, got, want, p.Note)
	}
	if !strings.Contains(p.Note, note) || note == "" && p.Note != "" {
		m.Errorf("%s has the note %q, not %q", job, p.Note, note)
	}
	return r
}

func TestSplit(t *testing.T) {
	for id, want := range map[string]string{
		"gpt-6.2-sol": "sol [6 2]", "gpt-6-sol": "sol [6]", "gpt-6.0-sol": "sol [6]", "gpt-6.10-sol-fast": "sol-fast [6 10]",
		"claude-opus-5-6": "opus [5 6]", "claude-haiku-4-5-20251001": "haiku [4 5]", "claude-3-5-sonnet-20241022": "sonnet [3 5]",
		"gpt-5": "gpt [5]", "gpt-5-2025-08-07": "gpt [5]", "gpt-reserve": "reserve []", "codex-auto-review": "auto-review []",
		"grok-4.7": "grok [4 7]", "grok-4.7-build-fast": "build-fast [4 7]",
	} {
		family, version := split(id)
		if got := fmt.Sprint(family, " ", version); got != want {
			t.Errorf("%s is %s, not %s", id, got, want)
		}
	}
}

// TestGrok: its fast variant costs more, so it is a family of its own.
func TestGrok(t *testing.T) {
	m := newMachine(t)
	m.grok("grok-4.10 low,high", "grok-4.7", "grok-4.10-build-fast", "grok-5 hidden=true")
	m.expect("hard", "claude-opus-5-6 high", "")
	m.cfg.Harnesses = config.Names{"grok"}
	m.expect("hard", "grok-4.10 high", "")
	m.expect("quick", "grok-4.10 low", "")
	m.cfg.Models.Review = config.Reviewers{"grok/build-fast"}
	m.expect("review", "grok-4.10-build-fast", "")
	m.grok("grok-4.10 -", "grok-4.9") // the first takes no effort
	m.cfg.Models.Review = config.Reviewers{"grok/grok high"}
	m.expect("review", "grok-4.9 high", "grok-4.10 has no effort high")
	m.cfg.Models.Hard = "grok/grok-4.10 high"
	m.expect("hard", "", "grok-4.10 has no effort high")
	os.WriteFile(m.home+"/.grok/models_cache.json", []byte("[]"), 0o600)
	m.expect("review", "grok-4.9 high", "pf keeps it: pf cannot read")
}

func TestAuto(t *testing.T) {
	m := newMachine(t)
	m.expect("hard", "claude-opus-5-6 high", "")
	m.expect("review", "gpt-6.2-sol high", "")
	m.expect("quick", "gpt-6-luna", "")

	m.cfg.Harnesses = config.Names{"claude"} // Codex is here, but pf leaves it alone
	m.expect("review", "claude-opus-5-6 high", "")
	m.expect("quick", "claude-sonnet-5-6", "")
	m.cfg.Harnesses = config.Names{"codex"}
	m.expect("hard", "gpt-6.2-sol high", "")
	m.cfg.Harnesses = nil
	m.expect("hard", "", "no harness")

	m.cfg = config.Default()
	m.cfg.Guard.BannedModels = config.Names{"opus", "luna", "sonnet"}
	m.expect("hard", "gpt-6.2-sol high", "not opus: your setting guard.banned-models")
	m.expect("quick", "", "bans sonnet")
}

// TestChoices: each choice is a setting that works, and a preview saves nothing.
func TestChoices(t *testing.T) {
	m := newMachine(t)
	m.cfg.Guard.BannedModels = config.Names{"sonnet"}
	choices := Preview(m.home, m.cfg).Choices()
	if got := strings.Join(choices, ", "); got != "claude/opus high, claude/haiku, codex/sol high, codex/sol-fast high, codex/luna" {
		t.Error(got)
	}
	m.write("bin/codex", "#!/bin/sh\necho codex-cli 0.9.0\n")
	m.codex("gpt-6.2-sol minimal_client_version=1.0.0", "gpt-6-luna low")
	if got := Preview(m.home, m.cfg).Choices(); slices.Contains(got, "codex/sol high") || !slices.Contains(got, "codex/luna") {
		t.Errorf("with an old Codex it offers %v", got)
	}
	m.codex("gpt-6.1-sol-1m")
	if got := Preview(m.home, m.cfg).Choices(); slices.ContainsFunc(got, func(c string) bool { return strings.Contains(c, "1m") }) {
		t.Errorf("a setting would read a family with a digit as one model: %v", got)
	}
	m.codex("gpt-6.2-sol", "gpt-6.10-sol-fast", "gpt-6-luna low")
	if Picked(m.home, "") {
		t.Error("a preview saved the picks")
	}
	for _, choice := range choices {
		m.cfg.Models.Hard = config.Model(choice)
		if p := Preview(m.home, m.cfg).picks["hard"]; p.Model == "" || p.Note != "" {
			t.Errorf("%s gives %+v", choice, p)
		}
	}
}

// TestNewer: a job moves to a newer model of its family, and to nothing else.
func TestNewer(t *testing.T) {
	m := newMachine(t)
	if r := m.expect("review", "gpt-6.2-sol high", ""); !r.Changed {
		t.Error("the first pick is a change")
	}
	if r := m.expect("review", "gpt-6.2-sol high", ""); r.Changed {
		t.Error("nothing changed")
	}
	m.codex("gpt-6.2-sol", "gpt-6.9-sol", "gpt-6.10-sol", "gpt-7-sol visibility=hide", "gpt-7.1-sol-fast", "gpt-8-nova")
	r := m.expect("review", "gpt-6.10-sol high", "")
	if !r.Changed || !strings.Contains(r.Lines(), "was gpt-6.2-sol") {
		t.Errorf("the change does not show: %s", r)
	}
	if r = m.expect("review", "gpt-6.10-sol high", ""); !strings.Contains(r.Lines(), "was gpt-6.2-sol") {
		t.Error("the change shows until the next one")
	}

	m.codex("gpt-6.10-sol", "gpt-7-sol low")
	m.expect("review", "gpt-6.10-sol high", "gpt-7-sol has no effort high")
	m.cfg.Models.Review = config.Reviewers{"codex/sol"}
	m.expect("review", "gpt-7-sol", "")
	m.cfg.Models.Review = config.Reviewers{"codex/sol high"}
	m.expect("review", "gpt-6.10-sol high", "gpt-7-sol has no effort high")

	m.cfg.Models.Hard = "claude/opus"
	m.claude("claude-opus-5-6", "claude-opus-6 min_claude_code_version=3.10.0", "claude-opus-7 disabled=true", "claude-opus-8 section=deprecated")
	m.expect("hard", "claude-opus-5-6", "") // no program tells its version
	for _, c := range [][2]string{{"3.9.1", "claude-opus-5-6"}, {"3.10.0", "claude-opus-6"}, {"3.9.1", "claude-opus-5-6"}} {
		m.write("bin/claude", "#!/bin/sh\necho '"+c[0]+" (Claude Code)'\n")
		m.expect("hard", c[1], "")
	}

	// A version that pf cannot read is no reason to go back, nor is a list without the efforts.
	m.write("bin/claude", "#!/bin/sh\necho v3.10.0-beta.2\n")
	m.expect("hard", "claude-opus-6", "")
	m.write("bin/claude", "#!/bin/sh\necho the last good release was 3.9.0; exit 1\n")
	m.expect("hard", "claude-opus-6", "")
	m.cfg.Models.Hard = "claude/opus high"
	m.claude("claude-opus-5-6", "claude-opus-6 -")
	m.expect("hard", "claude-opus-6 high", "")
	m.claude("claude-opus-5-6", "claude-opus-6 bare=true disabled=true")
	m.expect("hard", "claude-opus-5-6 high", "")

	m.claude("claude-sol-9")
	m.cfg.Models.Review = config.Reviewers{"claude/sol"}
	m.expect("review", "claude-sol-9", "")
	m.cfg.Models.Review = config.Reviewers{"codex/sol"} // the same family name elsewhere
	m.expect("review", "gpt-7-sol", "")
}

// TestNeverBack: a list that got shorter moves no job to an older model.
func TestNeverBack(t *testing.T) {
	m := newMachine(t)
	m.expect("review", "gpt-6.2-sol high", "")
	m.codex("gpt-6.1-sol", "gpt-6-luna")
	m.expect("review", "gpt-6.2-sol high", "does not list it now")
	m.codex("gpt-6-luna")
	m.expect("review", "gpt-6.2-sol high", "does not list it now")
	m.codex()
	m.expect("review", "gpt-6.2-sol high", "pf keeps it: the list is empty")
	m.write(".codex/models_cache.json", `{"models": 3}`)
	if r := m.expect("review", "gpt-6.2-sol high", "does not know its format"); strings.Contains(r.String(), "Open Codex") {
		t.Error("to open Codex does not help here")
	}
	os.Remove(m.home + "/.codex/models_cache.json")
	m.expect("review", "gpt-6.2-sol high", "Open Codex once")
	m.codex("gpt-6.1-sol", "gpt-6.2-sol visibility=hide retires=2999-01-01T00:00:00Z")
	m.expect("review", "gpt-6.2-sol high", "")
	m.write(".codex/models_cache.json", `{"models": [{"slug": "gpt-6.2-sol", "visibility": "list", "supported_reasoning_levels": [{"level": "high"}]},
		{"slug": "gpt-6.1-sol", "visibility": "list", "supported_reasoning_levels": [{"effort": "high"}]}]}`)
	m.expect("review", "gpt-6.2-sol high", "")

	m.codex("gpt-6.1-sol", "gpt-6.2-sol retires=2020-01-01T00:00:00Z")
	if r := m.expect("review", "gpt-6.1-sol high", ""); !strings.Contains(r.Lines(), "was gpt-6.2-sol") { // only the harness itself can take it away
		t.Errorf("the change does not show: %s", r)
	}
	m.cfg.Guard.BannedModels = config.Names{"gpt-6.1"}
	m.cfg.Models.Review = config.Reviewers{"codex/sol high"}
	m.expect("review", "", "bans sol")
}

// TestEmptyList: the newest list counts, also when it is empty, as for an account without models.
func TestEmptyList(t *testing.T) {
	m := newMachine(t)
	m.expect("hard", "claude-opus-5-6 high", "")
	m.claude()
	m.expect("hard", "claude-opus-5-6 high", "the list is empty")
}

// TestReviewers: each reviewer has a model of its own, and keeps its history when another one comes or goes.
func TestReviewers(t *testing.T) {
	m := newMachine(t)
	rows := func(want string, news string) *Report {
		m.Helper()
		r, err := Update(m.home, m.cfg)
		if err != nil {
			m.Fatal(err)
		}
		var got []string
		for _, key := range r.jobs {
			if p := r.picks[key]; strings.HasPrefix(key, "review") && !p.Copy {
				got = append(got, strings.TrimSpace(p.Model+" "+p.Effort))
			}
		}
		if strings.Join(got, ", ") != want {
			m.Errorf("%v gives %q, not %q", m.cfg.Models.Review, got, want)
		}
		if r.News() != news {
			m.Errorf("the news is %q, not %q", r.News(), news)
		}
		return r
	}
	set := func(all ...config.Model) { m.cfg.Models.Review = all }
	m.cfg.Models = config.Models{Hard: "none", Quick: "none"}
	set("codex/sol high")
	rows("gpt-6.2-sol high", "review now uses gpt-6.2-sol.")
	set("claude/opus high", "codex/sol high") // the one that was there is the second now
	text := rows("claude-opus-5-6 high, gpt-6.2-sol high", "review now uses claude-opus-5-6.").markdown()
	for _, want := range []string{"| review | claude | `claude-opus-5-6` | high |\n| review | codex | `gpt-6.2-sol` | high |\n", "Each of the 2 models for review"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	m.codex("gpt-6.2-sol", "gpt-6.3-sol")
	rows("claude-opus-5-6 high, gpt-6.3-sol high", "review now uses gpt-6.3-sol (was gpt-6.2-sol). "+
		`To go back: pf config set models.review "claude/opus high, codex/gpt-6.2-sol high"`)

	// A shorter list moves none of them back, whatever comes, goes or changes its place.
	m.codex("gpt-6.2-sol")
	rows("claude-opus-5-6 high, gpt-6.3-sol high", "")
	set("auto")
	rows("gpt-6.3-sol high", "")
	set("auto", "codex/sol low")
	r := rows("gpt-6.3-sol low", "")
	if !strings.Contains(r.Lines(), "auto picks gpt-6.3-sol too, so it reviews once.") {
		t.Errorf("it does not say why there is one: %s", r.Lines())
	}
	set("auto", "claude/opus")
	rows("gpt-6.3-sol high, claude-opus-5-6", "review now uses claude-opus-5-6.")
	set("codex/gpt-6.3-sol high", "codex/sol high")
	rows("gpt-6.3-sol high", "")
	rows("gpt-6.3-sol high", "")
	set("codex/sol high")
	rows("gpt-6.3-sol high", "")

	// One that does not work leaves the other.
	set("codex/sol high", "claude/nova")
	text = rows("gpt-6.3-sol high, ", "").markdown()
	if !strings.Contains(text, "One model for review is missing, claude/nova: Claude Code has no family nova") || strings.Contains(text, "No model for review") {
		t.Error(text)
	}

	// pf's own pick can become a copy of the other one. That is news, once.
	m.codex("gpt-6.3-sol")
	set("auto", "claude/opus high")
	rows("gpt-6.3-sol high, claude-opus-5-6 high", "review now uses claude-opus-5-6.")
	m.cfg.Guard.BannedModels = config.Names{"sol"}
	rows("claude-opus-5-6 high", "review: auto now picks claude-opus-5-6 (was gpt-6.3-sol). Another reviewer uses it already, so it reviews once.")
	rows("claude-opus-5-6 high", "")
}

// TestAntigravity: it reviews with the newest model in T3 Code's list, and only in the default profile.
func TestAntigravity(t *testing.T) {
	m := newMachine(t)
	m.cfg.Models = config.Models{Hard: "none", Review: config.Reviewers{"antigravity/neon high"}, Quick: "none"}
	m.expect("review", "", "pf reads the models of Antigravity from T3 Code")
	if text := Preview(m.home, m.cfg).String(); strings.Contains(text, "antigravity: ") {
		t.Errorf("a person without Antigravity reads about its list: %s", text)
	}
	m.cfg.Models.Review = config.Reviewers{"antigravity/gemini-4-neon high"}
	m.expect("review", "gemini-4-neon high", "")

	m.cfg.Models.Review = config.Reviewers{"antigravity/neon high", "claude/opus high"}
	m.neon("gemini-4-neon", "gemini-helium", "gemini-4-carbon low")
	r := m.expect("review", "gemini-4-neon high", "")
	if text := r.String(); !strings.Contains(text, "antigravity: neon 4, carbon 4 (list of") {
		t.Error(text)
	}
	m.neon("gemini-4-neon", "gemini-4.5-neon")
	r = m.expect("review", "gemini-4.5-neon high", "")
	if !strings.Contains(r.markdown(), "| review | antigravity | `gemini-4.5-neon` | high |") || !strings.Contains(r.News(), "(was gemini-4-neon). To go back: ") {
		t.Errorf("%s\n%s", r.markdown(), r.News())
	}
	m.neon("gemini-4-neon")
	m.expect("review", "gemini-4.5-neon high", "does not list it now")
	m.write(".t3/caches/antigravity.json", `{"models": [{"slug": "gemini-4.5-neon", "capabilities": {"optionDescriptors": [{"id": "thought_level", "options": [{"value": "high"}]}]}}]}`)
	m.expect("review", "gemini-4.5-neon high", "") // the list has another form
	m.neon("gemini-4.5-neon", "gemini-5-xenon")
	if r := m.expect("review", "gemini-4.5-neon high", ""); !strings.Contains(r.News(), "Antigravity has a new family, xenon 5. To use it for a job: pf config set models.review antigravity/xenon") {
		t.Errorf("no news for a person who uses it: %s", r.News())
	}

	// A pf that knows no Antigravity finds no pick of it, since it would stop at the harness.
	data, _ := os.ReadFile(state(m.home, "models.json"))
	var old struct{ Jobs map[string]Pick }
	if err := json.Unmarshal(data, &old); err != nil || len(old.Jobs) != 3 || strings.Contains(fmt.Sprint(old.Jobs), "antigravity") {
		t.Errorf("%v %s", err, data)
	}

	// The shared setting counts in an added profile too. Antigravity would use the account of the default one.
	m.cfg.Profile, m.cfg.Harnesses = "work", config.Names{"claude"}
	both := m.cfg.Models
	m.cfg.Models = config.Models{Hard: "auto", Review: both.Review, Quick: "auto"}
	if text := Preview(m.home, m.cfg).Lines(); !strings.HasPrefix(text, "none yet. First use Claude Code (work) once") {
		t.Errorf("no hint in a new profile: %s", text)
	}
	m.cfg.Models = both
	m.cfg.Models.Review = config.Reviewers{"antigravity/neon high", "claude/nova"}
	if text := Preview(m.home, m.cfg).markdown(); strings.Contains(text, "ntigravity") || !strings.Contains(text, "No model for review: there is no list of models yet") {
		t.Errorf("the agents of the profile read about it: %s", text)
	}
	m.cfg.Models = both
	m.write(".claude-work/cache/model-catalog/a-cc.json", `{"fetchedAt": 1, "catalog": {"surface": "cc", "config": {"models": [{"id": "claude-opus-5-6", "runtime": {"effort_levels": ["high"]}}]}}}`)
	r = m.expect("review", "", "only the default profile has Antigravity")
	if text := r.markdown(); strings.Contains(text, "ntigravity") || !strings.Contains(text, "| review | claude | `claude-opus-5-6` | high |") {
		t.Errorf("the agents of the profile read about it: %s", text)
	}
	for _, only := range []config.Reviewers{{"antigravity/neon high"}, {"antigravity/neon high", "antigravity/carbon high"}} {
		m.cfg.Models.Review = only
		if text := m.expect("review", "", "only the default profile").markdown(); strings.Count(text, "No model for review: only the default profile has Antigravity.") != 1 {
			t.Error(text)
		}
	}
}

// TestNoAntigravity: a person who does not use it reads nothing about it, also when T3 Code has its list.
func TestNoAntigravity(t *testing.T) {
	m := newMachine(t)
	m.cfg.Harnesses = config.Names{"claude", "codex"}
	m.neon("gemini-4-neon")
	m.expect("hard", "claude-opus-5-6 high", "")
	m.neon("gemini-4-neon", "gemini-5-xenon")
	r := m.expect("hard", "claude-opus-5-6 high", "")
	if r.Changed || strings.Contains(fmt.Sprint(r.Choices()), "antigravity") {
		t.Errorf("%s %v", r.News(), r.Choices())
	}
	for _, list := range []string{"", `{"models": []}`} {
		m.write(".t3/caches/antigravity.json", list)
		m.write(".gemini/config/x", "") // it is on this machine
		if text := Preview(m.home, m.cfg).String(); strings.Contains(text, "ntigravity") {
			t.Error(text)
		}
	}
	m.cfg.Models.Review = config.Reviewers{"antigravity/neon high"}
	m.expect("review", "", "turn Antigravity on in T3 Code")
}

// TestReviewerHistory: what a reviewer was before says nothing about another one.
func TestReviewerHistory(t *testing.T) {
	m := newMachine(t)
	m.cfg.Models = config.Models{Hard: "none", Quick: "none"}
	var news string
	expect := func(want string, all ...config.Model) {
		m.Helper()
		m.cfg.Models.Review = all
		r, err := Update(m.home, m.cfg)
		if err != nil {
			m.Fatal(err)
		}
		var got []string
		for _, key := range r.jobs {
			if p := r.picks[key]; strings.HasPrefix(key, "review") && !p.Copy {
				got = append(got, p.Model)
			}
		}
		if news = r.News(); strings.Join(got, ", ") != want {
			m.Errorf("%v gives %q, not %q", all, got, want)
		}
	}

	// A wrong version is not the newest of its family, and it goes when the user takes it out.
	expect("gpt-6.2-sol", "codex/sol high")
	expect("gpt-6.2-sol, gpt-9-sol", "codex/sol high", "codex/gpt-9-sol high")
	expect("gpt-6.2-sol, gpt-9-sol", "codex/sol high", "codex/gpt-9-sol high")
	expect("gpt-6.2-sol", "codex/sol high")
	expect("gpt-9-sol", "codex/gpt-9-sol")
	expect("gpt-6.2-sol", "codex/sol high")

	// Two versions of a family are two reviewers.
	m.codex("gpt-6.2-sol", "gpt-6.3-sol low")
	expect("gpt-6.2-sol, gpt-6.3-sol", "auto", "codex/sol low")

	// One that did nothing before is new, so there is nothing to go back to.
	m.codex("gpt-6.2-sol")
	m.cfg.Guard.BannedModels = config.Names{"sol"}
	expect("claude-opus-5-6", "auto", "claude/opus high")
	m.cfg.Guard.BannedModels = nil
	expect("gpt-6.2-sol, claude-opus-5-6", "auto", "claude/opus high")
	if news != "review now uses gpt-6.2-sol." {
		t.Errorf("the news is %q", news)
	}

	// The command to go back is one that pf takes.
	m.codex("gpt-6.1-sol", "gpt-6.2-sol")
	expect("gpt-6.2-sol, gpt-6.1-sol", "codex/sol high", "codex/gpt-6.1-sol high")
	m.codex("gpt-6.1-sol", "gpt-6.2-sol", "gpt-6.3-sol")
	expect("gpt-6.3-sol, gpt-6.2-sol", "codex/sol high", "codex/gpt-6.2-sol low")
	expect("gpt-6.3-sol, gpt-6.2-sol", "codex/sol high", "codex/gpt-6.2-sol low")
	m.codex("gpt-6.3-sol", "gpt-6.4-sol")
	expect("gpt-6.4-sol, gpt-6.3-sol", "codex/sol high", "codex/gpt-6.3-sol low")
	if strings.Contains(news, "To go back") {
		t.Errorf("the command has one model twice: %s", news)
	}
}

// TestSecondReviewer: the command that pf shows adds a model that does not review yet.
func TestSecondReviewer(t *testing.T) {
	m := newMachine(t)
	for _, c := range []struct {
		harnesses, want string
		review          config.Reviewers
	}{
		{"auto", "claude/opus high", config.Reviewers{"auto"}},
		{"auto", "codex/sol high", config.Reviewers{"claude/opus"}},
		{"claude", "claude/sonnet high", config.Reviewers{"auto"}},
	} {
		m.cfg.Harnesses, m.cfg.Models.Review = config.Names{c.harnesses}, c.review
		if text := Preview(m.home, m.cfg).String(); !strings.Contains(text, `pf config add models.review "`+c.want+`"`) {
			t.Errorf("%v with %s: no %s in\n%s", c.review, c.harnesses, c.want, text)
		}
	}
}

func TestPin(t *testing.T) {
	m := newMachine(t)
	m.codex("gpt-6.2-sol", "gpt-6.1-sol visibility=hide", "gpt-6-sol retires=2020-01-01T00:00:00Z")
	for setting, want := range map[config.Model][2]string{
		"codex/gpt-6.1-sol high":  {"gpt-6.1-sol high", ""},
		"codex/gpt-6.1-sol ultra": {"", "It has: low, high"},
		"codex/gpt-6-sol":         {"", "does not offer gpt-6-sol any more"},
		"codex/gpt-5-sol":         {"gpt-5-sol", "does not list it"},
		"codex/nova":              {"", "no family nova. It has: sol 6.2"},
		"none":                    {"", "you turned it off"},
	} {
		m.cfg.Models.Review = config.Reviewers{setting}
		m.expect("review", want[0], want[1])
	}
	m.codex("gpt-6.2-sol -", "gpt-6-luna -")
	m.cfg.Models.Review = config.Reviewers{"codex/gpt-6.2-sol high"}
	m.expect("review", "", "has no effort high")
	m.write("bin/codex", "#!/bin/sh\necho codex-cli 1.2.3\n")
	m.codex("gpt-6.2-sol minimal_client_version=1.3.0")
	m.cfg.Models.Review = config.Reviewers{"codex/gpt-6.2-sol"}
	m.expect("review", "", "Codex is too old for gpt-6.2-sol")
	m.cfg.Guard.BannedModels = config.Names{"sol"}
	m.expect("review", "", "bans gpt-6.2-sol")
}

// TestNews: a new family is news once, and only after the first list.
func TestNews(t *testing.T) {
	m := newMachine(t)
	os.Remove(m.home + "/.codex/models_cache.json")
	news := func(want string) {
		m.Helper()
		if r, err := Update(m.home, m.cfg); err != nil || r.News() != want || r.Changed != (want != "") {
			m.Errorf("%v: got %q, not %q", err, r.News(), want)
		}
	}
	m.cfg.Models = config.Models{Hard: "claude/opus high", Review: config.Reviewers{"none"}, Quick: "none"}
	news("hard now uses claude-opus-5-6.")
	m.codex("gpt-6.2-sol")
	news("")
	m.codex("gpt-6.2-sol", "gpt-7-nova", "gpt-7-mini", "gpt-7-star", "gpt-8-secret visibility=hide", "reserve")
	m.cfg.Guard.BannedModels = config.Names{"mini", "gpt-7-star"}
	news("Codex has a new family, nova 7. To use it for a job: pf config set models.hard codex/nova")
	m.codex("gpt-6.2-sol")
	news("")
	m.codex("gpt-6.2-sol", "gpt-7-nova")
	news("")
	m.cfg.Guard.BannedModels = config.Names{"opus"}
	news("hard has no model now: your setting guard.banned-models bans opus.")
	if r := m.expect("hard", "", "bans opus"); strings.Contains(r.String(), "claude: opus") {
		t.Errorf("a banned family is no choice: %s", r)
	}

	// To go back works only while the harness still offers the old model.
	m.cfg = config.Default()
	m.cfg.Models = config.Models{Hard: "none", Review: config.Reviewers{"codex/sol high"}, Quick: "none"}
	m.codex("gpt-6.1-sol")
	news("review now uses gpt-6.1-sol.")
	m.codex("gpt-6.1-sol retires=2020-01-01T00:00:00Z", "gpt-6.2-sol")
	news("review now uses gpt-6.2-sol (was gpt-6.1-sol).")

	// News that pf could not save comes again.
	m.codex("gpt-6.2-sol", "gpt-6.3-sol")
	os.Remove(state(m.home, "models.md"))
	os.MkdirAll(state(m.home, "models.md"), 0o755)
	if _, err := Update(m.home, m.cfg); err == nil {
		t.Error("pf wrote over a folder")
	}
	os.Remove(state(m.home, "models.md"))
	news("review now uses gpt-6.3-sol (was gpt-6.2-sol). To go back: pf config set models.review \"codex/gpt-6.2-sol high\"")
}

// TestWindowsVersion: in WSL, a harness in Windows does not tell the version of the one here.
func TestWindowsVersion(t *testing.T) {
	m := newMachine(t)
	on := wsl.On
	t.Cleanup(func() { wsl.On = on })
	wsl.On = func() bool { return true }
	m.write("npm/codex", "#!/bin/sh\necho codex-cli 9.0.0\n")
	m.write("npm/codex.cmd", "")
	t.Setenv("PATH", m.home+"/npm:"+m.home+"/bin")
	if v := programVersion(m.home, "codex"); v != nil {
		t.Errorf("only in Windows: %v", v)
	}
	m.write("bin/codex", "#!/bin/sh\necho codex-cli 1.2.3\n")
	if v := programVersion(m.home, "codex"); fmt.Sprint(v) != "[1 2 3]" {
		t.Errorf("in both: %v", v)
	}
}

// TestOneProbe: a harness that does not tell its version costs a session one try.
func TestOneProbe(t *testing.T) {
	m := newMachine(t)
	m.write("bin/codex", "#!/bin/sh\necho x >> "+m.home+"/tries\nexit 1\n")
	m.codex("gpt-6.1-sol", "gpt-6.2-sol minimal_client_version=1.2.3", "gpt-6.3-sol minimal_client_version=1.2.3")
	m.expect("review", "gpt-6.1-sol high", "")
	if tries, _ := os.ReadFile(m.home + "/tries"); string(tries) != "x\n" {
		t.Errorf("tries: %q", tries)
	}
}

// TestFile has the text that the skills read, and that pf writes only a change.
func TestFile(t *testing.T) {
	m := newMachine(t)
	m.cfg.Models.Quick = "none"
	m.expect("review", "gpt-6.2-sol high", "")
	path := state(m.home, "models.md")
	text, _ := os.ReadFile(path)
	for _, want := range []string{"| hard | claude | `claude-opus-5-6` | high |\n", "| review | codex | `gpt-6.2-sol` | high |\n",
		"No model for quick: you turned it off."} {
		if !strings.Contains(string(text), want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	before, _ := os.Stat(path)
	m.expect("review", "gpt-6.2-sol high", "")
	if after, _ := os.Stat(path); !os.SameFile(before, after) {
		t.Error("pf wrote the file again without a change")
	}
	os.WriteFile(state(m.home, "models.json"), []byte("{"), 0o600)
	os.Remove(path)
	m.expect("review", "gpt-6.2-sol high", "")
	if again, _ := os.ReadFile(path); !slices.Equal(again, text) {
		t.Errorf("got %s", again)
	}
}
