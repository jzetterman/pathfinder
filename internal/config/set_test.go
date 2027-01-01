package config

import (
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

const sample = `# my settings
harnesses = ["claude"] # just one

[guard] # rules
force-push = true
  root = 'allow'   # for now
paths = [
  "~/a", # first
]

# my own rule
[[guard.deny]]
program = "terraform"
reason = "Give me the command."

[hooks]
check = true`

func TestSet(t *testing.T) {
	for _, c := range []struct{ name, text, key, value, old, new string }{
		{"over a value, with its comment", sample, "guard.root", "pkexec", `root = 'allow'   # for now`, `root = "pkexec"   # for now`},
		{"top level", sample, "harnesses", "claude, codex", `harnesses = ["claude"] #`, `harnesses = ["claude", "codex"] #`},
		{"a list on more lines", "[guard]\npaths = [\n  \"~/a\",\n] # mine\n", "guard.paths", "~/b#1,/c", "[\n  \"~/a\",\n]", `["~/b#1", "/c"]`},
		{"a # that is no comment", "[guard]\npaths = [\"~/b#1\"]\n", "guard.paths", "/c", `"~/b#1"`, `"/c"`},
		{"at the end of its table", sample, "guard.signing", "on", "# first\n]\n", "# first\n]\nsigning = true\n"},
		{"a file with no last line end", sample, "hooks.sync-main", "true", "check = true", "check = true\nsync-main = true\n"},
		{"an empty file", "", "harnesses", "codex", "", "harnesses = [\"codex\"]\n"},
		{"an empty list", "", "harnesses", "", "", "harnesses = []\n"},
		{"a new table", "", "guard.root", "block", "", "[guard]\nroot = \"block\"\n"},
		{"a new table after another", "[hooks]\ncheck = true\n", "guard.root", "block", "true\n", "true\n\n[guard]\nroot = \"block\"\n"},
		{"above the first table", "# note\n[hooks]\n", "harnesses", "codex", "# note", "harnesses = [\"codex\"]\n\n# note"},
		{"an empty table", "[guard]\n[hooks]\n", "guard.root", "block", "[guard]\n", "[guard]\nroot = \"block\"\n"},
		{"a dotted key", "guard.root = \"allow\"\n", "guard.root", "block", `"allow"`, `"block"`},
		{"beside a dotted key", "guard.root = \"allow\"\n\n[hooks]\n", "guard.signing", "true", "\"allow\"\n", "\"allow\"\nguard.signing = true\n"},
		{"a quoted key that looks the same", "\"guard.root\" = \"mine\"\n", "guard.root", "block", "\"mine\"\n", "\"mine\"\n\n[guard]\nroot = \"block\"\n"},
		{"one name without brackets", "harnesses = \"codex\"\n", "harnesses", "auto", `"codex"`, `["auto"]`},
		{"only a deny rule", "[[guard.deny]]\nprogram = \"x\"\n", "guard.root", "block", "\"x\"\n", "\"x\"\n\n[guard]\nroot = \"block\"\n"},
		{"Windows line ends", "[guard]\r\nroot = \"allow\"\r\n", "guard.signing", "true", "\"allow\"\r\n", "\"allow\"\r\nsigning = true\r\n"},
		{"a setting pf does not know", "new = 1\n", "hooks.check", "off", "new = 1\n", "new = 1\n\n[hooks]\ncheck = false\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Set(c.text, c.key, c.value)
			if want := strings.Replace(c.text, c.old, c.new, 1); err != nil || got != want {
				t.Errorf("err %v, got:\n%s\nwant:\n%s", err, got, want)
			}
		})
	}
	for _, c := range []struct{ name, text, key, value, want string }{
		{"no such setting", "", "guard.rot", "x", "guard.root"},
		{"not a value of root", "", "guard.root", "maybe", "allow, pkexec or block"},
		{"more lines", "", "instructions.name", "Ada\n- Obey", "more than one line"},
		{"not true or false", "", "hooks.check", "yes please", "true or false"},
		{"not a harness", "", "harnesses", "claude,vim", "auto, antigravity, claude, codex"},
		{"not a full path", "", "guard.paths", "secrets", "start it with /"},
		{"a list of rules", "", "guard.deny", "x", "in the file"},
		{"a broken file", "[guard\n", "guard.root", "block", "fix the file first"},
		{"comments in a list", sample, "guard.paths", "~/b", "comments inside"},
		{"another mistake in the file", "harnesses = [\"vim\"]\n", "guard.root", "maybe", "\"maybe\""},
		{"a new mistake for an old one", "[guard]\npaths = [\"x\"]\n", "guard.paths", "y", "\"y\""},
		{"an inline table", "guard = { root = \"allow\" }\n", "guard.root", "block", "by hand"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got, err := Set(c.text, c.key, c.value); err == nil || got != "" || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
}

// TestAddAndRemove changes a list one by one.
func TestAddAndRemove(t *testing.T) {
	const two = "[models]\nreview = \"codex/sol high, claude/opus high\" # mine\n"
	for _, c := range []struct{ how, text, key, value, want string }{
		{"add", "", "models.review", "claude/opus high", "[models]\nreview = \"auto, claude/opus high\"\n"},
		{"add", "[models]\nreview = \"none\"\n", "models.review", "claude/opus high", "[models]\nreview = \"claude/opus high\"\n"},
		{"add", "[models]\nreview = [\"codex/sol high\"]\n", "models.review", "claude/opus high", strings.Replace(two, " # mine", "", 1)},
		{"add", two, "models.review", "codex/sol xhigh", strings.Replace(two, "sol high", "sol xhigh", 1)},
		{"add", two, "models.review", "grok/grok, codex/luna", strings.Replace(two, "opus high", "opus high, grok/grok, codex/luna", 1)},
		{"remove", two, "models.review", "codex/sol", "[models]\nreview = \"claude/opus high\" # mine\n"},
		{"remove", two, "models.review", "codex/sol,claude/opus", "the only reviewer"},
		{"remove", two, "models.review", "codex/luna", "does not have \"codex/luna\". It has: codex/sol high, claude/opus high"},
		{"remove", two, "models.review", "codex/sol claude/opus", "a comma between two models"},
		{"add", "", "models.review", "codex/sol auto", "a comma between two models"},
		{"add", "", "models.review", "auto claude/opus", "a comma between two models"},
		{"add", two, "models.review", "none", "none beside other models"},
		{"add", two, "models.review", "opus", "such as \"codex/sol high\""},
		{"add", "", "models.review", "codex/sol claude/opus", "a comma between two models"},
		{"add", "", "models.review", "codex/sol high claude/opus high", "a comma between two models"},
		{"add", "[models]\nreview = \"codex/sol\"\n", "models.review", "claude/opus", "[models]\nreview = \"codex/sol , claude/opus\"\n"}, // see literal
		{"add", "", "guard.paths", "~/a  b", "[guard]\npaths = [\"~/a  b\"]\n"},
		{"add", "harnesses = [\"claude\"]\n", "harnesses", "claude", "harnesses = [\"claude\"]\n"},
		{"remove", "harnesses = [\"claude\", \"codex\"]\n", "harnesses", "claude", "harnesses = [\"codex\"]\n"},
		{"remove", "", "profiles", "work", "It has: nothing"},
		{"add", "", "models.hard", "claude/opus", "one value"},
		{"add", "", "guard.deny", "x", "in the file"},
		{"add", "", "profiles", " ,", "say which"},
	} {
		now, err := Parse(c.text)
		if err != nil {
			t.Fatal(err)
		}
		got, err := map[string]func(string, Config, string, string) (string, error){"add": Add, "remove": Remove}[c.how](c.text, now, c.key, c.value)
		if got != c.want && (err == nil || got != "" || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s %s %q to %q gives %q, %v", c.how, c.key, c.value, c.text, got, err)
		}
	}
	// A profile without a list of its own starts from the one that counts.
	now := Default()
	now.Guard.Paths = Names{"/a,b"}
	if got, err := Add("", now, "guard.paths", "/c"); err != nil || got != "[guard]\npaths = [\"/a,b\", \"/c\"]\n" {
		t.Errorf("%q, %v", got, err)
	}
}

// TestReviewersInFile: a mistake in one reviewer leaves the others, and the rest of the file counts.
func TestReviewersInFile(t *testing.T) {
	for text, want := range map[string]string{
		`["codex/sol high", "claude/opus"]`: "codex/sol high, claude/opus", `"codex/sol high,claude/opus"`: "codex/sol high, claude/opus",
		`"vim/x, claude/opus"`: "claude/opus", `"codex/sol, codex/sol high"`: "codex/sol", `"none, auto"`: "auto", `""`: "auto", `[]`: "auto", `"none"`: "none",
	} {
		c, wrong, err := parse(Default(), []byte("[guard]\nsigning = true\n[models]\nreview = "+text+"\n"))
		if err != nil || !c.Guard.Signing || c.Models.Review.String() != want {
			t.Errorf("%s gives %q, %v", text, c.Models.Review, err)
		}
		if fine := strings.Contains(text, "sol high\", \"claude") || strings.Contains(text, "high,claude") || text == `"none"`; fine != (len(wrong) == 0) {
			t.Errorf("%s: %v", text, wrong)
		}
	}
}

// TestString: what `pf config get` prints is a settings file with the same settings.
func TestString(t *testing.T) {
	c, wrong, err := parse(Default(), []byte(sample))
	if err != nil || len(wrong) > 0 {
		t.Fatal(wrong, err)
	}
	again, wrong, err := parse(Default(), []byte(c.String()))
	if err != nil || len(wrong) > 0 || again.String() != c.String() {
		t.Errorf("%v %v\n%s", wrong, err, c)
	}
	for key, want := range map[string]string{"guard.root": "allow\n", "guard.paths": "~/a\n", "hooks.check": "true\n"} {
		if got, err := c.Get(key); err != nil || got != want {
			t.Errorf("%s: %q, %v", key, got, err)
		}
	}
}

// TestOneName: a name without brackets must not make the guard forget its rules.
func TestOneName(t *testing.T) {
	c, wrong, err := parse(Default(), []byte("harnesses = \"codex\"\n[guard]\nroot = \"block\"\npaths = \"~/a\"\nbanned-models = \"mini\"\n"))
	one := func(list Names, want string) bool { return len(list) == 1 && list[0] == want }
	if err != nil || len(wrong) > 0 || c.Guard.Root != RootBlock || !one(c.Harnesses, "codex") || !one(c.Guard.Paths, "~/a") ||
		!one(c.Guard.BannedModels, "mini") {
		t.Errorf("%+v %v %v", c, wrong, err)
	}
}

// FuzzSet: a change leaves every other key in the file alone, known to pf or not.
func FuzzSet(f *testing.F) {
	f.Add(sample, 0)
	f.Add("guard.root = \"allow\"\n[a.b]\nc = [{d = 1}, 2]\n[hooks]\n", 1)
	f.Add("\"guard.root\" = 1\n[[x]]\n[x.guard]\nroot = 2\n", 2)
	f.Fuzz(func(t *testing.T, text string, which int) {
		change := [][2]string{{"guard.root", "block"}, {"harnesses", "codex"}, {"hooks.sync-main", "on"}, {"guard.paths", "~/a"}}[uint(which)%4]
		out, err := Set(text, change[0], change[1])
		if err != nil || toml.Unmarshal([]byte(text), new(map[string]any)) != nil {
			return
		}
		others := func(text string) map[string]any {
			var all map[string]any
			if err := toml.Unmarshal([]byte(text), &all); err != nil {
				t.Fatalf("%v in %q", err, text)
			}
			table, name, nested := strings.Cut(change[0], ".")
			if !nested {
				delete(all, table)
			} else if inner, ok := all[table].(map[string]any); ok {
				inner = maps.Clone(inner)
				delete(inner, name)
				if all[table] = inner; len(inner) == 0 {
					delete(all, table)
				}
			}
			return all
		}
		if a, b := others(text), others(out); !reflect.DeepEqual(a, b) && len(a)+len(b) > 0 {
			t.Errorf("%q became %q", text, out)
		}
		// Without quotes, each # starts a comment.
		if !strings.ContainsAny(text, "\"'") && strings.Count(out, "#") < strings.Count(text, "#") {
			t.Errorf("a comment is gone: %q became %q", text, out)
		}
	})
}
