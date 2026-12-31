package setup

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/wsl"
)

const (
	claudeFile = ".claude/settings.json"
	codexFile  = ".codex/hooks.json"

	claudeRules = ".claude/CLAUDE.md"
	codexRules  = ".codex/AGENTS.md"

	grokFile  = ".grok/hooks/pathfinder.json"
	grokRules = ".grok/AGENTS.md"
)

// mine is a user's settings file with a hook of their own.
const mine = `{
  "model": "opus",
  "hooks": {
    "Stop": [
      {"hooks": [{"type": "command", "command": "say done && true"}]}
    ]
  },
  "theme": "dark"
}
`

// loose has empty places with spaces in them, which a rollback must give back too.
const loose = "{ \"theme\": \"light\",\n    \"hooks\": { \"Stop\": [ ], \"PreToolUse\": [\n\n ] } }"

var both = config.Config{Harnesses: config.Names{"claude", "codex"}}

// full is both harnesses with all that pf has.
var full = func() config.Config {
	cfg := config.Default()
	cfg.Harnesses = both.Harnesses
	return cfg
}()

// hooksOnly is what a machine gets when it has no settings but this one.
var hooksOnly = func() config.Config {
	cfg := config.Default()
	cfg.Instructions.Enabled, cfg.Skills.Enabled = false, false
	return cfg
}()

// parts counts what pf adds to both harnesses.
func parts(cfg config.Config) int { return 2 * (len(hooks) + 1 + len(cfg.Skills.On())) }

// home is a new home folder with these files, and no harness on PATH.
func home(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := folder(t, files)
	clean(t, dir+"/bin")
	return dir
}

// clean sets PATH, and takes out the variables that name a harness's folder. A test that runs parts
// side by side calls it once, and gives each part its own folder.
func clean(t *testing.T, path string) {
	t.Helper()
	t.Setenv("PATH", path)
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GROK_HOME", "PI_CODING_AGENT_DIR", "HERMES_HOME", "GROK_CLAUDE_HOOKS_ENABLED", "GROK_CLAUDE_AGENTS_ENABLED",
		"GROK_CLAUDE_SKILLS_ENABLED", "T3CODE_HOME"} {
		t.Setenv(name, "")
	}
}

// folder is a new folder with these files.
func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		write(t, dir+"/"+name, text)
	}
	return dir
}

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func text(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

// tree gives every file and folder outside pf's own folder.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		name := strings.TrimPrefix(path, dir)
		if name == "/.local" {
			return fs.SkipDir
		}
		if out[name] = "folder"; d.Type().IsRegular() {
			out[name] = text(path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for _, name := range append(keys(got), keys(want)...) {
		if got[name] != want[name] {
			t.Errorf("%s: %s is\n%q\nnot\n%q", what, name, got[name], want[name])
			return
		}
	}
}

func keys(m map[string]string) (out []string) {
	for k := range maps.Keys(m) {
		out = append(out, k)
	}
	return out
}

// count gives how many parts have a state in the plan. The text only names those that a person has to look at.
func (j *Job) count(s State) (n int) {
	for _, f := range j.files {
		for _, p := range f.Parts {
			if p.State == s {
				n++
			}
		}
	}
	return n
}

// keeps reports whether a part, such as claude/stop, is there already.
func (j *Job) keeps(name string) bool {
	return slices.ContainsFunc(j.files, func(f File) bool {
		return slices.ContainsFunc(f.Parts, func(p Part) bool { return f.Harness+"/"+p.Name == name && p.State == Present })
	})
}

// do works out a job and carries it out.
func do(t *testing.T, build func() (*Job, error)) *Job {
	t.Helper()
	return during(t, nil, build)
}

// during works out a job and carries it out, and calls step after each change on the disk.
func during(t *testing.T, step func(), build func() (*Job, error)) *Job {
	t.Helper()
	j, err := build()
	if err != nil || j == nil {
		t.Fatal(j, err)
	}
	j.step = step
	if err := j.Do(); err != nil {
		t.Fatal(err)
	}
	return j
}

func apply(t *testing.T, dir string, cfg config.Config, only string) *Job {
	t.Helper()
	return do(t, func() (*Job, error) { return Plan(dir, cfg, only) })
}

func undo(t *testing.T, dir string) *Job {
	t.Helper()
	return do(t, func() (*Job, error) { return Undo(dir) })
}

func uninstall(t *testing.T, dir string) *Job {
	t.Helper()
	return do(t, func() (*Job, error) { return Remove(dir) })
}

func resume(t *testing.T, dir string) *Job {
	t.Helper()
	return do(t, func() (*Job, error) { return Resume(dir) })
}

// open gives the kind of the run that is not finished, or "".
func open(t *testing.T, dir string) string {
	t.Helper()
	kind, err := Cut(dir)
	if err != nil {
		t.Fatal(err)
	}
	return kind
}

// cut runs a job and stops it at step n. It reports whether the job got that far.
func cut(t *testing.T, n int, build func() (*Job, error)) (stopped bool) {
	t.Helper()
	j, err := build()
	if err != nil || j == nil {
		t.Fatal(j, err)
	}
	count := 0
	j.step = func() {
		if count++; count == n {
			panic("stop")
		}
	}
	defer func() {
		if r := recover(); r != nil && r != "stop" {
			panic(r)
		} else {
			stopped = r != nil
		}
	}()
	if err := j.Do(); err != nil {
		t.Fatal(err)
	}
	return false
}

// steps counts the steps of a run, and carries it out.
func steps(t *testing.T, build func() (*Job, error)) (n int) {
	t.Helper()
	during(t, func() { n++ }, build)
	return n
}

func (j *Job) has(t *testing.T, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if text := j.Text + j.Unchanged; !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestApplyAndUndo(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine, "bin/codex": "#!/bin/sh\n"})
	before := tree(t, dir)
	j := apply(t, dir, config.Default(), "")
	if j.Changes != parts(full) || strings.Count(j.Text, " add\n") != parts(full) {
		t.Errorf("%d changes\n%s", j.Changes, j.Text)
	}
	j.has(t, "~/.codex/hooks.json (new file)")
	// The user's hook stays first, and each line of the file is still there, in order.
	rest := text(dir + "/" + claudeFile)
	for line := range strings.SplitSeq(strings.TrimSpace(mine), "\n") {
		_, after, ok := strings.Cut(rest, strings.TrimSuffix(line, ","))
		if !ok {
			t.Fatalf("lost %q in\n%s", line, text(dir+"/"+claudeFile))
		}
		rest = after
	}
	// A second run has nothing to do, and keeps the first one for a rollback.
	after := tree(t, dir)
	if j := apply(t, dir, config.Default(), ""); j.Changes != 0 || j.count(Present) != parts(full) {
		t.Errorf("again: %d changes\n%s", j.Changes, j.Text)
	}
	same(t, "again", tree(t, dir), after)
	for _, name := range []string{lastFile, notesFile} {
		if info, err := os.Stat(state(dir, name)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, info, err)
		}
	}
	undo(t, dir)
	same(t, "undone", tree(t, dir), before)
	if j, err := Undo(dir); j != nil || err != nil {
		t.Errorf("a second undo: %v %v", j, err)
	}
}

func TestUndoIsExact(t *testing.T) {
	for _, before := range []string{loose, "", "\n", "{}", "{\n}\n", `{"hooks":{"Stop":[ ]}}`, "{\r\n\t\"a\": 1\r\n}", `{"a": 1e400}`} {
		dir := home(t, map[string]string{claudeFile: before})
		apply(t, dir, config.Default(), "")
		if now := text(dir + "/" + claudeFile); strings.Count(now, "pf hook") != len(hooks) || !json.Valid([]byte(now)) {
			t.Errorf("%q became %q", before, now)
		}
		undo(t, dir)
		if now := text(dir + "/" + claudeFile); now != before {
			t.Errorf("%q came back as %q", before, now)
		}
		if _, err := os.Stat(dir + "/" + claudeFile); err != nil {
			t.Errorf("%q: %v", before, err)
		}
	}
}

