package wsl

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLookPath: in WSL, a program on a Windows drive does not count, nor does a link to it.
func TestLookPath(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	on, drives := On, Drives
	t.Cleanup(func() { On, Drives = on, drives })
	Drives = dir + "/mnt"
	program := func(folder string) string {
		os.MkdirAll(folder, 0o755)
		if err := os.WriteFile(folder+"/codex", []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return folder
	}
	windows, linux, disk := program(Drives+"/c/npm"), program(dir+"/bin"), program(Drives+"/data")
	links := dir + "/links"
	os.Mkdir(links, 0o755)
	os.Symlink(windows+"/codex", links+"/codex")
	for _, c := range []struct {
		wsl        bool
		path, want string
	}{
		{true, windows + ":" + links + ":" + linux, linux + "/codex"},
		{true, windows + ":" + links, ""},
		{true, windows + ":" + disk, disk + "/codex"}, // a Linux disk at /mnt/data
		{false, windows + ":" + linux, windows + "/codex"},
	} {
		On = func() bool { return c.wsl }
		t.Setenv("PATH", c.path)
		if got, err := LookPath("codex"); got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("WSL %v, PATH %s: got %q, %v", c.wsl, c.path, got, err)
		}
	}
}
