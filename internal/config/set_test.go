package config

import (
	"strings"
	"testing"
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
		{"not true or false", "", "hooks.check", "yes please", "true or false"},
		{"not a harness", "", "harnesses", "claude,vim", "auto, claude, codex"},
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

// TestString: what `pf config get` prints is a settings file with the same settings.
func TestString(t *testing.T) {
	c, wrong, err := parse([]byte(sample))
	if err != nil || len(wrong) > 0 {
		t.Fatal(wrong, err)
	}
	again, wrong, err := parse([]byte(c.String()))
	if err != nil || len(wrong) > 0 || again.String() != c.String() {
		t.Errorf("%v %v\n%s", wrong, err, c)
	}
	for key, want := range map[string]string{"guard.root": "allow\n", "guard.paths": "~/a\n", "hooks.check": "true\n"} {
		if got, err := c.Get(key); err != nil || got != want {
			t.Errorf("%s: %q, %v", key, got, err)
		}
	}
}