// TestStopAnywhere stops each kind of run after each change on the disk, and then finishes it
// and undoes it. Two skills will do, one of them with folders: the time grows with the square of the
// number of files, and on a Mac each write starts another program.
func TestStopAnywhere(t *testing.T) {
	full := full
	full.Skills = config.Skills{Enabled: true, CreateVerificationSkill: true, Unslop: true}
	clean(t, t.TempDir())
	start := func(t *testing.T) string {
		return folder(t, map[string]string{claudeFile: mine, claudeRules: "# Mine\n"})
	} // pf makes ~/.codex
	dir := start(t)
	before := tree(t, dir)
	apply(t, dir, full, "")
	after := tree(t, dir)

	for _, way := range []string{Apply, Rollback, Uninstall} {
		done, undone := after, before
		if way != Apply {
			done, undone = before, after
		}
		ready := func(t *testing.T) (string, func() (*Job, error)) {
			dir := start(t)
			if way != Apply {
				apply(t, dir, full, "")
			}
			return dir, map[string]func() (*Job, error){
				Apply:     func() (*Job, error) { return Plan(dir, full, "") },
				Rollback:  func() (*Job, error) { return Undo(dir) },
				Uninstall: func() (*Job, error) { return Remove(dir) },
			}[way]
		}
		dir, build := ready(t)
		count := steps(t, build)
		same(t, way, tree(t, dir), done)
		if count < 5 {
			t.Errorf("%s has only %d steps", way, count)
		}
		at := func(t *testing.T, n int) {
			run := func() string {
				dir, build := ready(t)
				if !cut(t, n, build) {
					t.Fatalf("%s did not stop at %d", way, n)
				}
				return dir
			}
			dir := run()
			name := fmt.Sprintf("%s stopped at %d", way, n)
			if kind := open(t, dir); kind == "" { // it was as good as done
				same(t, name, tree(t, dir), done)
				if way == Uninstall && text(state(dir, notesFile)) != "" {
					t.Errorf("%s: the notes stayed", name)
				}
				return
			} else if kind != way {
				t.Errorf("%s: open is %q", name, kind)
			}
			resume(t, dir)
			same(t, name+", finished", tree(t, dir), done)
			if j, err := Plan(dir, full, ""); err != nil || j.Changes != map[string]int{Apply: 0, Rollback: parts(full), Uninstall: parts(full)}[way] {
				t.Errorf("%s, finished: %v\n%s", name, err, j.Text)
			}
			if way == Apply {
				undo(t, dir)
				same(t, name+", finished and undone", tree(t, dir), undone)
			}
			if left, _ := os.ReadDir(state(dir, "")); way == Uninstall && len(left) != 0 {
				t.Errorf("%s: left %v", name, left)
			}

			dir = run()
			write(t, dir+"/.claude/.pf-write-1", "a write that was killed")
			undo(t, dir) // of a rollback, this is the rest
			want := undone
			if way == Rollback {
				want = done
			}
			same(t, name+", undone", tree(t, dir), want)
			if way == Uninstall { // and then a new one is still exact
				uninstall(t, dir)
				same(t, name+", undone and out", tree(t, dir), before)
			}

			// An app saves its settings its own way before the next command.
			dir = run()
			var settings map[string]any
			json.Unmarshal([]byte(text(dir+"/"+claudeFile)), &settings)
			settings["theme"] = "light"
			data, _ := json.Marshal(settings)
			write(t, dir+"/"+claudeFile, string(data))
			write(t, dir+"/"+claudeRules, "# First\n"+text(dir+"/"+claudeRules)+"# Last\n")
			if undo(t, dir); way == Uninstall {
				uninstall(t, dir)
			}
			var got, wanted map[string]any
			json.Unmarshal([]byte(text(dir+"/"+claudeFile)), &got)
			json.Unmarshal([]byte(strings.Replace(mine, "dark", "light", 1)), &wanted)
			if fmt.Sprint(got) != fmt.Sprint(wanted) {
				t.Errorf("%s, app saved, undone:\n%v\n%v", name, got, wanted)
			}
			if now := text(dir + "/" + claudeRules); strings.Join(strings.Fields(now), " ") != "# First # Mine # Last" {
				t.Errorf("%s, rules saved, undone:\n%s", name, now)
			}
		}
		for n := 1; n <= count; n++ {
			t.Run(fmt.Sprintf("%s/%d", way, n), func(t *testing.T) {
				t.Parallel()
				at(t, n)
			})
		}
	}
}

// TestAppSavesDuringRun: the app writes between the plan and pf's own write.
func TestAppSavesDuringRun(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	saves := func(content string) func() {
		count := 0
		return func() {
			if count++; count == 1 { // the record is on the disk, the file is not
				write(t, dir+"/"+claudeFile, content)
			}
		}
	}
	claude := config.Config{Harnesses: config.Names{"claude"}}
	during(t, saves(loose), func() (*Job, error) { return Plan(dir, claude, "") })
	if now := text(dir + "/" + claudeFile); !strings.Contains(now, "light") || strings.Count(now, "pf hook") != len(hooks) {
		t.Errorf("got\n%s", now)
	}
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); now != loose {
		t.Errorf("undone:\n%s", now)
	}
	// Now the save has a hook of ours that the plan did not show.
	j, err := Plan(dir, claude, "")
	if err != nil {
		t.Fatal(err)
	}
	j.step = saves(`{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "pf hook stop --mine"}]}]}}`)
	if err := j.Do(); err == nil || !strings.Contains(err.Error(), "stop is not what the plan showed") {
		t.Errorf("got %v", err)
	}
	if now := text(dir + "/" + claudeFile); strings.Count(now, "pf hook") != 1 || open(t, dir) != Apply {
		t.Errorf("got\n%s", now)
	}
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); !strings.Contains(now, "--mine") || open(t, dir) != "" {
		t.Errorf("undone:\n%s", now)
	}
}

func TestYourChangeStays(t *testing.T) {
	for name, c := range map[string]struct{ old, new, hook string }{
		"a longer limit":  {`"timeout": 600`, `"timeout": 900`, "stop"},
		"another matcher": {`"matcher": "Bash"`, `"matcher": "Bash|Zsh"`, "post-merge"},
		"another path":    {`~/.local/bin/pf hook guard`, `\"/opt/my tools/pf\" hook guard`, "guard"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := home(t, map[string]string{claudeFile: mine})
			apply(t, dir, config.Default(), "")
			changed := strings.Replace(text(dir+"/"+claudeFile), c.old, c.new, 1)
			write(t, dir+"/"+claudeFile, changed)
			j := apply(t, dir, config.Default(), "")
			j.has(t, fmt.Sprintf("%-13s  %s", c.hook, Changed), "--overwrite claude/"+c.hook)
			if text(dir+"/"+claudeFile) != changed {
				t.Error("pf changed the file")
			}
			// Overwrite puts ours back, and a rollback of that gives the change back.
			if j := apply(t, dir, config.Default(), "claude/"+c.hook); j.Changes != 1 {
				t.Errorf("overwrite:\n%s", j.Text)
			}
			if j := apply(t, dir, config.Default(), ""); j.count(Present) != parts(full)/2 {
				t.Errorf("after overwrite:\n%s", j.Text)
			}
			undo(t, dir)
			if text(dir+"/"+claudeFile) != changed {
				t.Errorf("undone:\n%s", text(dir+"/"+claudeFile))
			}
		})
	}
}

// TestSkippedRollback: the record can hold the only copy of the user's hook, so a rollback
// that cannot change a file stays open.
func TestSkippedRollback(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, hooksOnly, "")
	changed := strings.Replace(text(dir+"/"+claudeFile), `--agent claude"`, `--agent claude && my-notify"`, 5)
	write(t, dir+"/"+claudeFile, changed)
	apply(t, dir, hooksOnly, "claude/stop")
	ours := text(dir + "/" + claudeFile)
	for range 2 {
		write(t, dir+"/"+claudeFile, ours[1:])
		write(t, dir+"/.claude/.pf-write-1", "a write that was killed")
		undo(t, dir).has(t, "skipped: it is not valid JSON")
		if left, _ := os.ReadDir(dir + "/.claude"); len(left) != 1 || open(t, dir) != Rollback {
			t.Errorf("left: %v", left)
		}
	}
	write(t, dir+"/"+claudeFile, ours)
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); now != changed || open(t, dir) != "" {
		t.Errorf("got\n%s", now)
	}
	if j, err := Undo(dir); j != nil || err != nil {
		t.Errorf("still something to undo: %v", err)
	}
}

