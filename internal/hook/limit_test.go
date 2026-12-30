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
	stop := func() Result { h.start = time.Now(); return h.stop(e) }
	for turn, text := range []string{"one", "two"} {
		h.turnStart(e)
		write("repo/a.txt", text)
		if got := stop(); got.Exit != exitBlock || !strings.Contains(got.Stderr, "Run ./bin/check in ") {
			t.Errorf("turn %d: %+v", turn, got)
		}
		write("repo/a.txt", text+" more")
		if got := stop(); got != (Result{}) {
			t.Errorf("turn %d, again: %+v", turn, got)
		}
	}
	h.turnStart(e) // looking at the files took all the time
	write("repo/a.txt", "three")
	h.start = time.Now().Add(-hermesLimit)
	if got := h.stop(e); got.Exit != exitBlock {
		t.Errorf("no time left: %+v", got)
	}
	if runs, _ := os.ReadFile(dir + "/runs"); len(runs) != 2 {
		t.Errorf("it ran %d times", len(runs))
	}

	hermesLimit = 25 * time.Second // and a quick check has its time when a harness calls the hook
	t.Setenv("HOME", dir)
	write("repo/bin/check", "#!/bin/sh\nexit 1\n")
	event := `{"session_id": "s", "cwd": "` + dir + `/repo"}`
	Run("turn-start", []string{"--agent", "hermes"}, strings.NewReader(event))
	write("repo/a.txt", "four")
	if got := Run("stop", []string{"--agent", "hermes"}, strings.NewReader(event)); !strings.Contains(got.Stderr, failedMark) {
		t.Errorf("a quick check: %+v", got)
	}
}
