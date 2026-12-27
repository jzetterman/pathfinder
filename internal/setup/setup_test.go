package setup

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/hook"
)

const (
	claudeFile = ".claude/settings.json"
	codexFile  = ".codex/hooks.json"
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

// home is a new home folder with these files, and no harness on PATH.
func home(t *testing.T, files map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+"/bin")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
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

// do works out a job and carries it out.
func do(t *testing.T, build func() (*Job, error)) *Job {
	t.Helper()
	j, err := build()
	if err != nil || j == nil {
		t.Fatal(j, err)
	}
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

func (j *Job) has(t *testing.T, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(j.Text, want) {
			t.Errorf("no %q in\n%s", want, j.Text)
		}
	}
}

func TestApplyAndUndo(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine, "bin/codex": "#!/bin/sh\n"})
	before := tree(t, dir)
	j := apply(t, dir, config.Default(), "")
	if j.Changes != 10 || strings.Count(j.Text, " add\n") != 10 {
		t.Errorf("%d changes\n%s", j.Changes, j.Text)
	}
	j.has(t, "~/.codex/hooks.json (new file)", "/hooks")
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
	if j := apply(t, dir, config.Default(), ""); j.Changes != 0 || strings.Count(j.Text, "already there") != 10 {
		t.Errorf("again: %d changes\n%s", j.Changes, j.Text)
	}
	same(t, "again", tree(t, dir), after)
	for _, name := range []string{lastFile, installedFile} {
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
		if now := text(dir + "/" + claudeFile); strings.Count(now, "pf hook") != 5 || !json.Valid([]byte(now)) {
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

// TestStopAnywhere stops a run after each change on the disk, and then finishes or undoes it.
// The rollback of a finished run is stopped the same way.
func TestStopAnywhere(t *testing.T) {
	start := func() string { return home(t, map[string]string{claudeFile: mine}) } // pf makes ~/.codex
	dir := start()
	before := tree(t, dir)
	apply(t, dir, both, "")
	after := tree(t, dir)

	// cut runs the job and stops it at step n. It reports whether the job got that far.
	cut := func(n int, build func() (*Job, error)) (stopped bool) {
		j, err := build()
		if err != nil || j == nil {
			t.Fatal(j, err)
		}
		count := 0
		step = func() {
			if count++; count == n {
				panic("stop")
			}
		}
		defer func() { step = func() {}; stopped = recover() != nil }()
		if err := j.Do(); err != nil {
			t.Fatal(err)
		}
		return false
	}
	for _, way := range []string{"apply", "rollback"} {
		steps := 0
		for n := 1; ; n++ {
			run := func() (string, bool) {
				dir := start()
				if way == "apply" {
					return dir, cut(n, func() (*Job, error) { return Plan(dir, both, "") })
				}
				apply(t, dir, both, "")
				return dir, cut(n, func() (*Job, error) { return Undo(dir) })
			}
			dir, stopped := run()
			if !stopped {
				break
			}
			steps++
			name := fmt.Sprintf("%s stopped at %d", way, n)
			if !Unfinished(dir) { // the last step
				same(t, name, tree(t, dir), map[string]map[string]string{"apply": after, "rollback": before}[way])
				continue
			}
			do(t, func() (*Job, error) { return Resume(dir) })
			same(t, name+", finished", tree(t, dir), after)
			if j := apply(t, dir, both, ""); j.Changes != 0 {
				t.Errorf("%s, finished: left\n%s", name, j.Text)
			}
			undo(t, dir)
			same(t, name+", finished and undone", tree(t, dir), before)

			dir, _ = run()
			write(t, dir+"/.claude/.pf-write-1", "a write that was killed")
			undo(t, dir)
			same(t, name+", undone", tree(t, dir), before)

			// An app saves its settings its own way before the next command.
			dir, _ = run()
			var settings map[string]any
			json.Unmarshal([]byte(text(dir+"/"+claudeFile)), &settings)
			settings["theme"] = "light"
			data, _ := json.Marshal(settings)
			write(t, dir+"/"+claudeFile, string(data))
			undo(t, dir)
			var got, want map[string]any
			json.Unmarshal([]byte(text(dir+"/"+claudeFile)), &got)
			json.Unmarshal([]byte(strings.Replace(mine, "dark", "light", 1)), &want)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%s, app saved, undone:\n%v\n%v", name, got, want)
			}
		}
		if steps < 5 {
			t.Errorf("%s has only %d steps", way, steps)
		}
	}
}

// TestAppSavesDuringRun: the app writes between the plan and pf's own write.
func TestAppSavesDuringRun(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	saves := func(content string) {
		count := 0
		step = func() {
			if count++; count == 1 { // the record is on the disk, the file is not
				write(t, dir+"/"+claudeFile, content)
			}
		}
		t.Cleanup(func() { step = func() {} })
	}
	claude := config.Config{Harnesses: config.Names{"claude"}}
	saves(loose)
	apply(t, dir, claude, "")
	if now := text(dir + "/" + claudeFile); !strings.Contains(now, "light") || strings.Count(now, "pf hook") != 5 {
		t.Errorf("got\n%s", now)
	}
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); now != loose {
		t.Errorf("undone:\n%s", now)
	}
	// Now the save has a hook of ours that the plan did not show.
	saves(`{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "pf hook stop --mine"}]}]}}`)
	j, err := Plan(dir, claude, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Do(); err == nil || !strings.Contains(err.Error(), "stop is not what the plan showed") {
		t.Errorf("got %v", err)
	}
	if now := text(dir + "/" + claudeFile); strings.Count(now, "pf hook") != 1 || !Unfinished(dir) {
		t.Errorf("got\n%s", now)
	}
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); !strings.Contains(now, "--mine") || Unfinished(dir) {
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
			j.has(t, fmt.Sprintf("%-10s  %s", c.hook, Changed), "--overwrite claude/"+c.hook)
			if text(dir+"/"+claudeFile) != changed {
				t.Error("pf changed the file")
			}
			// Overwrite puts ours back, and a rollback of that gives the change back.
			if j := apply(t, dir, config.Default(), "claude/"+c.hook); j.Changes != 1 {
				t.Errorf("overwrite:\n%s", j.Text)
			}
			if j := apply(t, dir, config.Default(), ""); strings.Count(j.Text, "already there") != 5 {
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
// that cannot change a file keeps it.
func TestSkippedRollback(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, config.Default(), "")
	changed := strings.Replace(text(dir+"/"+claudeFile), `--agent claude"`, `--agent claude && my-notify"`, 5)
	write(t, dir+"/"+claudeFile, changed)
	apply(t, dir, config.Default(), "claude/stop")
	ours := text(dir + "/" + claudeFile)
	for range 2 {
		write(t, dir+"/"+claudeFile, ours[1:])
		write(t, dir+"/.claude/.pf-write-1", "a write that was killed")
		undo(t, dir).has(t, "skipped: it is not valid JSON")
		if left, _ := os.ReadDir(dir + "/.claude"); len(left) != 1 {
			t.Errorf("left: %v", left)
		}
	}
	write(t, dir+"/"+claudeFile, ours)
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); now != changed {
		t.Errorf("got\n%s", now)
	}

	// Of two files, the second rollback changes only the one that was skipped.
	dir = home(t, map[string]string{claudeFile: mine})
	apply(t, dir, both, "")
	ours = text(dir + "/" + claudeFile)
	write(t, dir+"/"+claudeFile, ours[1:])
	undo(t, dir).has(t, "hooks.json (pf made this file and deletes it)")
	write(t, dir+"/"+claudeFile, ours)
	if j, _ := Plan(dir, both, ""); strings.Count(j.Text, " add\n") != 5 || strings.Count(j.Text, string(Present)) != 5 {
		t.Errorf("got\n%s", j.Text)
	}
	if j := undo(t, dir); strings.Contains(j.Text, "Codex") || text(dir+"/"+claudeFile) != mine {
		t.Errorf("got\n%s", j.Text)
	}
	if j, _ := Undo(dir); j != nil {
		t.Errorf("still something to undo:\n%s", j.Text)
	}
}

// TestApplyKeepsPending: an apply between the two rollbacks keeps the record of the skipped
// file, also when it is cut off.
func TestApplyKeepsPending(t *testing.T) {
	claude := config.Config{Harnesses: config.Names{"claude"}}
	for _, stop := range []int{0, 1, 2, 3} {
		dir := home(t, map[string]string{claudeFile: mine})
		apply(t, dir, claude, "")
		changed := strings.Replace(text(dir+"/"+claudeFile), "--agent claude", "--agent claude && my-notify", 1)
		write(t, dir+"/"+claudeFile, changed)
		apply(t, dir, claude, "claude/stop")
		ours := text(dir + "/" + claudeFile)
		write(t, dir+"/"+claudeFile, ours[1:])
		undo(t, dir)
		if stop == 0 { // the second rollback is cut off, and the user changes their mind
			write(t, dir+"/"+claudeFile, ours)
			os.Rename(state(dir, lastFile), state(dir, runFile))
			do(t, func() (*Job, error) { return Resume(dir) }).has(t, string(Present))
		} else {
			count := 0
			step = func() {
				if count++; count == stop {
					panic("stop")
				}
			}
			func() {
				defer func() { step = func() {}; recover() }()
				apply(t, dir, both, "")
			}()
			if !Unfinished(dir) {
				t.Fatalf("not cut off at %d", stop)
			}
			do(t, func() (*Job, error) { return Resume(dir) })
			if n := strings.Count(text(dir+"/"+codexFile), "pf hook"); n != 5 {
				t.Errorf("Codex has %d hooks", n)
			}
			write(t, dir+"/"+claudeFile, ours)
		}
		undo(t, dir)
		if now := text(dir + "/" + claudeFile); now != changed {
			t.Errorf("stop %d: got\n%s", stop, now)
		}
		if _, err := os.Stat(dir + "/.codex"); err == nil {
			t.Error("Codex's folder stayed")
		}
		// pf still knows that the user changed the hook, and did not take anything out.
		if j, _ := Plan(dir, claude, ""); !strings.Contains(j.Text, "stop        "+string(Changed)) || strings.Count(j.Text, string(Present)) != 4 {
			t.Errorf("stop %d: got\n%s", stop, j.Text)
		}
	}
}

// TestSkippedCutOff: a rollback of a cut-off run skips a file. The run stays cut off, so the
// older record stays too, and an apply can still put the hooks in.
func TestSkippedCutOff(t *testing.T) {
	for _, next := range []string{"apply", "rollback"} {
		dir := home(t, map[string]string{claudeFile: mine})
		apply(t, dir, config.Default(), "")
		changed := strings.Replace(text(dir+"/"+claudeFile), "--agent claude", "--agent claude && my-notify", 1)
		write(t, dir+"/"+claudeFile, changed)
		apply(t, dir, config.Default(), "claude/stop")
		write(t, dir+"/"+codexFile, "{}")
		step = func() { panic("stop") }
		func() {
			defer func() { step = func() {}; recover() }()
			apply(t, dir, both, "")
		}()
		write(t, dir+"/"+codexFile, "{")
		undo(t, dir).has(t, "skipped")
		write(t, dir+"/"+codexFile, "{}")
		if next == "apply" {
			do(t, func() (*Job, error) { return Resume(dir) })
			if n := strings.Count(text(dir+"/"+codexFile), "pf hook"); n != 5 || Unfinished(dir) {
				t.Errorf("Codex has %d hooks", n)
			}
			continue
		}
		undo(t, dir)
		undo(t, dir)
		if now := text(dir + "/" + claudeFile); now != changed || text(dir+"/"+codexFile) != "{}" {
			t.Errorf("got\n%s", now)
		}
	}
}

// TestPendingNotes: after the second rollback, pf has no hooks in the file and knows it.
func TestPendingNotes(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, config.Default(), "")
	ours := text(dir + "/" + claudeFile)
	write(t, dir+"/"+claudeFile, ours[1:])
	undo(t, dir)
	apply(t, dir, both, "")
	write(t, dir+"/"+claudeFile, ours)
	hooks[4].timeout = 700 // until then it knows its hooks, so a newer pf can update them
	j, _ := Plan(dir, config.Config{Harnesses: config.Names{"claude"}}, "")
	hooks[4].timeout = 600
	j.has(t, "stop        "+string(Update))
	undo(t, dir)
	if j, _ := Plan(dir, config.Default(), ""); text(dir+"/"+claudeFile) != mine || j.Changes != 5 {
		t.Errorf("got\n%s", j.Text)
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
	step = func() { panic("stop") }
	func() {
		defer func() { step = func() {}; recover() }()
		j.Do()
	}()
	write(t, dir+"/"+claudeFile, mine[1:])
	do(t, func() (*Job, error) { return Resume(dir) }).has(t, "skipped")
	write(t, dir+"/"+claudeFile, mine)
	if j := apply(t, dir, both, ""); strings.Count(j.Text, " add\n") != 5 || strings.Count(j.Text, string(Present)) != 5 {
		t.Errorf("got\n%s", j.Text)
	}
}

func TestRollbackKeepsYourChange(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, config.Default(), "")
	write(t, dir+"/"+claudeFile, strings.Replace(text(dir+"/"+claudeFile), `"timeout": 10,`, `"timeout": 11,`, 1))
	undo(t, dir).has(t, fmt.Sprintf("%-10s  %s", "guard", Changed), "stop        take out")
	if now := text(dir + "/" + claudeFile); strings.Count(now, "pf hook") != 1 || !strings.Contains(now, `"timeout": 11`) {
		t.Errorf("got\n%s", now)
	}
	// The user emptied a file that pf made. The plan has nothing to take out, so it stays.
	dir = home(t, map[string]string{".claude/x": ""})
	apply(t, dir, config.Default(), "")
	write(t, dir+"/"+claudeFile, "{}")
	if j := undo(t, dir); j.Changes != 0 || strings.Contains(j.Text, "deletes") || text(dir+"/"+claudeFile) != "{}" {
		t.Errorf("got\n%s", j.Text)
	}
	// A file that was {} is not pf's to delete, whatever happened to it in between.
	dir = home(t, map[string]string{claudeFile: "{}"})
	apply(t, dir, config.Default(), "")
	write(t, dir+"/"+claudeFile, text(dir+"/"+claudeFile)+"\n")
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); strings.TrimSpace(now) != "{}" {
		t.Errorf("got %q", now)
	}
}

