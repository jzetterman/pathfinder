package main

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestInstallScript builds a release for this computer and installs it with the script, as `curl ... | sh` does.
func TestInstallScript(t *testing.T) {
	const version = "2.0.0-beta.9"
	web := t.TempDir()
	dist := filepath.Join(web, "v"+version)
	if out, err := exec.Command("../../bin/release", version, dist, runtime.GOOS+"/"+runtime.GOARCH).CombinedOutput(); err != nil {
		t.Fatalf("bin/release: %v\n%s", err, out)
	}
	server := httptest.NewServer(http.FileServer(http.Dir(web)))
	defer server.Close()
	read := func(path string) []byte {
		t.Helper()
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	write := func(path string, text []byte, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, text, mode); err != nil {
			t.Fatal(err)
		}
	}
	script := read(filepath.Join(dist, "install.sh"))
	packed := filepath.Join(dist, "pf-"+runtime.GOOS+"-"+runtime.GOARCH+".gz")
	good := read(packed)
	place := func(home string) string { return filepath.Join(home, ".local/bin/pf") }

	for _, c := range []struct {
		name   string
		script []byte
		before func(home string)
		args   []string
		ok     bool
		want   []string
		pf     string // what is at ~/.local/bin/pf after it: "new", "none" or its text
	}{
		{name: "first install", args: []string{"--yes", "--harness", "claude"}, ok: true, pf: "new",
			want: []string{"Installed ", "is not on your PATH", "Done."}},
		{name: "without a terminal", args: []string{"--harness", "claude"}, pf: "new", want: []string{"Installed ", "needs --yes"}},
		{name: "an older pf is there", args: []string{"--dry-run"}, ok: true, pf: "new", before: func(home string) {
			write(place(home), []byte("\x00path\tgithub.com/jzetterman/pathfinder/cmd/pf\n"), 0o755)
		}},
		{name: "another pf comes first", args: []string{"--dry-run"}, ok: true, pf: "new", want: []string{"your shell runs another program"},
			before: func(home string) { write(filepath.Join(home, "first/pf"), []byte("#!/bin/sh\n"), 0o755) }},
		{name: "another program is there", pf: "#!/bin/sh\n", want: []string{"is another program"}, before: func(home string) {
			write(place(home), []byte("#!/bin/sh\n"), 0o755)
		}},
		{name: "a link to nothing is there", pf: "none", want: []string{"is another program"}, before: func(home string) {
			write(filepath.Join(home, ".local/bin/other"), nil, 0o755)
			if err := os.Symlink("gone", place(home)); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "a damaged download", pf: "none", want: []string{"does not match its checksum"}, before: func(string) {
			write(packed, append(bytes.Clone(good), 0), 0o644)
		}},
		{name: "a program that does not run", pf: "none", want: []string{"does not run on this computer"}, before: func(string) {
			var garbage bytes.Buffer
			w := gzip.NewWriter(&garbage)
			w.Write([]byte("not a program"))
			w.Close()
			write(packed, garbage.Bytes(), 0o644)
			sums(t, dist)
		}},
		{name: "no file for this computer", pf: "none", want: []string{"could not download"}, before: func(string) {
			os.Remove(packed)
		}},
		{name: "a script from the source", script: read("../../install.sh"), pf: "none", want: []string{"has no version"}},
		{name: "half a script", script: script[:bytes.LastIndex(script, []byte("main"))], ok: true, pf: "none"},
	} {
		t.Run(c.name, func(t *testing.T) {
			write(packed, good, 0o644)
			sums(t, dist)
			home, temp := t.TempDir(), t.TempDir()
			if c.before != nil {
				c.before(home)
			}
			if c.script == nil {
				c.script = script
			}
			cmd := exec.Command("sh", append([]string{"-s", "--"}, c.args...)...)
			cmd.Stdin = bytes.NewReader(c.script)
			cmd.Env = []string{"HOME=" + home, "TMPDIR=" + temp, "PATH=" + home + "/first:/usr/bin:/bin:/usr/sbin:/sbin", "PF_RELEASES=" + server.URL}
			out, err := cmd.CombinedOutput()
			if (err == nil) != c.ok {
				t.Errorf("the script gave %v\n%s", err, out)
			}
			for _, want := range c.want {
				if !strings.Contains(string(out), want) {
					t.Errorf("no %q in:\n%s", want, out)
				}
			}
			switch now, err := os.ReadFile(place(home)); {
			case c.pf == "none" && err == nil:
				t.Error("there is a pf")
			case c.pf == "new":
				if out, err := exec.Command(place(home), "version").Output(); string(out) != "pf "+version+"\n" {
					t.Errorf("pf version gave %q, %v", out, err)
				}
			case c.pf != "none" && string(now) != c.pf:
				t.Errorf("the other program changed to %q", now)
			}
			left, _ := filepath.Glob(filepath.Join(home, ".local/bin/.pf.*"))
			if more, _ := os.ReadDir(temp); len(left)+len(more) > 0 {
				t.Errorf("the script left files behind: %v %v", left, more)
			}
		})
	}
}

// sums writes the checksums of a release again.
func sums(t *testing.T, dist string) {
	t.Helper()
	out, err := exec.Command("sh", "-c", `cd "$1" && rm -f checksums.txt && if command -v sha256sum >/dev/null; then sha256sum *; else shasum -a 256 *; fi`, "sh", dist).Output()
	if err == nil {
		err = os.WriteFile(filepath.Join(dist, "checksums.txt"), out, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestReleaseVersion(t *testing.T) {
	for _, version := range []string{"", "v2.0.0", "2.0", "2.0.0-beta", "02.0.0", "2.0.0 -X main.x=y", "2.0.0/../x"} {
		if out, err := exec.Command("../../bin/release", version, filepath.Join(t.TempDir(), "dist")).CombinedOutput(); err == nil {
			t.Errorf("bin/release took %q\n%s", version, out)
		}
	}
}