// TestRollbackOfTwo: of two files, the second rollback changes only the one that was skipped,
// wherever the first one was cut off.
func TestRollbackOfTwo(t *testing.T) {
	for n := 1; ; n++ {
		dir := home(t, map[string]string{claudeFile: mine})
		apply(t, dir, both, "")
		ours := text(dir + "/" + claudeFile)
		write(t, dir+"/"+claudeFile, ours[1:])
		stopped := cut(t, n, func() (*Job, error) { return Undo(dir) })
		undo(t, dir)
		if _, err := os.Stat(dir + "/.codex"); err == nil {
			t.Errorf("stop %d: Codex is not undone", n)
		}
		write(t, dir+"/"+codexFile, "{\"new\": 1}") // not a part of this rollback any more
		write(t, dir+"/"+claudeFile, ours)
		if j := undo(t, dir); strings.Contains(j.Text, "Codex") || text(dir+"/"+claudeFile) != mine || open(t, dir) != "" {
			t.Errorf("stop %d: got\n%s", n, j.Text)
		}
		if j, _ := Plan(dir, both, ""); j.Changes != 2*len(hooks) {
			t.Errorf("stop %d: got\n%s", n, j.Text)
		}
		if !stopped {
			break
		}
	}
}

// TestForget: a rollback gives up on a file, and pf goes on with the hooks that are in it.
func TestForget(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, both, "")
	ours := text(dir + "/" + claudeFile)
	write(t, dir+"/"+claudeFile, ours[1:])
	undo(t, dir)
	j, _ := Undo(dir)
	j.Forget = true
	if err := j.Do(); err != nil || open(t, dir) != "" {
		t.Fatal(err, open(t, dir))
	}
	write(t, dir+"/"+claudeFile, ours)
	if j := apply(t, dir, both, ""); strings.Count(j.Text, " add\n") != len(hooks) || j.count(Present) != len(hooks) {
		t.Errorf("got\n%s", j.Text)
	}
	uninstall(t, dir)
	if now := text(dir + "/" + claudeFile); now != mine {
		t.Errorf("got\n%s", now)
	}
}

// TestSkippedApply: an apply is cut off, and then it cannot get to the file. Nobody can tell
// whether it wrote the hooks, so pf must neither forget them nor think that the user took
// them out.
func TestSkippedApply(t *testing.T) {
	for _, way := range []string{"finish", "undo", "forget"} {
		for n := 1; n < 5; n++ {
			dir := home(t, map[string]string{claudeFile: mine})
			cut(t, n, func() (*Job, error) { return Plan(dir, both, "") })
			wrote := text(dir + "/" + claudeFile)
			write(t, dir+"/"+claudeFile, wrote[1:])
			switch j, err := Undo(dir); {
			case err != nil:
				t.Fatal(err)
			case way == "finish":
				resume(t, dir).has(t, "skipped")
			case way == "undo":
				undo(t, dir)
				if open(t, dir) != Apply { // last.json is still that of an older run
					t.Error("the apply did not stay open")
				}
				resume(t, dir)
			default:
				j.Forget = true
				if err := j.Do(); err != nil {
					t.Fatal(err)
				}
			}
			if kind := open(t, dir); kind != "" {
				t.Errorf("%s at %d: the %s stayed open", way, n, kind)
			}
			write(t, dir+"/"+claudeFile, wrote)
			name := fmt.Sprintf("%s at %d", way, n)
			if j, _ := Plan(dir, both, ""); strings.Contains(j.Text, string(Gone)) || strings.Contains(j.Text, string(Changed)) {
				t.Errorf("%s: got\n%s", name, j.Text)
			}
			uninstall(t, dir)
			if now := text(dir + "/" + claudeFile); now != mine {
				t.Errorf("%s, uninstalled:\n%s", name, now)
			}
		}
	}
}

// TestUninstallIsExact: whatever happened since, a file that nobody else changed ends up as
// it was, and pf keeps nothing.
func TestUninstallIsExact(t *testing.T) {
	for _, before := range []string{"none", mine, loose, "", "\n", "{}", "{\n}\n", `{"hooks":{}}`, `{"hooks":{"Stop":[ ]}}`, "{\r\n\t\"a\": 1\r\n}", `{"a": 1e400}`} {
		files := map[string]string{claudeFile: before}
		if before == "none" {
			files = nil
		}
		dir := home(t, files)
		start := tree(t, dir)
		write(t, state(dir, "hooks/session.json"), "{}")
		claude := config.Config{Harnesses: config.Names{"claude"}}
		hooks[4].timeout = 500
		apply(t, dir, claude, "")
		hooks[4].timeout = 600
		apply(t, dir, claude, "") // a newer pf
		apply(t, dir, claude, "") // nothing to do
		if j, _ := Remove(dir); before == "none" != strings.Contains(j.Text, "deletes it") {
			t.Errorf("%q: got\n%s", before, j.Text)
		}
		uninstall(t, dir)
		same(t, fmt.Sprintf("%q", before), tree(t, dir), start)
		if _, err := os.Stat(state(dir, "")); err == nil {
			t.Errorf("%q: pf's folder stayed", before)
		}
		if j := uninstall(t, dir); j.Text != "" || j.Changes != 0 {
			t.Errorf("a second uninstall:\n%s", j.Text)
		}
	}
	// The Python prototype of pf keeps its own files in the same folder.
	dir := home(t, map[string]string{claudeFile: mine})
	write(t, state(dir, "personas/x"), "v1")
	apply(t, dir, config.Default(), "")
	uninstall(t, dir)
	if left, _ := os.ReadDir(state(dir, "")); len(left) != 1 || text(state(dir, "personas/x")) != "v1" {
		t.Errorf("left %v", left)
	}
}

// TestUninstallAfterUpgrade: a synced file had a hook from a newer pf, which this one took for
// a change by the user. After an upgrade it is the same as pf's own, so it goes too.
func TestUninstallAfterUpgrade(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, config.Default(), "")
	os.RemoveAll(state(dir, ""))
	hooks[4].timeout = 500
	apply(t, dir, config.Default(), "").has(t, "stop           "+string(Changed))
	hooks[4].timeout = 600
	if j := apply(t, dir, config.Default(), ""); !j.keeps("claude/stop") {
		t.Error(j.Text)
	}
	if j := uninstall(t, dir); text(dir+"/"+claudeFile) != mine || len(j.Left()) != 0 {
		t.Errorf("got\n%s\n%s", j.Text, text(dir+"/"+claudeFile))
	}
}

// TestUninstallAfterSaves: an app saves the file between and after the applies.
func TestUninstallAfterSaves(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: "{\n  \"hooks\": {}\n}\n"})
	save := func(key string) {
		old := text(dir + "/" + claudeFile)
		write(t, dir+"/"+claudeFile, strings.Replace(old, "{\n", "{\n  \""+key+"\": 1,\n", 1))
	}
	apply(t, dir, config.Default(), "")
	save("a")
	hooks[4].timeout = 700
	apply(t, dir, config.Default(), "")
	hooks[4].timeout = 600
	saved := text(dir + "/" + claudeFile)
	uninstall(t, dir)
	if now := text(dir + "/" + claudeFile); now != "{\n  \"a\": 1,\n  \"hooks\": {}\n}\n" {
		t.Errorf("got\n%s\nfrom\n%s", now, saved)
	}
	apply(t, dir, config.Default(), "")
	save("b")
	uninstall(t, dir)
	if now := text(dir + "/" + claudeFile); now != "{\n  \"b\": 1,\n  \"a\": 1,\n  \"hooks\": {}\n}\n" {
		t.Errorf("got\n%s", now)
	}
}

