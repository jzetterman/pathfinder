package wsl

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLookPath: in WSL, a program for Windows does not count, nor does a link to it.
func TestLookPath(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	on := On
	t.Cleanup(func() { On = on })
	program := func(folder string, names ...string) string {
		os.MkdirAll(folder, 0o755)
		for _, name := range names {
			if err := os.WriteFile(folder+"/"+name, []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return folder
	}
	windows, linux := program(dir+"/npm", "codex", "codex.cmd"), program(dir+"/bin", "codex")
	scoop := program(dir+"/shims", "codex", "codex.exe")
	links := dir + "/links"
	os.Mkdir(links, 0o755)
	os.Symlink(windows+"/codex", links+"/codex")
	for _, c := range []struct {
		wsl        bool
		path, want string
	}{
		{true, windows + ":" + links + ":" + linux, linux + "/codex"},
		{true, windows + ":" + links, ""},
		{true, scoop + "::" + linux, linux + "/codex"},
		{false, windows + ":" + linux, windows + "/codex"},
	} {
		On = func() bool { return c.wsl }
		t.Setenv("PATH", c.path)
		if got, err := LookPath("codex"); got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("WSL %v, PATH %s: got %q, %v", c.wsl, c.path, got, err)
		}
	}
}
