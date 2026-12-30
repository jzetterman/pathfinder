package hook

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jzetterman/pathfinder/internal/config"
)

// TestHermesLimit: Hermes gives up on a slow hook, so the agent hears once in each turn to run the check itself.
func TestHermesLimit(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(dir+"/"+name, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(dir+"/repo/bin", 0o755)
	write("repo/bin/check", "#!/bin/sh\necho >> '"+dir+"/runs'\nsleep 5\n")
	if out, err := exec.Command("git", "init", "-q", dir+"/repo").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	defer func(limit time.Duration) { hermesLimit = limit }(hermesLimit)
	hermesLimit = time.Second
	h := &Hook{cfg: config.Default(), home: dir, agent: "hermes"}
	e := Event{Cwd: dir + "/repo", Session: "s"}
	for turn, text := range []string{"one", "two"} {
		h.turnStart(e)
		write("repo/a.txt", text)
		if got := h.stop(e); got.Exit != exitBlock || !strings.Contains(got.Stderr, "Run ./bin/check in ") {
			t.Errorf("turn %d: %+v", turn, got)
		}
		write("repo/a.txt", text+" more")
		if got := h.stop(e); got != (Result{}) {
			t.Errorf("turn %d, again: %+v", turn, got)
		}
	}
	if runs, _ := os.ReadFile(dir + "/runs"); len(runs) != 2 {
		t.Errorf("it ran %d times", len(runs))
	}
	h.agent = "codex"
	if h.limit(checkLimit) != checkLimit {
		t.Error("the limit counts for another harness")
	}
}