// TestUninstallChangedHook: a hook that the user changed stays, unless pf wrote over it.
func TestUninstallChangedHook(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, hooksOnly, "")
	changed := strings.Replace(text(dir+"/"+claudeFile), `"timeout": 600`, `"timeout": 601`, 1)
	write(t, dir+"/"+claudeFile, changed)
	apply(t, dir, hooksOnly, "")
	j, _ := Remove(dir)
	if j.has(t, "stop           "+string(Changed)); j.Changes != len(hooks)-1 {
		t.Errorf("got\n%s", j.Text)
	}
	apply(t, dir, hooksOnly, "claude/stop")
	last := text(state(dir, lastFile))
	for n := 1; cut(t, n, func() (*Job, error) { return Remove(dir) }) && open(t, dir) != ""; n++ {
		if undo(t, dir); text(state(dir, lastFile)) != last { // it has the only copy of the user's hook
			t.Fatalf("stop %d: the record of the last run is gone", n)
		}
	}
	uninstall(t, dir)
	if now := text(dir + "/" + claudeFile); now != mine {
		t.Errorf("got\n%s", now)
	}
	// The same when the uninstall has to skip another file.
	apply(t, dir, both, "")
	last = text(state(dir, lastFile))
	write(t, dir+"/"+codexFile, "{")
	for n := 1; cut(t, n, func() (*Job, error) { return Remove(dir) }) && open(t, dir) != ""; n++ {
		if undo(t, dir); text(state(dir, lastFile)) != last {
			t.Fatalf("a file skipped, stop %d: the record of the last run is gone", n)
		}
	}
	os.RemoveAll(dir + "/.codex")
	uninstall(t, dir)
	// The user's empty list stays, also when pf writes over a changed hook in it.
	write(t, dir+"/"+claudeFile, `{"hooks": {"Stop": [ ]}}`)
	apply(t, dir, hooksOnly, "")
	write(t, dir+"/"+claudeFile, strings.Replace(text(dir+"/"+claudeFile), "600", "601", 1))
	if j := apply(t, dir, hooksOnly, "claude/stop"); j.Changes != 1 {
		t.Errorf("got\n%s", j.Text)
	}
	uninstall(t, dir)
	if now := text(dir + "/" + claudeFile); strings.Join(strings.Fields(now), "") != `{"hooks":{"Stop":[]}}` {
		t.Errorf("got\n%s", now)
	}
	write(t, dir+"/"+claudeFile, mine)
	apply(t, dir, hooksOnly, "")
	write(t, dir+"/"+claudeFile, changed)
	cut(t, 2, func() (*Job, error) { return Remove(dir) }) // the rest of the run does not name the hook
	if left := resume(t, dir).Left(); len(left) != 1 || left[0] != dir+"/"+claudeFile {
		t.Errorf("left %v", left)
	}
	if now := text(dir + "/" + claudeFile); strings.Count(now, "pf hook") != 1 || !strings.Contains(now, "601") {
		t.Errorf("got\n%s", now)
	}
	if left := uninstall(t, dir).Left(); len(left) != 1 { // now without a note
		t.Errorf("left %v", left)
	}
}

// TestUninstallMovedFile: the user moved the file to their dotfiles and linked it.
func TestUninstallMovedFile(t *testing.T) {
	for before, want := range map[string]string{mine: mine, "": "{}\n"} { // "" is no file
		dir := home(t, map[string]string{claudeFile: before, "dotfiles/x": ""})
		if before == "" {
			os.RemoveAll(dir + "/.claude")
		}
		apply(t, dir, config.Config{Harnesses: config.Names{"claude"}}, "")
		os.Rename(dir+"/"+claudeFile, dir+"/dotfiles/s.json")
		os.Symlink("../dotfiles/s.json", dir+"/"+claudeFile)
		uninstall(t, dir).has(t, "the real file is ~/dotfiles/s.json")
		if now := text(dir + "/" + claudeFile); now != want {
			t.Errorf("got %q, not %q", now, want)
		}
	}
}

// TestMovedThenApplied: the same, with an apply in between.
func TestMovedThenApplied(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	dir := home(t, map[string]string{"dotfiles/x": ""})
	apply(t, dir, claude, "")
	os.Rename(dir+"/"+claudeFile, dir+"/dotfiles/s.json")
	os.Symlink("../dotfiles/s.json", dir+"/"+claudeFile)
	apply(t, dir, claude, "")
	uninstall(t, dir)
	if now := text(dir + "/" + claudeFile); now != "{}\n" {
		t.Errorf("got %q", now)
	}
}

// TestSwitchedLink: the user points the link at another profile, and back. pf knows both files.
func TestSwitchedLink(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	for _, back := range []bool{false, true} {
		dir := home(t, map[string]string{"a.json": mine, "b.json": loose, ".claude/x": ""})
		link := func(name string) {
			os.Remove(dir + "/" + claudeFile)
			os.Symlink("../"+name, dir+"/"+claudeFile)
		}
		link("a.json")
		apply(t, dir, claude, "")
		link("b.json")
		if j := apply(t, dir, claude, ""); j.Changes != len(hooks) {
			t.Errorf("got\n%s", j.Text)
		}
		if back {
			link("a.json")
		}
		if j := uninstall(t, dir); j.Changes != 2*len(hooks) {
			t.Errorf("got\n%s", j.Text)
		}
		if a, b := text(dir+"/a.json"), text(dir+"/b.json"); a != mine || b != loose {
			t.Errorf("back %v: got\n%s\n%s", back, a, b)
		}
	}
}

// TestTwoLinks: two of a harness's folders lead to one file.
func TestTwoLinks(t *testing.T) {
	for _, folders := range [][]string{{"a", "z"}, {"z", "a"}} { // both orders keep the first text
		dir := home(t, map[string]string{"real.json": `{"hooks":{"Stop":[ ]},"theme":"dark"}`, "a/x": "", "z/x": ""})
		cfg := config.Config{Harnesses: config.Names{"claude"}}
		for _, folder := range folders {
			os.Symlink("../real.json", dir+"/"+folder+"/settings.json")
			t.Setenv("CLAUDE_CONFIG_DIR", dir+"/"+folder)
			apply(t, dir, cfg, "")
		}
		if j := uninstall(t, dir); j.Changes != len(hooks) || text(dir+"/real.json") != `{"hooks":{"Stop":[ ]},"theme":"dark"}` {
			t.Errorf("%v: got\n%s\n%s", folders, j.Text, text(dir+"/real.json"))
		}
	}
}

// TestUninstallWithoutNotes: the file came from another machine, or pf's own folder is gone.
// Another machine or profile can have a newer pf than the notes are from.
func TestUninstallOldNotes(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	defer func() { hooks[4].timeout = 600 }()
	for _, before := range []string{mine, ""} { // "" is no file
		dir := home(t, map[string]string{claudeFile: before})
		if before == "" {
			os.RemoveAll(dir + "/.claude")
		}
		hooks[4].timeout = 500
		apply(t, dir, claude, "")
		hooks[4].timeout = 600
		write(t, dir+"/"+claudeFile, strings.Replace(text(dir+"/"+claudeFile), "500", "600", 1)) // the sync
		if j := uninstall(t, dir); j.Changes != len(hooks) || text(dir+"/"+claudeFile) != before || len(j.Left()) != 0 {
			t.Errorf("got\n%s\n%s", j.Text, text(dir+"/"+claudeFile))
		}
	}
	// Two profiles share a file, and only one of them has seen the later versions.
	dir := home(t, map[string]string{claudeFile: mine, ".a/x": ""})
	os.Symlink("../"+claudeFile, dir+"/.a/settings.json")
	hooks[4].timeout = 400
	for _, folder := range []string{"/.a", "/.claude", "/.claude"} {
		t.Setenv("CLAUDE_CONFIG_DIR", dir+folder)
		apply(t, dir, claude, "")
		if folder == "/.claude" {
			hooks[4].timeout = 500
		}
	}
	hooks[4].timeout = 600
	if j := uninstall(t, dir); j.Changes != len(hooks) || text(dir+"/"+claudeFile) != mine {
		t.Errorf("got\n%s\n%s", j.Text, text(dir+"/"+claudeFile))
	}
}

// pf made the file, and the user has moved it since. So it is theirs, and stays.
func TestUninstallMovedFolder(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	for _, again := range []bool{false, true} {
		dir := home(t, map[string]string{"dotfiles/x": ""})
		apply(t, dir, claude, "")
		os.Rename(dir+"/.claude", dir+"/dotfiles/claude")
		os.Symlink("dotfiles/claude", dir+"/.claude")
		if again {
			apply(t, dir, claude, "")
		}
		if uninstall(t, dir); text(dir+"/"+claudeFile) != "{}\n" {
			t.Errorf("again %v: got %q", again, text(dir+"/"+claudeFile))
		}
	}
}

// A link that moves to a copy of the file keeps what the user did to the hooks.
func TestLinkToCopy(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	dir := home(t, map[string]string{"a.json": mine, "b.json": loose, ".claude/x": ""})
	link := func(name string) {
		os.Remove(dir + "/" + claudeFile)
		os.Symlink("../"+name, dir+"/"+claudeFile)
	}
	link("a.json")
	apply(t, dir, claude, "")
	without, err := put(text(dir+"/a.json"), "guard", nil, mine)
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir+"/a.json", without)
	write(t, dir+"/c.json", without)
	link("c.json")
	apply(t, dir, claude, "").has(t, "guard          "+string(Gone))
	link("b.json")
	apply(t, dir, claude, "")
	undo(t, dir)
	link("a.json")
	apply(t, dir, claude, "").has(t, "guard          "+string(Gone))
	// A harness that leaves the settings also leaves the files that the link had led to.
	apply(t, dir, config.Config{}, "")
	if a, b, c := text(dir+"/a.json"), text(dir+"/b.json"), text(dir+"/c.json"); a != mine || b != loose || c != mine {
		t.Errorf("got\n%s\n%s\n%s", a, b, c)
	}
}

