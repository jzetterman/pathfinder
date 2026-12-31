package setup

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
)

const (
	t3Settings = "/.t3/userdata/settings.json"
	t3First    = "/.t3/userdata/providers/antigravity/ac0a3dfd6ddd"
	agyOn      = `{"providerInstances": {"antigravity": {"driver": "antigravity", "enabled": true}, "mine": {"driver": "pi", "enabled": true}}}`
)

// t3Account is the folder that T3 Code gives to the account with this id.
var t3Account = strings.Repeat("0a", 32)

func agyInT3() config.Config {
	cfg := agyOnly()
	cfg.T3 = true
	return cfg
}

// t3Plugins gives pf's plugins in T3's folders, by the first letters of the account.
func t3Plugins(t *testing.T, dir string) map[string]content {
	t.Helper()
	all := map[string]content{}
	found, _ := filepath.Glob(dir + "/.t3/userdata/providers/antigravity/*/config/plugins/pathfinder")
	for _, at := range found {
		files, err := look(at)
		if err != nil {
			t.Fatal(err)
		}
		all[strings.TrimPrefix(at, dir+"/.t3/userdata/providers/antigravity/")[:4]] = files
	}
	return all
}

func TestT3(t *testing.T) {
	want := called("antigravity", "").shipped("", extension, "unslop")
	if want["skills/unslop/SKILL.md"] == "" || want["hooks.json"] != antigravityHooks {
		t.Fatal(slices.Sorted(maps.Keys(want)))
	}
	for name, files := range map[string]map[string]string{
		"T3 without an account": {t3Settings[1:]: agyOn},
		"T3 with two": {t3Settings[1:]: agyOn, ".t3/userdata/providers/antigravity/beef/mine": "x", // no folder of T3's
			".t3/userdata/providers/antigravity/" + t3Account + "/config/hooks.json": "{}"},
	} {
		start := func() string { return home(t, files) }
		dir := start()
		before := tree(t, dir)
		j := apply(t, dir, agyInT3(), "")
		j.has(t, "Antigravity in T3 Code: ~/.t3/userdata/providers/antigravity/ac0a3dfd6ddd", "Antigravity: ~/.gemini/config/plugins")
		if plugins := t3Plugins(t, dir); len(plugins) != 1+strings.Count(name, "two") || !plugins["ac0a"].same(want) ||
			len(plugins) == 2 && !plugins["0a0a"].same(want) || strings.Contains(j.Text, "note:") || !j.Calls {
			t.Errorf("%s: %v\n%s", name, slices.Sorted(maps.Keys(plugins)), j.Text)
		}
		after := tree(t, dir)
		if j := apply(t, dir, agyInT3(), ""); j.Changes != 0 {
			t.Errorf("%s: a second run: %d changes\n%s", name, j.Changes, j.Text)
		}
		undo(t, dir)
		same(t, name+", undone", tree(t, dir), before)

		// Off again: only what is in T3's folders goes.
		apply(t, dir, agyOnly(), "")
		without := tree(t, dir)
		apply(t, dir, agyInT3(), "")
		j = apply(t, dir, agyOnly(), "")
		if j.has(t, "Antigravity in T3 Code: ~/.t3"); len(t3Plugins(t, dir)) > 0 {
			t.Errorf("%s: it stays\n%s", name, j.Text)
		}
		same(t, name+", off", tree(t, dir), without)
		apply(t, dir, agyInT3(), "")
		if j := uninstall(t, dir); len(j.Left()) > 0 {
			t.Errorf("%s: left %v", name, j.Left())
		}
		same(t, name+", uninstalled", tree(t, dir), before)

		for n := 1; ; n++ {
			dir := start()
			if !cut(t, n, func() (*Job, error) { return Plan(dir, agyInT3(), "") }) {
				break
			}
			if open(t, dir) == "" {
				continue
			}
			resume(t, dir)
			same(t, fmt.Sprintf("%s: stopped at %d", name, n), tree(t, dir), after)
			undo(t, dir)
			same(t, fmt.Sprintf("%s: stopped at %d, undone", name, n), tree(t, dir), before)
		}
	}
}

