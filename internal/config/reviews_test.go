package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewsIn(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "code/app"), 0o755)
	os.MkdirAll(filepath.Join(home, "code/other"), 0o755)
	os.Symlink(filepath.Join(home, "code"), filepath.Join(home, "link"))
	r := Reviews{Start: StartAsk, AlwaysIn: Names{"~/code", "~/both"}, AskIn: Names{"~/code/app/", "~/both"}}
	for path, want := range map[string]Start{
		"/": StartAsk, "code": StartAlways, "code/other": StartAlways, "codes": StartAsk, "link/other": StartAlways,
		"code/app": StartAsk, "code/app/sub": StartAsk, "both": StartAsk,
	} {
		if got := r.In(home, filepath.Join(home, path)); got != want {
			t.Errorf("%s gives %s, not %s", path, got, want)
		}
	}
	if got := r.In(home, "/elsewhere/worktree", filepath.Join(home, "code/other")); got != StartAlways {
		t.Errorf("one of two folders gives %s", got)
	}
}

// TestSetIn: a project is in one list at most, and in none if it has what counts everywhere.
func TestSetIn(t *testing.T) {
	text := "# mine\n"
	for _, step := range []struct{ project, value, want string }{
		{"~/app", "always", "# mine\n\n[reviews]\nalways-in = [\"~/app\"]\n"},
		{"~/app", "always", "# mine\n\n[reviews]\nalways-in = [\"~/app\"]\n"},
		{"~/app/sub", "ask", "# mine\n\n[reviews]\nalways-in = [\"~/app\"]\nask-in = [\"~/app/sub\"]\n"},
		{"~/app/sub", "always", "# mine\n\n[reviews]\nalways-in = [\"~/app\"]\nask-in = []\n"},
		{"~/app", "ask", "# mine\n\n[reviews]\nalways-in = []\nask-in = []\n"},
	} {
		now, err := Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		if text, err = SetIn(text, now, "/home/ada", step.project, step.value); err != nil || text != step.want {
			t.Fatalf("%s %s: %v\n%s", step.project, step.value, err, text)
		}
	}
	if _, err := SetIn("", Default(), "/home/ada", "~/app", "never"); err == nil || !strings.Contains(err.Error(), "use ask or always") {
		t.Error(err)
	}
	c, err := Parse("[reviews]\nstart = \"often\"\nalways-in = [\"app\", \"~/b\"]\n")
	if err == nil || !strings.Contains(err.Error(), `"often"; use ask or always`) || !strings.Contains(err.Error(), `"app"; start it with / or ~/`) ||
		c.Reviews.Start != StartAsk || len(c.Reviews.AlwaysIn) != 1 {
		t.Errorf("%v %+v", err, c.Reviews)
	}
}
