package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProfileSettings(t *testing.T) {
	home := t.TempDir()
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(text), 0o600)
	}
	write(Path(home), `harnesses = ["claude", "codex", "pi"]
profiles = ["work", "work", "Bad Name", "default"]
t3 = true
[guard]
root = "pkexec"
paths = ["/a", "/b"]
[[guard.deny]]
program = "one"
reason = "1"
except = ["claude", "codex"]
[[guard.deny]]
program = "two"
reason = "2"
[skills]
unslop = false
`)
	write(ProfilePath(home, "work"), `[guard]
paths = ["/c"]
[[guard.deny]]
program = "three"
[[guard.deny]]
program = "four"
except = "grok"
[skills]
context7 = true
`)
	write(ProfilePath(home, DefaultProfile), "[models]\nhard = \"none\"\n")
	all, err := All(home, nil)
	if err == nil || !strings.Contains(err.Error(), `"Bad Name"`) || !strings.Contains(err.Error(), "always there") {
		t.Error(err)
	}
	if len(all) != 2 || all[0].Profile != "" || all[1].Profile != "work" {
		t.Fatal(all)
	}
	for i, want := range []map[string]string{
		{"harnesses": "claude\ncodex\npi\n", "guard.paths": "/a\n/b\n", "skills.context7": "false\n", "models.hard": "none\n"},
		{"harnesses": "claude\ncodex\n", "guard.paths": "/c\n", "skills.context7": "true\n", "models.hard": "auto\n"},
	} {
		want["guard.root"], want["skills.unslop"], want["t3"] = "pkexec\n", "false\n", "true\n"
		for key, value := range want {
			if got, _ := all[i].Get(key); got != value {
				t.Errorf("%s: %s is %q, not %q", all[i].Name(), key, got, value)
			}
		}
	}
	if d := all[0].Guard.Deny; len(d) != 2 || d[0].Program != "one" || !slices.Equal(d[0].Except, Names{"claude", "codex"}) {
		t.Error("the file of one profile changed the list of another:", d)
	}
	if d := all[1].Guard.Deny; len(d) != 2 || d[0].Program != "three" || d[0].Reason != "" || len(d[0].Except) > 0 || !slices.Equal(d[1].Except, Names{"grok"}) {
		t.Error("a rule of a profile is not only what its file says:", d)
	}
	if one, _ := LoadProfile(home, "work"); one.String() != all[1].String() {
		t.Error(one)
	}

	for text, want := range map[string]string{
		"t3 = false\n":                   "not settings of one profile",
		"profiles = [\"x\"]\n":           "not settings of one profile",
		"harnesses = [\"pi\"]\n":         "more than one profile",
		"harnesses = [\"claude\"\n":      "The shared rules apply",
		"[guard]\nroot = \"maybe\"\n":    `"maybe"`,
		"[guard]\nnothing = \"maybe\"\n": "guard.nothing",
	} {
		all, err := All(home, map[string]string{ProfilePath(home, "work"): text})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
		if work := all[1]; !work.T3 || len(work.Profiles) != 1 || work.Guard.Root != RootPkexec {
			t.Errorf("%q: %v", text, work)
		}
	}
	if all, _ := All(home, map[string]string{Path(home): "profiles = \"a\"\n"}); len(all) != 2 || all[1].Profile != "a" {
		t.Error(all)
	}
}

func TestProfileName(t *testing.T) {
	for name, ok := range map[string]bool{"work": true, "a-1": true, "": false, "-a": false, "a-": false, "a--b": false, "A": false, "a/b": false, "..": false, "default": false, strings.Repeat("a", 41): false} {
		if (ProfileName(name) == nil) != ok {
			t.Errorf("%q: %v", name, ProfileName(name))
		}
	}
}