// TestT3Skills: the plugin has the skills that pf has for Antigravity, and none that the user has a say in.
func TestT3Skills(t *testing.T) {
	cfg := agyInT3()
	cfg.Skills.Choose([]string{"unslop", "correct", "catch-up", "blast-radius"})
	dir := home(t, map[string]string{t3Settings[1:]: agyOn, ".gemini/config/skills/correct/SKILL.md": "mine", ".agents/skills/catch-up/SKILL.md": "mine"})
	skills := func() (names []string) {
		for name := range t3Plugins(t, dir)["ac0a"] {
			if at, ok := strings.CutPrefix(name, "skills/"); ok {
				names = append(names, strings.Split(at, "/")[0])
			}
		}
		slices.Sort(names)
		return slices.Compact(names)
	}
	apply(t, dir, cfg, "")
	if got := skills(); !slices.Equal(got, []string{"blast-radius", "unslop"}) {
		t.Error(got)
	}
	write(t, dir+"/.agents/skills/unslop/SKILL.md", "changed")
	apply(t, dir, cfg, "").has(t, "Antigravity in T3 Code", "update")
	if got := skills(); !slices.Equal(got, []string{"blast-radius"}) {
		t.Error(got)
	}
	os.RemoveAll(dir + "/.agents/skills/blast-radius")
	apply(t, dir, cfg, "")
	if got := skills(); len(got) > 0 {
		t.Error(got)
	}
	// Codex brings a skill to the shared folder. The user's own in ~/.gemini still counts for Antigravity.
	both := cfg
	both.Harnesses = config.Names{"antigravity", "codex"}
	apply(t, dir, both, "").has(t, "correct")
	if apply(t, dir, both, ""); text(dir+"/.agents/skills/correct/SKILL.md") == "" || len(skills()) > 0 {
		t.Error(skills())
	}
	// Your change in one of T3's folders stays, and --overwrite puts pf's back in it with the same skills.
	at := dir + "/.t3/userdata/providers/antigravity"
	found, _ := filepath.Glob(at + "/*/config/plugins/pathfinder/hooks.json")
	write(t, found[0], "{}")
	apply(t, dir, cfg, "").has(t, "pf apply --overwrite antigravity/pathfinder")
	if text(found[0]) != "{}" {
		t.Error("pf replaced it")
	}
	apply(t, dir, cfg, "antigravity/unslop")
	apply(t, dir, cfg, "")
	apply(t, dir, cfg, "antigravity/pathfinder")
	if got := skills(); text(found[0]) != antigravityHooks || !slices.Equal(got, []string{"unslop"}) {
		t.Error(got)
	}
	// One that the user changed is theirs, and still calls pf after an uninstall.
	write(t, found[0], antigravityHooks+" ")
	if j := uninstall(t, dir); !slices.Equal(j.Left(), []string{filepath.Dir(found[0])}) {
		t.Errorf("left %v", j.Left())
	}
}

// TestT3Reset: T3 Code can make a folder anew, and then the plugin comes back. The skills in it that a user took out do not.
func TestT3Reset(t *testing.T) {
	dir := home(t, map[string]string{t3Settings[1:]: agyOn, ".t3/userdata/providers/antigravity/" + t3Account + "/config/config.json": "{}"})
	apply(t, dir, agyInT3(), "")
	account := dir + "/.t3/userdata/providers/antigravity/" + t3Account
	os.RemoveAll(account)
	apply(t, dir, agyInT3(), "")
	write(t, account+"/config/plugins/theirs/plugin.json", "{}")
	if apply(t, dir, agyInT3(), ""); text(account+"/config/plugins/pathfinder/hooks.json") != antigravityHooks {
		t.Error("no plugin in the new folder")
	}
	os.RemoveAll(account + "/config/plugins/pathfinder/skills")
	if j := apply(t, dir, agyInT3(), ""); len(t3Plugins(t, dir)["0a0a"]) != 2 || j.Changes != 0 {
		t.Errorf("%d changes, %v", j.Changes, slices.Sorted(maps.Keys(t3Plugins(t, dir)["0a0a"])))
	}
}

