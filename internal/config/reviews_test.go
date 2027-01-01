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
	r := Reviews{Start: StartAsk, AlwaysIn: Names{"~/code", "~/both", "~/code/trees/very/long"}, AskIn: Names{"~/code/app/", "~/both"}}
	for path, want := range map[string]Start{
		"/": StartAsk, "code": StartAlways, "code/other": StartAlways, "codes": StartAsk, "link/other": StartAlways,
		"code/app": StartAsk, "code/app/sub": StartAsk, "both": StartAsk,
	} {
		if got := r.In(home, filepath.Join(home, path)); got != want {
			t.Errorf("%s gives %s, not %s", path, got, want)
		}
	}
	// The main checkout decides, and a worktree only if no folder has that.
	main, tree := filepath.Join(home, "code/app"), filepath.Join(home, "code/trees/very/long/one")
	if got := r.In(home, main, tree); got != StartAsk {
		t.Errorf("the worktree won: %s", got)
	}
	if got := r.In(home, "/elsewhere/app", tree); got != StartAlways {
		t.Errorf("the worktree does not count: %s", got)
	}
}

// TestSetIn: a project is in one list, also if it would have that start anyway. A profile can have another one for all projects.
func TestSetIn(t *testing.T) {
	text := "# mine\n"
	for _, step := range []struct{ project, value, want string }{
		{"~/app", "ask", "# mine\n\n[reviews]\nask-in = [\"~/app\"]\n"},
		{"~/app", "always", "# mine\n\n[reviews]\nask-in = []\nalways-in = [\"~/app\"]\n"},
		{"~/app", "always", "# mine\n\n[reviews]\nask-in = []\nalways-in = [\"~/app\"]\n"},
		{"~/b", "ask", "# mine\n\n[reviews]\nask-in = [\"~/b\"]\nalways-in = [\"~/app\"]\n"},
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