// An uninstall names each file that still calls pf, also one that a link no longer leads to.
func TestLeftBehindLink(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	dir := home(t, map[string]string{"a.json": mine, "b.json": loose, ".claude/x": ""})
	os.Symlink("../a.json", dir+"/"+claudeFile)
	apply(t, dir, claude, "")
	write(t, dir+"/a.json", strings.Replace(text(dir+"/a.json"), "600", "601", 1))
	os.Remove(dir + "/" + claudeFile)
	os.Symlink("../b.json", dir+"/"+claudeFile)
	apply(t, dir, claude, "")
	if left := uninstall(t, dir).Left(); len(left) != 1 || filepath.Base(left[0]) != "a.json" {
		t.Errorf("got %v", left)
	}
}

// The user moves to dotfiles after they installed pf: a link to a file that pf has not seen.
func TestSwitchToDotfiles(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	dir := home(t, map[string]string{claudeFile: mine, "dots/s.json": loose})
	apply(t, dir, claude, "")
	os.Rename(dir+"/"+claudeFile, dir+"/old.json")
	os.Symlink("../dots/s.json", dir+"/"+claudeFile)
	if j := apply(t, dir, claude, ""); j.Changes != len(hooks) {
		t.Errorf("got\n%s", j.Text)
	}
	if uninstall(t, dir); text(dir+"/dots/s.json") != loose {
		t.Errorf("got\n%s", text(dir+"/dots/s.json"))
	}
}

// pf made a file, and a second profile links to it.
func TestLinkToOurFile(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	for _, folder := range []string{"/.a", "/.z"} { // before and after .claude
		dir := home(t, map[string]string{folder + "/x": ""})
		apply(t, dir, claude, "")
		os.Symlink("../"+claudeFile, dir+folder+"/settings.json")
		t.Setenv("CLAUDE_CONFIG_DIR", dir+folder)
		apply(t, dir, claude, "")
		if uninstall(t, dir); text(dir+folder+"/settings.json") != "{}\n" {
			t.Errorf("%s: got %q", folder, text(dir+folder+"/settings.json"))
		}
		t.Setenv("CLAUDE_CONFIG_DIR", "")
	}
}

// Two profiles share a file and take turns, each time with a newer pf.
func TestTurnsWithUpgrades(t *testing.T) {
	defer func() { hooks[4].timeout = 600 }()
	claude := config.Config{Harnesses: config.Names{"claude"}}
	dir := home(t, map[string]string{claudeFile: mine, ".work/x": ""})
	os.Symlink("../"+claudeFile, dir+"/.work/settings.json")
	for i, folder := range []string{"/.claude", "/.work", "/.claude"} {
		t.Setenv("CLAUDE_CONFIG_DIR", dir+folder)
		hooks[4].timeout = 400 + 100*i
		if j := apply(t, dir, claude, ""); i > 0 {
			j.has(t, "stop           "+string(Update))
		}
	}
	if j := uninstall(t, dir); j.Changes != len(hooks) || text(dir+"/"+claudeFile) != mine {
		t.Errorf("got\n%s\n%s", j.Text, text(dir+"/"+claudeFile))
	}
}

// The user merges two profiles: a link to the first file takes the place of the second one.
// The second folder sorts first, so its note wins if the two fit the file equally well.
func TestMergedProfiles(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	first := "{\"hooks\": {}, \"theme\": \"dark\"}\n"
	dir := home(t, map[string]string{claudeFile: first, ".a/settings.json": `{"hooks":{"Stop":[]}}`})
	for i, folder := range []string{"/.claude", "/.a", "/.a"} {
		if i == 2 {
			os.Remove(dir + "/.a/settings.json")
			os.Symlink("../"+claudeFile, dir+"/.a/settings.json")
		}
		t.Setenv("CLAUDE_CONFIG_DIR", dir+folder)
		apply(t, dir, claude, "")
	}
	if uninstall(t, dir); text(dir+"/"+claudeFile) != first {
		t.Errorf("got\n%s", text(dir+"/"+claudeFile))
	}
}

// A cut-off uninstall that had not reached the file does not take the user's edits for its own.
func TestEditsBeforeResume(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, config.Default(), "")
	cut(t, 1, func() (*Job, error) { return Remove(dir) })
	four, err := put(text(dir+"/"+claudeFile), "stop", nil, mine)
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir+"/"+claudeFile, four)
	cut(t, 2, func() (*Job, error) { return Resume(dir) }) // the new texts, and the file
	if now := text(dir + "/" + claudeFile); now != mine {
		t.Fatalf("the test stopped too early:\n%s", now)
	}
	if undo(t, dir); text(dir+"/"+claudeFile) != four {
		t.Errorf("got\n%s", text(dir+"/"+claudeFile))
	}
	// pf cannot add a hook to a null, and an uninstall does not have to.
	cut(t, 1, func() (*Job, error) { return Remove(dir) })
	three, err := put(four, "guard", nil, mine)
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir+"/"+claudeFile, strings.Replace(three, `"hooks": {`, `"hooks": {"PreToolUse": null,`, 1))
	if resume(t, dir); len(find(text(dir+"/"+claudeFile), "")) != 0 || open(t, dir) != "" {
		t.Errorf("got\n%s", text(dir+"/"+claudeFile))
	}
}

// The user moves a linked file, leaves a link in its place, and points the first link elsewhere.
func TestMovedAndSwitched(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	for _, unreadable := range []bool{false, true} {
		if unreadable && os.Getuid() == 0 {
			continue
		}
		dir := home(t, map[string]string{"a.json": mine, "b.json": loose, ".claude/x": ""})
		os.Symlink("../a.json", dir+"/"+claudeFile)
		apply(t, dir, claude, "")
		if unreadable {
			os.Chmod(dir+"/a.json", 0)
		} else {
			os.Rename(dir+"/a.json", dir+"/c.json")
			os.Symlink("c.json", dir+"/a.json")
		}
		os.Remove(dir + "/" + claudeFile)
		os.Symlink("../b.json", dir+"/"+claudeFile)
		apply(t, dir, claude, "")
		os.Chmod(dir+"/a.json", 0o600)
		uninstall(t, dir)
		if a, b := text(dir+"/a.json"), text(dir+"/b.json"); a != mine || b != loose {
			t.Errorf("unreadable %v: got\n%s\n%s", unreadable, a, b)
		}
	}
}

// Two links to one file have two notes. The one for the file as it is now wins.
func TestBestNote(t *testing.T) {
	hook := func(i int) *Hook { return harnesses[0].want(i) }
	now, err := put(mine, "stop", hook(4), "")
	if err != nil {
		t.Fatal(err)
	}
	older := mine
	exact := &Note{With: &now, Hooks: map[string]*Hook{"stop": hook(4)}}
	part := &Note{With: &older, Hooks: map[string]*Hook{"stop": hook(4), "guard": hook(0)}}
	none := &Note{With: &older, Hooks: map[string]*Hook{"guard": hook(0)}}
	for _, pair := range [][2]*Note{{exact, part}, {exact, none}, {part, none}, {exact, nil}} {
		if best(now, pair[0], pair[1]) != pair[0] || pair[1] != nil && best(now, pair[1], pair[0]) != pair[0] {
			t.Errorf("the wrong one of %v", pair)
		}
	}
}

// The first folder of a moved file is pf's to remove only while the file is in it.
func TestMovedFileKeepsFolder(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	dir := home(t, map[string]string{"x": ""})
	apply(t, dir, claude, "")
	os.Mkdir(dir+"/dots", 0o755)
	os.Rename(dir+"/"+claudeFile, dir+"/dots/s.json")
	os.Symlink("../dots/s.json", dir+"/"+claudeFile)
	apply(t, dir, claude, "")
	note, _, err := loadNotes(dir)
	if err != nil || note[dir+"/"+claudeFile].NewFolder {
		t.Errorf("pf takes the user's folder for its own: %v", err)
	}
}

