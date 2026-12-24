package hook

import (
	_ "embed"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
)

// TestPanicDoesNotBlock: Go exits 2 on a panic, and Claude Code reads 2 as "deny". One
// bug would then block every tool call.
func TestPanicDoesNotBlock(t *testing.T) {
	names["panics"] = func(*Hook, Event) Result { panic("a bug") }
	defer delete(names, "panics")
	got := Run("panics", nil, strings.NewReader("{}"))
	if got.Exit != exitFailed || got.Stdout != "" || !strings.Contains(got.Stderr, "a bug") {
		t.Errorf("got %+v", got)
	}
}

// TestDeepNesting: Go cannot recover from a stack overflow, and exits 2 there too.
func TestDeepNesting(t *testing.T) {
	g := &guard{cfg: config.Default().Guard, home: "/nonexistent"}
	for _, open := range []string{"(", "{ ", "$(", "`", "\"$(", "${x:-", "if ", "((", "[[ ! ", "bash -c '", "{a,", "$((-"} {
		for _, n := range []int{100, 20_000, 200_000} {
			g.command(strings.Repeat(open, n), "/", "/", "")
		}
	}
}

//go:embed testdata/shared.json
var sharedCases []byte

func FuzzGuard(f *testing.F) {
	var groups map[string]map[string][]string
	if err := json.Unmarshal(sharedCases, &groups); err != nil {
		f.Fatal(err)
	}
	for _, group := range groups {
		for _, commands := range group {
			for _, c := range commands {
				f.Add(c)
			}
		}
	}
	// Every rule that runs no other program.
	g := &guard{home: "/nonexistent", cfg: config.Guard{ForcePush: true, PrivateKeys: true, Paths: []string{"~/x"},
		Root: config.RootBlock, BannedModels: []string{"haiku"}, CommitText: true}}
	f.Fuzz(func(_ *testing.T, command string) { g.command(command, "/nonexistent", "/nonexistent", "") })
}