// TestT3Only: with Antigravity in T3 Code alone, its program can be anywhere, and there is nothing in ~/.gemini.
func TestT3Only(t *testing.T) {
	cfg := agyInT3()
	cfg.Harnesses = config.Names{config.Auto}
	dir := home(t, map[string]string{t3Settings[1:]: agyOn}) // turned on, and not used yet
	if apply(t, dir, cfg, ""); len(t3Plugins(t, dir)) != 1 {
		t.Error("no plugin before the first use")
	}
	dir = home(t, map[string]string{t3Settings[1:]: "{}"})
	if apply(t, dir, cfg, ""); len(t3Plugins(t, dir)) > 0 {
		t.Error("Antigravity is not here")
	}
	os.MkdirAll(dir+"/.t3/userdata/providers/antigravity/"+t3Account, 0o700)
	apply(t, dir, cfg, "").has(t, "Antigravity in T3 Code: ~/.t3", "Antigravity: ~/.gemini/config/plugins")
	if len(t3Plugins(t, dir)) != 2 {
		t.Error("no plugin")
	}
	uninstall(t, dir)
	if j := apply(t, dir, cfg, ""); len(t3Plugins(t, dir)) != 2 {
		t.Error(j.Text)
	}
}

func TestT3Notes(t *testing.T) {
	const off, missing = "is off in T3 Code", "does not find T3 Code"
	pi := only("pi", "unslop")
	pi.T3 = true
	claude := only("claude", "unslop")
	claude.T3 = true
	for _, c := range []struct {
		name, settings string
		cfg            config.Config
		want           string
	}{
		{"a new T3", "{}", agyInT3(), "Antigravity " + off},
		{"on", agyOn, agyInT3(), ""},
		{"on, from an older version", `{"providers": {"antigravity": {"enabled": true}}}`, agyInT3(), ""},
		{"turned off", strings.ReplaceAll(agyOn, "true", "false"), agyInT3(), "Antigravity " + off},
		{"only Pi is on", `{"providerInstances": {"mine": {"driver": "pi", "enabled": true}}}`, agyInT3(), "Antigravity " + off},
		{"damaged", "[", agyInT3(), ""},
		{"Pi is on", agyOn, pi, ""},
		{"Pi is off", "{}", pi, "Pi " + off},
		{"no T3", "", agyInT3(), missing},
		{"no T3, and only Pi", "", pi, ""},
		{"Claude Code needs nothing", "{}", claude, ""},
		{"not asked for", "{}", agyOnly(), ""},
		{"not asked for, and no T3", "", agyOnly(), ""},
	} {
		files := map[string]string{}
		if c.settings != "" {
			files[t3Settings[1:]] = c.settings
		}
		dir := home(t, files)
		j := apply(t, dir, c.cfg, "")
		if got := strings.Count(j.Text, "note:"); c.want == "" && got > 0 || c.want != "" && (got != 1 || !strings.Contains(j.Text, c.want)) {
			t.Errorf("%s:\n%s", c.name, j.Text)
		}
		if text(dir+t3Settings) != c.settings {
			t.Errorf("%s: pf wrote T3's settings", c.name)
		}
	}
}

// TestT3WithoutNotes: an uninstall finds the plugin there too when pf has no notes on it.
func TestT3WithoutNotes(t *testing.T) {
	for _, changed := range []bool{false, true} {
		dir := home(t, map[string]string{t3Settings[1:]: agyOn, ".config/pathfinder/config.toml": "[skills]\nenabled = false\n"})
		cfg := agyInT3()
		cfg.Skills.Choose(nil)
		apply(t, dir, cfg, "")
		found, _ := filepath.Glob(dir + "/.t3/userdata/providers/antigravity/*/config/plugins/pathfinder")
		if changed {
			write(t, found[0]+"/hooks.json", antigravityHooks+" ")
		}
		os.RemoveAll(dir + "/.local/state/pathfinder")
		left := uninstall(t, dir).Left()
		if _, err := os.Stat(found[0]); (err == nil) != changed || changed != slices.Equal(left, found) {
			t.Errorf("changed: %v, %v, left %v", changed, err, left)
		}
	}
}

func TestT3Folder(t *testing.T) {
	dir := home(t, nil)
	for at, want := range map[string]string{"": "/.t3", "~/a": "/a", "~": "", " " + dir + "/b ": "/b", "relative": "/.t3", "~other": "/.t3"} {
		t.Setenv("T3CODE_HOME", at)
		if got := t3Data(dir); got != dir+want+"/userdata" {
			t.Errorf("%q gives %s", at, got)
		}
	}
	t.Setenv("T3CODE_HOME", dir+"/else")
	write(t, dir+"/else/userdata/settings.json", agyOn)
	apply(t, dir, agyInT3(), "").has(t, "Antigravity in T3 Code: ~/else/userdata")
}