// An app wrote a null where one of pf's hooks was. The other hooks still go.
func TestNullEvent(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	dir := home(t, map[string]string{claudeFile: "{}"})
	apply(t, dir, claude, "")
	without, err := put(text(dir+"/"+claudeFile), "guard", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	null := strings.Replace(without, `"hooks": {`, `"hooks": {"PreToolUse": null,`, 1)
	if null == without {
		t.Fatal(without)
	}
	write(t, dir+"/"+claudeFile, null)
	if undo(t, dir); len(find(text(dir+"/"+claudeFile), "")) != 0 || open(t, dir) != "" {
		t.Errorf("got\n%s", text(dir+"/"+claudeFile))
	}
}

func TestUninstallWithoutNotes(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine, codexFile: "{}"})
	apply(t, dir, config.Config{Harnesses: config.Names{"claude"}}, "")
	os.RemoveAll(state(dir, ""))
	if j := uninstall(t, dir); j.Changes != len(hooks) || strings.Contains(j.Text, "Codex") || text(dir+"/"+claudeFile) != mine {
		t.Errorf("got\n%s\n%s", j.Text, text(dir+"/"+claudeFile))
	}
	// Then pf cannot know whether it made the file, so the file stays.
	for _, applied := range []bool{false, true} {
		apply(t, dir, config.Config{Harnesses: config.Names{"codex"}}, "")
		os.RemoveAll(state(dir, ""))
		if applied {
			apply(t, dir, config.Default(), "claude/stop")
			apply(t, dir, config.Config{Harnesses: config.Names{"codex"}}, "")
		}
		uninstall(t, dir)
		if now := text(dir + "/" + codexFile); strings.TrimSpace(now) != "{}" {
			t.Errorf("got %q", now)
		}
	}
}

// TestUninstallNewerHook: an older pf also takes out a hook that it does not know.
func TestUninstallNewerHook(t *testing.T) {
	for _, between := range []bool{false, true} {
		dir := home(t, map[string]string{claudeFile: mine})
		apply(t, dir, config.Default(), "")
		write(t, dir+"/"+claudeFile, strings.Replace(text(dir+"/"+claudeFile), "dark", "light", 1))
		all := hooks
		hooks = hooks[:4]
		defer func() { hooks = all }()
		if between {
			apply(t, dir, config.Default(), "")
		}
		uninstall(t, dir)
		hooks = all
		if now := text(dir + "/" + claudeFile); now != strings.Replace(mine, "dark", "light", 1) {
			t.Errorf("got\n%s", now)
		}
	}
}

// TestForgetUnwritable: the folder is read-only by now, so the write fails.
func TestForgetUnwritable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, both, "")
	os.Chmod(dir+"/.claude", 0o500)
	defer os.Chmod(dir+"/.claude", 0o700)
	j, _ := Undo(dir)
	if err := j.Do(); err == nil || open(t, dir) != Rollback {
		t.Fatalf("wrote it: %v", err)
	}
	j, _ = Undo(dir)
	j.Forget = true
	if err := j.Do(); err != nil || j.GaveUp == nil || open(t, dir) != "" {
		t.Errorf("%v, gave up: %v, open %q", err, j.GaveUp, open(t, dir))
	}
	if _, err := os.Stat(dir + "/.codex"); err == nil {
		t.Error("Codex is not undone")
	}
}

// TestSkippedUninstall: the other files go, and the next uninstall gets the last one.
func TestSkippedUninstall(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, both, "")
	ours := text(dir + "/" + claudeFile)
	write(t, dir+"/"+claudeFile, "{")
	uninstall(t, dir).has(t, "skipped")
	uninstall(t, dir).has(t, "skipped") // nothing else to do
	apply(t, dir, both, "")
	write(t, dir+"/"+codexFile, "{")
	if uninstall(t, dir); text(state(dir, lastFile)) == "" {
		t.Error("an uninstall that did nothing removed the record of the last run")
	}
	os.RemoveAll(dir + "/.codex")
	uninstall(t, dir)
	if _, err := os.Stat(dir + "/.codex"); err == nil {
		t.Error("Codex's folder stayed")
	}
	write(t, dir+"/"+claudeFile, ours)
	apply(t, dir, both, "")
	write(t, dir+"/"+claudeFile, "{")
	cut(t, 2, func() (*Job, error) { return Remove(dir) })
	write(t, dir+"/"+claudeFile, ours)
	if j := resume(t, dir); !j.More || strings.Contains(j.Text, "Claude") {
		t.Errorf("the rest of a cut-off uninstall: more %v\n%s", j.More, j.Text)
	}
	if j := uninstall(t, dir); j.More || text(dir+"/"+claudeFile) != mine {
		t.Errorf("got\n%s", text(dir+"/"+claudeFile))
	}
}

// TestHarnessLeavesSettings: its hooks go with the next apply, and a rollback brings them back.
func TestHarnessLeavesSettings(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine, codexFile: loose})
	apply(t, dir, both, "")
	after := tree(t, dir)
	only := config.Config{Harnesses: config.Names{"claude"}}
	j := apply(t, dir, only, "")
	if j.has(t, "hooks.json (not in your settings any more)"); j.Changes != len(hooks) || text(dir+"/"+codexFile) != loose {
		t.Errorf("got\n%s", j.Text)
	}
	undo(t, dir)
	same(t, "undone", tree(t, dir), after)
	apply(t, dir, only, "")
	if j := apply(t, dir, only, ""); j.Changes != 0 || strings.Contains(j.Text, "Codex") {
		t.Errorf("again:\n%s", j.Text)
	}
	if j := apply(t, dir, config.Config{}, "claude/stop"); j.Changes != 0 {
		t.Errorf("--overwrite did something else:\n%s", j.Text)
	}
	if j := apply(t, dir, both, ""); j.Changes != len(hooks) {
		t.Errorf("back in the settings:\n%s", j.Text)
	}
	if j := apply(t, dir, config.Config{}, ""); j.Changes != 2*len(hooks) || j.Calls || text(dir+"/"+claudeFile) != mine {
		t.Errorf("no harness:\n%s", j.Text)
	}
	// With auto, a harness that pf does not find now is not one that the user took out.
	apply(t, dir, both, "")
	t.Setenv("CODEX_HOME", dir+"/elsewhere")
	if j := apply(t, dir, hooksOnly, ""); j.Changes != 0 || !strings.Contains(text(dir+"/"+codexFile), "pf hook") {
		t.Errorf("auto:\n%s", j.Text)
	}
}

// TestHookOutBetween: an apply is cut off, and the user takes one hook out. The rollback of the
// finished run takes out the others, also those of the first try.
func TestHookOutBetween(t *testing.T) {
	for n := 1; n < 4; n++ {
		dir := home(t, map[string]string{claudeFile: mine})
		cut(t, n, func() (*Job, error) { return Plan(dir, config.Default(), "") })
		now, err := put(text(dir+"/"+claudeFile), "guard", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		write(t, dir+"/"+claudeFile, now)
		resume(t, dir)
		undo(t, dir)
		if now := text(dir + "/" + claudeFile); now != mine {
			t.Errorf("stop %d: got\n%s", n, now)
		}
	}
}

// TestNoSurpriseDelete: an app empties the file after the plan showed only edits.
func TestNoSurpriseDelete(t *testing.T) {
	dir := home(t, map[string]string{".claude/x": ""})
	apply(t, dir, config.Default(), "")
	ours := text(dir + "/" + claudeFile)
	write(t, dir+"/"+claudeFile, strings.Replace(ours, "{", "{\n  \"theme\": \"dark\",", 1))
	j, _ := Undo(dir)
	write(t, dir+"/"+claudeFile, ours)
	if err := j.Do(); err == nil || !strings.Contains(err.Error(), "did not show") || text(dir+"/"+claudeFile) != ours {
		t.Errorf("got %v\n%s", err, text(dir+"/"+claudeFile))
	}
	undo(t, dir).has(t, "deletes it")
}

// TestSkippedResume: pf must not note a hook that it never wrote, or it would take the hook
// for one that the user took out.
func TestSkippedResume(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	j, _ := Plan(dir, both, "")
	j.step = func() { panic("stop") }
	func() {
		defer func() { recover() }()
		j.Do()
	}()
	write(t, dir+"/"+claudeFile, mine[1:])
	do(t, func() (*Job, error) { return Resume(dir) }).has(t, "skipped")
	write(t, dir+"/"+claudeFile, mine)
	if j := apply(t, dir, both, ""); strings.Count(j.Text, " add\n") != len(hooks) || j.count(Present) != len(hooks) {
		t.Errorf("got\n%s", j.Text)
	}
}

func TestRollbackKeepsYourChange(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, hooksOnly, "")
	write(t, dir+"/"+claudeFile, strings.Replace(text(dir+"/"+claudeFile), `"timeout": 10`, `"timeout": 11`, 1))
	undo(t, dir).has(t, fmt.Sprintf("%-13s  %s", "guard", Changed), "stop           take out")
	if now := text(dir + "/" + claudeFile); strings.Count(now, "pf hook") != 1 || !strings.Contains(now, `"timeout": 11`) {
		t.Errorf("got\n%s", now)
	}
	// The user emptied a file that pf made. The plan has nothing to take out, so it stays.
	dir = home(t, map[string]string{".claude/x": ""})
	apply(t, dir, hooksOnly, "")
	write(t, dir+"/"+claudeFile, "{}")
	if j := undo(t, dir); j.Changes != 0 || strings.Contains(j.Text, "deletes") || text(dir+"/"+claudeFile) != "{}" {
		t.Errorf("got\n%s", j.Text)
	}
	// A file that was {} is not pf's to delete, whatever happened to it in between.
	dir = home(t, map[string]string{claudeFile: "{}"})
	apply(t, dir, hooksOnly, "")
	write(t, dir+"/"+claudeFile, text(dir+"/"+claudeFile)+"\n")
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); strings.TrimSpace(now) != "{}" {
		t.Errorf("got %q", now)
	}
}

