package setup

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// theirs is a file of T3 Code's, with an entry of the user's and a form that a program would not write.
const theirs = "{\n   \"theme\": \"dark\",   \"n\": 1.0,\n   \"providerInstances\": {\n      \"codex\": {\"driver\": \"codex\", \"enabled\": false}\n   }\n}\n"

// withT3 gives a settings file with the profile work.
func withT3(harnesses string) string {
	return "profiles = [\"work\"]\nharnesses = [\"" + strings.ReplaceAll(harnesses, ",", "\", \"") + "\"]\nt3 = true\n[skills]\nenabled = false\n[instructions]\nenabled = false\n"
}

// planFor saves the settings and works out a run with them.
func planFor(t *testing.T, dir, settings string) func() (*Job, error) {
	t.Helper()
	write(t, config.Path(dir), settings)
	all, err := config.All(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	return func() (*Job, error) { return Plan(dir, all[0], "", all[1:]...) }
}

func applyFor(t *testing.T, dir, settings string) *Job {
	t.Helper()
	return do(t, planFor(t, dir, settings))
}

// t3IDs gives the ids of T3's entries in a home folder.
func t3IDs(t *testing.T, dir string) []string {
	t.Helper()
	all, err := readEntries(text(dir + t3Settings))
	if err != nil {
		t.Fatal(err)
	}
	return slices.Sorted(maps.Keys(all))
}

func isIDs(t *testing.T, what, dir string, want ...string) {
	t.Helper()
	if got := t3IDs(t, dir); !slices.Equal(got, want) {
		t.Errorf("%s: T3 Code has %q, not %q", what, got, want)
	}
}

func TestEntries(t *testing.T) {
	on := withT3("claude,codex")
	off := strings.Replace(on, "t3 = true", "t3 = false", 1)
	for name, files := range map[string]map[string]string{
		"a new T3":     {".t3/userdata/environment-id": "here\n"},
		"with entries": {t3Settings[1:]: theirs},
	} {
		start := func() string { return home(t, files) }
		dir := start()
		own := t3IDs(t, dir)
		all := append([]string{"claudeAgent_work"}, append(slices.Clone(own), "codex_work")...)

		j := applyFor(t, dir, on)
		j.has(t, "T3 Code: ~/.t3/userdata/settings.json", "claude-work", "codex-work", entryHint)
		isIDs(t, name, dir, all...)
		var file struct {
			Entries map[string]json.RawMessage `json:"providerInstances"`
		}
		json.Unmarshal([]byte(text(dir+t3Settings)), &file)
		var codex any
		json.Unmarshal(file.Entries["codex_work"], &codex)
		want := map[string]any{"driver": "codex", "displayName": "Codex (work)", "enabled": true, "config": map[string]any{
			"binaryPath": dir + "/.local/state/pathfinder/t3/codex-work", "homePath": dir + "/.codex-work", "setupMode": "existing"}}
		if fmt.Sprint(codex) != fmt.Sprint(want) {
			t.Errorf("%s: %v", name, codex)
		}
		for _, link := range []string{"claude-work", "codex-work"} {
			if to, err := os.Readlink(t3Links(dir) + "/" + link); err != nil || to != programPath(dir) {
				t.Errorf("%s: %s leads to %q, %v", name, link, to, err)
			}
		}
		if len(own) > 0 && !strings.HasPrefix(text(dir+t3Settings), strings.TrimSuffix(theirs, "\n   }\n}\n")+",") {
			t.Errorf("%s: pf changed more than its entries:\n%s", name, text(dir+t3Settings))
		}
		after := lasting(t, dir)
		if j := applyFor(t, dir, on); j.Changes != 0 {
			t.Errorf("%s: a second run: %d changes\n%s", name, j.Changes, j.Text)
		}

		// Name, color and the switch are the user's.
		mine := strings.NewReplacer("Codex (work)", "Office", `"enabled": true`, `"enabled": false, "color": "red"`).Replace(text(dir + t3Settings))
		write(t, dir+t3Settings, mine)
		if j := applyFor(t, dir, on); j.Changes != 0 || text(dir+t3Settings) != mine {
			t.Errorf("%s: pf changed the user's part\n%s", name, j.Text)
		}
		// One that is gone comes back, and one that goes takes only itself.
		one, _ := edit.RemoveJSON(mine, t3Entries, "codex_work")
		write(t, dir+t3Settings, one)
		if j := applyFor(t, dir, on); j.Changes != 1 {
			t.Errorf("%s: %d changes\n%s", name, j.Changes, j.Text)
		}
		isIDs(t, name+", again", dir, all...)
		if !strings.Contains(text(dir+t3Settings), `"color": "red"`) {
			t.Errorf("%s: the user's color is gone", name)
		}

		j = applyFor(t, dir, off)
		if j.has(t, "T3 Code: ~/.t3", "take out"); j.Changes != 2 {
			t.Errorf("%s, off: %d changes", name, j.Changes)
		}
		if j := applyFor(t, dir, off); strings.Contains(j.Text+j.Unchanged, "T3 Code") {
			t.Errorf("%s: a line about nothing\n%s", name, j.Text)
		}
		isIDs(t, name+", off", dir, own...)
		applyFor(t, dir, on)
		isIDs(t, name+", on again", dir, all...)
		applyFor(t, dir, strings.Replace(on, `["work"]`, "[]", 1))
		isIDs(t, name+", without the profile", dir, own...)

		for what, back := range map[string]func(*testing.T, string) *Job{"rollback": undo, "uninstall": uninstall} {
			dir := start()
			applyFor(t, dir, on)
			back(t, dir).has(t, "T3 Code: ~/.t3")
			isIDs(t, name+", "+what, dir, own...)
			if len(own) > 0 && text(dir+t3Settings) != theirs {
				t.Errorf("%s, %s: %s", name, what, text(dir+t3Settings))
			}
			if len(own) == 0 && strings.Contains(text(dir+t3Settings), t3Entries) {
				t.Errorf("%s, %s: an empty list stays: %s", name, what, text(dir+t3Settings))
			}
			if left, _ := os.ReadDir(state(dir, "")); what == "uninstall" && len(left) > 0 {
				t.Errorf("%s: left %v", name, left)
			}
		}

		for n := 1; ; n++ {
			dir := start()
			if !cut(t, n, planFor(t, dir, on)) {
				break
			}
			if open(t, dir) != "" {
				resume(t, dir)
			}
			applyFor(t, dir, on) // the entries come last, after the run is written down as done
			same(t, fmt.Sprintf("%s: stopped at %d", name, n), lasting(t, dir), after)
		}
		for n := 1; ; n++ {
			dir := start()
			applyFor(t, dir, on)
			if !cut(t, n, func() (*Job, error) { return Remove(dir) }) {
				break
			}
			if open(t, dir) == "" {
				uninstall(t, dir)
			} else if j := resume(t, dir); strings.Contains(j.Text, "T3 Code") {
				t.Errorf("%s: uninstall stopped at %d, and the plan has an entry again:\n%s", name, n, j.Text)
			}
			isIDs(t, fmt.Sprintf("%s: uninstall stopped at %d", name, n), dir, own...)
		}
	}
}

// lasting gives the files without what tells about the last run, and without the name of the home folder.
func lasting(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := tree(t, dir)
	for name, text := range files {
		files[name] = strings.ReplaceAll(text, dir, "HOME")
	}
	maps.DeleteFunc(files, func(name, _ string) bool { return strings.HasSuffix(name, "/"+lastFile) })
	return files
}

// TestEntriesOfTheUser: pf adds none for an account that has one, and takes no id that is in use.
func TestEntriesOfTheUser(t *testing.T) {
	on := withT3("claude,codex")
	for name, c := range map[string]struct {
		entries string
		want    []string
		says    string
	}{
		"a folder":       {`"x": {"driver": "claudeAgent", "config": {"homePath": "HOME/.claude-work"}}`, []string{"codex_work", "x"}, ""},
		"a variable":     {`"x": {"driver": "claudeAgent", "environment": [{"name": "A", "value": "b"}, {"name": "CLAUDE_CONFIG_DIR", "value": "HOME/.claude-work"}]}`, []string{"codex_work", "x"}, ""},
		"a shadow":       {`"x": {"driver": "codex", "config": {"homePath": "HOME/.codex", "shadowHomePath": "HOME/.codex-work"}}`, []string{"claudeAgent_work", "x"}, ""},
		"another agent":  {`"x": {"driver": "codex", "config": {"homePath": "HOME/.claude-work"}}`, []string{"claudeAgent_work", "codex_work", "x"}, ""},
		"the id in use":  {`"codex_work": {"driver": "codex", "config": {"homePath": "HOME/other"}}`, []string{"claudeAgent_work", "codex_work"}, "codex-work"},
		"one of default": {`"x": {"driver": "codex"}`, []string{"claudeAgent_work", "codex_work", "x"}, ""},
	} {
		dir := home(t, nil)
		file := strings.ReplaceAll(`{"providerInstances": {`+c.entries+`}}`, "HOME", dir)
		write(t, dir+t3Settings, file)
		applyFor(t, dir, on).has(t, c.says)
		isIDs(t, name, dir, c.want...)
		if applyFor(t, dir, on).Changes != 0 {
			t.Error(name, "changes again")
		}
		uninstall(t, dir)
		if got := text(dir + t3Settings); got != file {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// TestEntriesOnly for what the settings name and pf has set up, and where T3 Code is.
func TestEntriesOnly(t *testing.T) {
	dir := home(t, map[string]string{t3Settings[1:]: theirs})
	on := withT3("codex,grok,pi")
	applyFor(t, dir, on)
	isIDs(t, "Codex and Grok", dir, "codex", "codex_work")

	dir = home(t, map[string]string{t3Settings[1:]: theirs, workClaude: "{broken"})
	on = withT3("claude,codex")
	applyFor(t, dir, on)
	isIDs(t, "a profile without the guard", dir, "codex", "codex_work")

	dir = home(t, nil)
	if j := applyFor(t, dir, on); strings.Contains(j.Text, "T3 Code") {
		t.Error(j.Text)
	}
	if _, err := os.Lstat(t3Links(dir)); err == nil {
		t.Error("links without T3 Code")
	}

	// A file that pf cannot read stays, and the rest of the run goes on.
	for _, broken := range []string{"{broken", `{"providerInstances": []}`} {
		dir = home(t, map[string]string{t3Settings[1:]: broken})
		j := applyFor(t, dir, on)
		if j.has(t, "T3 Code: ~/.t3"); !j.Skipped || text(dir+t3Settings) != broken || text(dir+"/"+workClaude) == "" {
			t.Errorf("%s: %s", broken, j.Text)
		}
		if j := uninstall(t, dir); strings.Contains(j.Text, "T3 Code") || text(dir+t3Settings) != broken {
			t.Errorf("%s: %s", broken, j.Text)
		}
	}
	// One harness of the default profile leaves the entries alone.
	dir = home(t, map[string]string{t3Settings[1:]: theirs})
	applyFor(t, dir, on)
	first, _ := config.Load(dir)
	for file, want := range map[string][]string{text(dir + t3Settings): {"claudeAgent_work", "codex", "codex_work"}, theirs: {"codex"}} {
		write(t, dir+t3Settings, file)
		if j := apply(t, dir, first, "claude"); strings.Contains(j.Text+j.Unchanged, "T3 Code") {
			t.Error(j.Text + j.Unchanged)
		}
		isIDs(t, "one harness", dir, want...)
	}
}

// TestEntriesGoBack: a rollback of the run that added an agent to a profile takes its entry out too.
func TestEntriesGoBack(t *testing.T) {
	dir := home(t, map[string]string{t3Settings[1:]: "{}"})
	applyFor(t, dir, withT3("claude"))
	isIDs(t, "one agent", dir, "claudeAgent_work")
	applyFor(t, dir, withT3("claude,codex"))
	isIDs(t, "two agents", dir, "claudeAgent_work", "codex_work")
	undo(t, dir).has(t, "T3 Code: ~/.t3/userdata/settings.json\n  codex-work ", "take out")
	isIDs(t, "back to one", dir, "claudeAgent_work")
}

// TestEntriesWhileT3Saves: pf writes only on top of what it read.
func TestEntriesWhileT3Saves(t *testing.T) {
	on := withT3("claude,codex")
	dir := home(t, map[string]string{t3Settings[1:]: theirs})
	j, err := planFor(t, dir, on)()
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir+t3Settings, strings.Replace(theirs, "dark", "light", 1)) // after the plan
	if err := j.Do(); err != nil {
		t.Fatal(err)
	}
	isIDs(t, "saved after the plan", dir, "claudeAgent_work", "codex", "codex_work")
	if !strings.Contains(text(dir+t3Settings), "light") {
		t.Error("pf wrote over T3 Code's change")
	}
}

func TestLinked(t *testing.T) {
	at := t3Links("/h")
	for program, want := range map[string]string{at + "/claude-work": "claude work", at + "/codex-my-own": "codex my-own", at + "/claude": "", "/h/.local/bin/pf": "", "claude-work": "", "/x" + at + "/claude-work": ""} {
		harness, profile, ok := Linked("/h", program)
		if ok != (want != "") || ok && harness+" "+profile != want {
			t.Errorf("%s: %q %q %v", program, harness, profile, ok)
		}
	}
}

// TestEntriesAfterAStop: the plan of the run that finishes a stopped one has the entries, also before the settings are saved.
func TestEntriesAfterAStop(t *testing.T) {
	const old = "harnesses = [\"claude\"]\nt3 = true\n"
	for i := 2; ; i++ { // finish and undo at each step
		n, back := i/2, i%2 == 1
		dir := home(t, map[string]string{t3Settings[1:]: "{}"})
		applyFor(t, dir, old)
		path := config.Path(dir)
		if !cut(t, n, func() (*Job, error) {
			all, err := config.All(dir, map[string]string{path: withT3("claude")})
			if err != nil {
				t.Fatal(err)
			}
			j, err := Plan(dir, all[0], "", all[1:]...)
			j.Settings = []SettingsFile{{path, path, ref(old), ref(withT3("claude"))}}
			return j, err
		}) {
			break
		}
		if open(t, dir) == "" {
			continue
		}
		if back {
			if j := undo(t, dir); strings.Contains(j.Text, "T3 Code") {
				t.Errorf("stopped at %d, undone: %s", n, j.Text)
			}
			isIDs(t, fmt.Sprint("undone at ", n), dir)
			continue
		}
		resume(t, dir).has(t, "T3 Code: ~/.t3/userdata/settings.json", "claude-work")
		isIDs(t, fmt.Sprint("stopped at ", n), dir, "claudeAgent_work")
	}
}

// TestEntriesElsewhere: pf still finds its entries when T3CODE_HOME is gone, or the file cannot be read for a while.
func TestEntriesElsewhere(t *testing.T) {
	on := withT3("claude,codex")
	file := func(dir string) string { return dir + "/there/userdata/settings.json" }
	start := func() string {
		dir := home(t, map[string]string{"there/userdata/settings.json": theirs})
		t.Setenv("T3CODE_HOME", dir+"/there")
		applyFor(t, dir, on).has(t, "T3 Code: ~/there/userdata/settings.json")
		t.Setenv("T3CODE_HOME", "")
		return dir
	}
	dir := start()
	if j := applyFor(t, dir, on); j.Changes != 0 {
		t.Error(j.Text)
	}
	applyFor(t, dir, strings.Replace(on, "t3 = true", "t3 = false", 1)).has(t, "T3 Code: ~/there")
	if text(file(dir)) != theirs {
		t.Error("off:", text(file(dir)))
	}
	dir = start()
	if uninstall(t, dir); text(file(dir)) != theirs {
		t.Error("uninstall:", text(file(dir)))
	}
	dir = start()
	os.RemoveAll(dir + "/there")
	applyFor(t, dir, on)
	if _, err := os.Stat(dir + "/there"); err == nil {
		t.Error("pf made the folder of a T3 Code that is gone")
	}

	dir = start()
	good := text(file(dir))
	write(t, file(dir), good+"oops")
	if j := uninstall(t, dir); !j.Skipped {
		t.Error(j.Text)
	}
	if _, err := os.Stat(t3Links(dir) + "/claude-work"); err == nil {
		t.Error("the program should be a link to nothing here")
	} else if _, err := os.Readlink(t3Links(dir) + "/claude-work"); err != nil {
		t.Error("an entry has no link any more")
	}
	write(t, file(dir), good)
	if j := uninstall(t, dir); j.Skipped || text(file(dir)) != theirs {
		t.Error(j.Text, text(file(dir)))
	}
	if left, _ := os.ReadDir(state(dir, "")); len(left) > 0 {
		t.Error("left", left)
	}
}

// TestEntriesOnlyAsPlanned: a file that the plan could not show, or that is another one by now, stays as it is.
func TestEntriesOnlyAsPlanned(t *testing.T) {
	on := withT3("claude")
	dir := home(t, map[string]string{t3Settings[1:]: "{broken"})
	j, err := planFor(t, dir, on)()
	if err != nil || !j.Skipped {
		t.Fatal(j, err)
	}
	write(t, dir+t3Settings, theirs) // T3 Code saves it again
	if err := j.Do(); err != nil || text(dir+t3Settings) != theirs {
		t.Error(err, text(dir+t3Settings))
	}

	dir = home(t, map[string]string{"one": theirs, "two": theirs, ".t3/userdata/x": ""})
	link(t, dir+"/one", dir+t3Settings)
	applyFor(t, dir, on)
	with := text(dir + "/one")
	write(t, dir+"/two", with)
	if j, err = Remove(dir); err != nil {
		t.Fatal(err)
	}
	os.Remove(dir + t3Settings)
	link(t, dir+"/two", dir+t3Settings)
	if err := j.Do(); err != nil || text(dir+"/one") != with || text(dir+"/two") != with {
		t.Error("pf changed a file that the plan did not show", err)
	}
	if _, err := os.Readlink(t3Links(dir) + "/claude-work"); err != nil {
		t.Error("the entry there has no link any more")
	}
}

// TestLinksGo: only an entry keeps pf's links, and not another setting with the same text, nor a file that pf cannot read.
func TestLinksGo(t *testing.T) {
	on := withT3("claude")
	dir := home(t, map[string]string{t3Settings[1:]: "{}"})
	note := `{"note": "` + t3Links(dir) + `/claude-work"}`
	write(t, dir+t3Settings, note)
	applyFor(t, dir, on)
	uninstall(t, dir)
	if left, _ := os.ReadDir(state(dir, "")); len(left) > 0 || text(dir+t3Settings) != note {
		t.Error("left", left, text(dir+t3Settings))
	}
	if os.Getuid() == 0 {
		return // root reads everything
	}
	applyFor(t, dir, on)
	os.Chmod(dir+"/.t3/userdata", 0)
	defer os.Chmod(dir+"/.t3/userdata", 0o755)
	if j := uninstall(t, dir); !j.Skipped {
		t.Error(j.Text)
	}
	if _, err := os.Readlink(t3Links(dir) + "/claude-work"); err != nil {
		t.Error("an entry that pf cannot see has no link any more")
	}
	os.Chmod(dir+"/.t3/userdata", 0o755)
	if uninstall(t, dir); text(dir+t3Settings) != note {
		t.Error(text(dir + t3Settings))
	}
}