func TestTakenOutStaysOut(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine})
	apply(t, dir, config.Default(), "")
	write(t, dir+"/"+claudeFile, mine)
	if j := apply(t, dir, config.Default(), ""); j.Changes != 0 || strings.Count(j.Text, string(Gone)) != 5 {
		t.Errorf("got\n%s", j.Text)
	}
	apply(t, dir, config.Default(), "claude/stop")
	if now := text(dir + "/" + claudeFile); strings.Count(now, "pf hook") != 1 {
		t.Errorf("got\n%s", now)
	}
	// Without the file, it is a new setup.
	os.RemoveAll(dir + "/.claude")
	if j := apply(t, dir, both, ""); j.Changes != 10 {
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
	undo(t, dir).has(t, "stop        "+string(PutBack))
	if text(dir+"/"+claudeFile) != old {
		t.Errorf("undone:\n%s", text(dir+"/"+claudeFile))
	}
	// The same with a file that came from another machine, so this one has no note of it.
	os.Remove(state(dir, installedFile))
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
	for only, changes := range map[string]int{"": 4, "claude/stop": 0} {
		j, err := Plan(dir, config.Default(), only)
		if err != nil || j.Changes != changes {
			t.Errorf("%d changes, %v", j.Changes, err)
		}
		j.has(t, "stop        "+string(Multiple))
	}
}