func TestTakenOutStaysOut(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, hooksOnly, "")
	write(t, dir+"/"+claudeFile, mine)
	if j := apply(t, dir, hooksOnly, ""); j.Changes != 0 || strings.Count(j.Text, string(Gone)) != len(hooks) {
		t.Errorf("got\n%s", j.Text)
	}
	apply(t, dir, hooksOnly, "claude/stop")
	if now := text(dir + "/" + claudeFile); strings.Count(now, "pf hook") != 1 {
		t.Errorf("got\n%s", now)
	}
	// Without the file, it is a new setup.
	os.RemoveAll(dir + "/.claude")
	if j := apply(t, dir, both, ""); j.Changes != 2*len(hooks) {
		t.Errorf("got\n%s", j.Text)
	}
}

// TestNewerPf: a hook from an older pf that the user left alone gets the new version.
func TestNewerPf(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	hooks[4].timeout = 500
	defer func() { hooks[4].timeout = 600 }()
	apply(t, dir, config.Default(), "")
	old := text(dir + "/" + claudeFile)
	hooks[4].timeout = 600
	if j := apply(t, dir, config.Default(), ""); j.Changes != 1 {
		t.Errorf("got\n%s", j.Text)
	}
	if now := text(dir + "/" + claudeFile); now != strings.Replace(old, "500", "600", 1) {
		t.Errorf("got\n%s", now)
	}
	undo(t, dir).has(t, "stop           "+string(PutBack))
	if text(dir+"/"+claudeFile) != old {
		t.Errorf("undone:\n%s", text(dir+"/"+claudeFile))
	}
	// The same with a file that came from another machine, so this one has no note of it.
	os.Remove(state(dir, notesFile))
	hooks[4].timeout = 500
	apply(t, dir, config.Default(), "")
	hooks[4].timeout = 600
	if j := apply(t, dir, config.Default(), ""); j.Changes != 1 {
		t.Errorf("from another machine:\n%s", j.Text)
	}
}

// TestTwice: with two copies of a hook, pf cannot know which one is meant.
func TestTwice(t *testing.T) {
	const stop = `{"hooks": [{"type": "command", "command": "~/.local/bin/pf hook stop --agent claude"}]}`
	dir := home(t, map[string]string{claudeFile: `{"hooks": {"Stop": [` + stop + ", " + stop + `]}}`})
	for only, changes := range map[string]int{"": len(hooks) - 1, "claude/stop": 0} {
		j, err := Plan(dir, hooksOnly, only)
		if err != nil || j.Changes != changes {
			t.Errorf("%d changes, %v", j.Changes, err)
		}
		j.has(t, "stop           "+string(Multiple))
	}
}

// TestSharedGroup: another tool put its hook in our group.
func TestSharedGroup(t *testing.T) {
	dir := home(t, map[string]string{".claude/x": ""})
	apply(t, dir, hooksOnly, "")
	const other = `{"type": "command", "command": "other"}, `
	write(t, dir+"/"+claudeFile, strings.Replace(text(dir+"/"+claudeFile), `"hooks": [`, `"hooks": [`+other, 1))
	if j := apply(t, dir, hooksOnly, ""); j.Changes != 0 || j.count(Present) != len(hooks) {
		t.Errorf("got\n%s", j.Text)
	}
	hooks[0].timeout = 20 // a newer pf
	defer func() { hooks[0].timeout = 10 }()
	apply(t, dir, hooksOnly, "")
	if now := text(dir + "/" + claudeFile); !strings.Contains(now, `"other"`) || !strings.Contains(now, `"timeout": 20`) {
		t.Errorf("updated:\n%s", now)
	}
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); !strings.Contains(now, `"other"`) || !strings.Contains(now, `"timeout": 10`) {
		t.Errorf("undone:\n%s", now)
	}
	hooks[0].timeout = 10

	dir = home(t, map[string]string{".claude/x": ""})
	apply(t, dir, hooksOnly, "")
	write(t, dir+"/"+claudeFile, strings.Replace(text(dir+"/"+claudeFile), `"hooks": [`, `"hooks": [`+other, 1))
	undo(t, dir)
	var file any
	json.Unmarshal([]byte(text(dir+"/"+claudeFile)), &file)
	if got := fmt.Sprint(file); got != "map[hooks:map[PreToolUse:[map[hooks:[map[command:other type:command]]]]]]" {
		t.Errorf("got %s", got)
	}
}

func TestPlanChoosesHarnesses(t *testing.T) {
	dir := home(t, map[string]string{".claude/x": "", "elsewhere/x": ""})
	for want, names := range map[string]config.Names{"claude": {"auto"}, "": {}, "codex": {"codex"}, "claude codex": {"auto", "codex"}} {
		j, err := Plan(dir, config.Config{Harnesses: names}, "")
		if err != nil || strings.Contains(j.Text, "Claude") != strings.Contains(want, "claude") ||
			strings.Contains(j.Text, "Codex:") != strings.Contains(want, "codex") {
			t.Errorf("%v: %v\n%s", names, err, j.Text)
		}
	}
	t.Setenv("CODEX_HOME", dir+"/elsewhere")
	j, _ := Plan(dir, config.Default(), "")
	j.has(t, "Codex: ~/elsewhere/hooks.json")
	t.Setenv("CLAUDE_CONFIG_DIR", dir+"/elsewhere")
	j, _ = Plan(dir, config.Default(), "")
	j.has(t, "Claude Code: ~/elsewhere/settings.json")
	if same := tree(t, dir); len(same) != 5 {
		t.Errorf("the plan wrote something: %v", same)
	}
}

func TestLinksAndBrokenFiles(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: "{ // mine\n}", "dotfiles/hooks.json": "{}\n", ".codex/x": ""})
	os.Symlink("../dotfiles/hooks.json", dir+"/"+codexFile)
	j := apply(t, dir, config.Default(), "")
	j.has(t, "skipped: it is not valid JSON", "~/.codex/hooks.json (the real file is ~/dotfiles/hooks.json)")
	link, _ := os.Readlink(dir + "/" + codexFile)
	if !j.Skipped || link != "../dotfiles/hooks.json" || !strings.Contains(text(dir+"/dotfiles/hooks.json"), "pf hook") ||
		text(dir+"/"+claudeFile) != "{ // mine\n}" {
		t.Errorf("link %q\n%s", link, text(dir+"/dotfiles/hooks.json"))
	}
	// The link moves. pf leaves the file it leads to now alone, and undoes the run when it is back.
	write(t, dir+"/new.json", "{}")
	os.Remove(dir + "/" + codexFile)
	os.Symlink("../new.json", dir+"/"+codexFile)
	undo(t, dir).has(t, "now leads to")
	if text(dir+"/new.json") != "{}" || open(t, dir) != Rollback {
		t.Error("the rollback ended, or changed another file")
	}
	os.Remove(dir + "/" + codexFile)
	os.Symlink("../dotfiles/hooks.json", dir+"/"+codexFile)
	write(t, dir+"/dotfiles/.pf-write-1", "a write that was killed")
	undo(t, dir)
	if left, _ := os.ReadDir(dir + "/dotfiles"); text(dir+"/dotfiles/hooks.json") != "{}\n" || len(left) != 1 {
		t.Errorf("undone: %v\n%s", left, text(dir+"/dotfiles/hooks.json"))
	}
	os.Remove(dir + "/" + codexFile)
	os.Symlink("../new.json", dir+"/"+codexFile)
	os.Remove(dir + "/new.json")
	j, _ = Plan(dir, config.Default(), "")
	j.has(t, "links to a file that is not there")

	os.RemoveAll(dir + "/.codex")
	os.Symlink("later", dir+"/.codex") // such as a disk that is not there now
	j, _ = Plan(dir, both, "")
	j.has(t, "links to a folder that is not there")
	os.Remove(dir + "/.codex")
	os.Symlink("dotfiles", dir+"/.codex") // a new file behind a linked folder
	os.Remove(dir + "/dotfiles/hooks.json")
	j, _ = Plan(dir, config.Default(), "")
	j.has(t, "~/.codex/hooks.json (new file) (the real file is ~/dotfiles/hooks.json)")
}

// TestLinkedHome: a home folder behind a link is no news, as macOS has for temporary folders.
func TestLinkedHome(t *testing.T) {
	dir := home(t, map[string]string{"real/" + claudeFile: "{}\n"})
	os.Symlink("real", dir+"/link")
	j, _ := Plan(dir+"/link", config.Default(), "")
	j.has(t, "Claude Code: ~/.claude/settings.json\n")
}

// TestBrokenRecord: pf must not guess when its own files are damaged or too new.
func TestBrokenRecord(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, config.Default(), "")
	write(t, dir+"/"+claudeFile, "{ broken")
	undo(t, dir).has(t, "skipped: it is not valid JSON")
	os.Remove(state(dir, runFile))
	for file, content := range map[string]string{lastFile: `{"version": 2}`, notesFile: "{"} {
		write(t, state(dir, file), content)
	}
	if _, err := Undo(dir); err == nil || !strings.Contains(err.Error(), "another version") {
		t.Errorf("got %v", err)
	}
	if _, err := Plan(dir, config.Default(), ""); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("got %v", err)
	}
}

func TestReady(t *testing.T) {
	pf := t.TempDir() + "/pf"
	if out, err := exec.Command("go", "build", "-ldflags=-s -w", "-trimpath", "-o", pf, "../../cmd/pf").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	built, _ := os.ReadFile(pf)
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	another, err := os.ReadFile(strings.TrimSpace(string(root)) + "/bin/gofmt")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ program, want string }{
		"none":  {"", "not there yet"},
		"other": {"#!/bin/sh\ntouch \"$0.ran\"\n", "another program"},
		"in Go": {string(another), "another program"},
		"ours":  {string(built), ""},
	} {
		files := map[string]string{".local/bin/pf": c.program}
		if c.program == "" {
			files = nil
		}
		dir := home(t, files)
		err := Ready(dir)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(dir + "/.local/bin/pf.ran"); err == nil {
			t.Error("Ready ran the program")
		}
		if name == "ours" {
			os.Chmod(dir+"/.local/bin/pf", 0o644)
			if err := Ready(dir); err == nil || !strings.Contains(err.Error(), "chmod") {
				t.Errorf("no permission to run: %v", err)
			}
		}
	}
}

// TestNewFiles compares a first setup with testdata. A mistake there is silent: a harness
// ignores an event it does not know.
func TestNewFiles(t *testing.T) {
	dir := home(t, nil)
	apply(t, dir, both, "")
	for _, path := range []string{claudeFile, codexFile, grokFile} {
		if path == grokFile {
			apply(t, dir, only("grok"), "") // without Claude Code
		}
		if want := text("testdata/" + filepath.Base(path)); want == "" || text(dir+"/"+path) != want {
			t.Errorf("%s:\n%s", path, text(dir+"/"+path))
		}
	}
}

// Codex can be a script. When pf gives up on it, the program that it started still has the pipes.
func TestCodexHangs(t *testing.T) {
	dir := home(t, map[string]string{".codex/x": "", "bin/codex": "#!/bin/sh\n/bin/sleep 5 &\nwait\n"})
	limit := codexLimit
	codexLimit = 100 * time.Millisecond
	defer func() { codexLimit = limit }()
	j, err := Plan(dir, config.Config{Harnesses: config.Names{"codex"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if a := j.Approvals(); a.err == nil || !strings.Contains(a.err.Error(), "did not answer") || time.Since(start) > 2*time.Second {
		t.Errorf("after %v: %v", time.Since(start), a.err)
	}
}

// TestShow: the plan names what a person has to look at, and only counts the rest.
func TestShow(t *testing.T) {
	parts := func(states ...State) (out []Part) {
		for i, s := range states {
			out = append(out, Part{string(rune('a' + i)), s})
		}
		return out
	}
	file := func(name string, p []Part) File {
		return File{Harness: "claude", Title: "Claude Code", Path: "/h/" + name, Target: "/h/" + name, Parts: p}
	}
	same := file("same", parts(Present, Present))
	linked := file("linked", parts(Present))
	linked.Target = "/h/real"
	noted := file("noted", parts(Present))
	noted.Hint = "look here"
	broken := file("broken", nil)
	broken.Err = fs.ErrPermission
	text, unchanged := show("/h", []File{
		same, file("some", parts(Present, Update, Present, Changed)), file("one", parts(Add, Present)), file("out", parts(Out)), linked, noted, broken,
		file("all", parts(Add)), file("twice", parts(Shared, Multiple, Gone, Taken)),
	}, true)
	want := `Claude Code: ~/some
  b              update
  d              you changed it, so pf leaves it
                 (pf apply --overwrite claude/d puts pf's back)
  2 others stay as they are

Claude Code: ~/one
  a              add
  1 other stays as it is

Claude Code: ~/out
  a              out already

Claude Code: ~/noted
  nothing changes
  note: look here

Claude Code: ~/broken
  skipped: permission denied

Claude Code: ~/all
  a              add

Claude Code: ~/twice
  a              there already, since another harness reads the same file
  b              there more than once, so pf leaves it
  c              you took it out, so pf leaves it
                 (pf apply --overwrite claude/c puts pf's back)
  d              you have your own with this name, so pf leaves it

No change:
  Claude Code: ~/same
  Claude Code: ~/linked (the real file is ~/real)

`
	if got := text + unchanged; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestWindowsHarness: in WSL, a harness that is only in Windows is not one to set up.
func TestWindowsHarness(t *testing.T) {
	files := map[string]string{"bin/codex": "#!/bin/sh\n"}
	for _, name := range []string{"claude", "claude.cmd", "codex", "codex.cmd"} {
		files["npm/"+name] = "#!/bin/sh\n"
	}
	dir := home(t, files)
	on := wsl.On
	t.Cleanup(func() { wsl.On = on })
	wsl.On = func() bool { return true }
	t.Setenv("PATH", dir+"/npm:"+dir+"/bin")
	for _, place := range Places(dir, config.Default()) {
		if want := place.Name == "codex"; place.Found != want || place.Chosen != want {
			t.Errorf("%+v", place)
		}
	}
	if program, err := codexProgram(); program != dir+"/bin/codex" {
		t.Errorf("pf would start %q, %v", program, err)
	}
}

// TestSame: the text of two plans can be the same although they do other work.
func TestSame(t *testing.T) {
	plan := func(path, target, part string, state State) *Job {
		f := File{Harness: "claude", Title: "Claude Code", Path: "/h/skills", Target: target, Parts: []Part{{part, state}, {"other", Update}}}
		j := newJob("/h", record{}, []File{f, {Title: "Claude Code", Path: path, Target: path}})
		return j
	}
	first := plan("/h/a", "/h/skills", "unslop", Present)
	if !first.Same(plan("/h/a", "/h/skills", "unslop", Present)) {
		t.Error("a plan is not the same as itself")
	}
	skill, program := plan("/h/a", "/h/skills", "unslop", Present), plan("/h/a", "/h/skills", "unslop", Present)
	skill.record.Skills = []skillChange{{Name: "unslop", Before: content{"SKILL.md": "an older text"}}}
	program.record.Program = &programChange{}
	for what, other := range map[string]*Job{
		"another skill text": skill,
		"another program":    program,
		"another part":       plan("/h/a", "/h/skills", "correct", Present),
		"another state":      plan("/h/a", "/h/skills", "unslop", Out),
		"another file":       plan("/h/b", "/h/skills", "unslop", Present),
		"another target":     plan("/h/a", "/h/real", "unslop", Present),
	} {
		if first.Same(other) {
			t.Errorf("%s counts as the same", what)
		}
	}
}