// TestSharedGroup: another tool put its hook in our group.
func TestSharedGroup(t *testing.T) {
	dir := home(t, map[string]string{".claude/x": ""})
	apply(t, dir, config.Default(), "")
	const other = `{"type": "command", "command": "other"}, `
	write(t, dir+"/"+claudeFile, strings.Replace(text(dir+"/"+claudeFile), `"hooks": [`, `"hooks": [`+other, 1))
	if j := apply(t, dir, config.Default(), ""); j.Changes != 0 || strings.Count(j.Text, "already there") != 5 {
		t.Errorf("got\n%s", j.Text)
	}
	hooks[0].timeout = 20 // a newer pf
	defer func() { hooks[0].timeout = 10 }()
	apply(t, dir, config.Default(), "")
	if now := text(dir + "/" + claudeFile); !strings.Contains(now, `"other"`) || !strings.Contains(now, `"timeout": 20`) {
		t.Errorf("updated:\n%s", now)
	}
	undo(t, dir)
	if now := text(dir + "/" + claudeFile); !strings.Contains(now, `"other"`) || !strings.Contains(now, `"timeout": 10`) {
		t.Errorf("undone:\n%s", now)
	}
	hooks[0].timeout = 10

	dir = home(t, map[string]string{".claude/x": ""})
	apply(t, dir, config.Default(), "")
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
	if text(dir+"/new.json") != "{}" || Unfinished(dir) {
		t.Error("the rollback did not end, or changed another file")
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
	for file, content := range map[string]string{lastFile: `{"version": 2}`, installedFile: "{"} {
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
// ignores an event it does not know, and pf allows a call for a hook it does not know.
func TestNewFiles(t *testing.T) {
	dir := home(t, nil)
	apply(t, dir, both, "")
	for _, path := range []string{claudeFile, codexFile} {
		if want := text("testdata/" + filepath.Base(path)); want == "" || text(dir+"/"+path) != want {
			t.Errorf("%s:\n%s", path, text(dir+"/"+path))
		}
	}
	for _, h := range hooks {
		if !hook.Known(h.name) {
			t.Errorf("pf has no hook %s", h.name)
		}
	}
}
