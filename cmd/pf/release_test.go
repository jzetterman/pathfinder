package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// TestInstallScript builds a release for this computer and installs it with the script, as `curl ... | sh` does.
func TestInstallScript(t *testing.T) {
	const version = "0.1.0"
	web := t.TempDir()
	dist := filepath.Join(web, "download/v"+version)
	if out, err := exec.Command("../../bin/release", version, dist, runtime.GOOS+"/"+runtime.GOARCH).CombinedOutput(); err != nil {
		t.Fatalf("bin/release: %v\n%s", err, out)
	}
	var during atomic.Value // the server calls it
	files := http.FileServer(http.Dir(web))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		during.Load().(func())()
		files.ServeHTTP(w, r)
	}))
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
			want: []string{"Installed ", "Done.", "is not on your PATH", ">> ~/.zshrc"}},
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
			write(packed, pack("not a program"), 0o644)
			sums(t, dist)
		}},
		{name: "no file for this computer", pf: "none", want: []string{"could not download"}, before: func(string) {
			os.Remove(packed)
		}},
		{name: "a script from the source", script: read("../../install.sh"), pf: "none", want: []string{"has no version"}},
		{name: "an empty program", pf: "none", want: []string{"does not run on this computer"}, before: func(string) {
			write(packed, pack(""), 0o644)
			sums(t, dist)
		}},
		{name: "another program comes during the download", pf: "#!/bin/sh\n", want: []string{"is another program"}, before: func(home string) {
			during.Store(func() { write(place(home), []byte("#!/bin/sh\n"), 0o755) })
		}},
		{name: "a folder comes during the download", pf: "none", want: []string{"is another program"}, before: func(home string) {
			during.Store(func() { os.MkdirAll(place(home), 0o755) })
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			write(packed, good, 0o644)
			sums(t, dist)
			home, temp := t.TempDir(), t.TempDir()
			during.Store(func() {})
			if c.before != nil {
				c.before(home)
			}
			if c.script == nil {
				c.script = script
			}
			cmd := exec.Command("sh", append([]string{"-s", "--"}, c.args...)...)
			cmd.Stdin = bytes.NewReader(c.script)
			cmd.Env = []string{"HOME=" + home, "TMPDIR=" + temp, "SHELL=/bin/zsh", "PATH=" + home + "/first:/usr/bin:/bin:/usr/sbin:/sbin", "PF_RELEASES=" + server.URL}
			out, err := cmd.CombinedOutput()
			if (err == nil) != c.ok {
				t.Errorf("the script gave %v\n%s", err, out)
			}
			for all := out; len(c.want) > 0; c.want = c.want[1:] {
				want := c.want[0]
				_, rest, found := strings.Cut(string(out), want)
				if out = []byte(rest); !found {
					t.Errorf("no %q after the one before it:\n%s", want, all)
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

// TestPathLine: bash on a Mac reads only the first of three files when it starts, so a new one would hide the others.
func TestPathLine(t *testing.T) {
	text, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.LastIndex(string(text), `main "$@"`)
	for _, c := range []struct{ os, shell, have, want string }{
		{"darwin", "/bin/bash", "", ".bash_profile"},
		{"darwin", "/bin/bash", ".profile", ".profile"},
		{"darwin", "/bin/bash", ".profile .bash_login", ".bash_login"},
		{"darwin", "/bin/bash", ".profile .bash_profile", ".bash_profile"},
		{"darwin", "/bin/zsh", ".profile", ".zshrc"},
		{"linux", "/bin/bash", ".profile", ".bashrc"},
	} {
		home := t.TempDir()
		for _, name := range strings.Fields(c.have) {
			os.WriteFile(filepath.Join(home, name), nil, 0o644)
		}
		cmd := exec.Command("sh", "-c", string(text[:start])+"path\n}")
		cmd.Env = []string{"HOME=" + home, "SHELL=" + c.shell, "PATH=/usr/bin:/bin", "os=" + c.os, "folder=" + home + "/.local/bin", "pf=" + home + "/.local/bin/pf"}
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), ">> ~/"+c.want+"\n") {
			t.Errorf("%v: %v\n%s", c, err, out)
		}
	}
}

// TestHalfAScript cuts the script off at each place near its end, where the shell has all of main already.
func TestHalfAScript(t *testing.T) {
	text, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(text)
	end := strings.LastIndex(script, "}")
	for cut := strings.LastIndex(script, `"$pf" install`); cut < end; cut++ {
		out, err := exec.Command("sh", "-c", script[:cut]).CombinedOutput()
		if strings.Contains(string(out), "has no version") { // main says this first
			t.Errorf("a script cut off after %q runs: %v", script[max(0, cut-20):cut], err)
		}
	}
	if out, _ := exec.Command("sh", "-c", script[:end+1]).CombinedOutput(); !strings.Contains(string(out), "has no version") {
		t.Errorf("the whole script does not run: %s", out)
	}
}

func pack(text string) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte(text))
	w.Close()
	return b.Bytes()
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

// TestUpgrade upgrades one built release to the next, goes back, and lets the old one meet an upgrade that was cut off.
func TestUpgrade(t *testing.T) {
	const old, new = "0.1.0-beta.1", "0.1.0"
	web := t.TempDir()
	var newest atomic.Value // the server reads it
	newest.Store(old)
	for _, version := range []string{old, new} {
		folder := filepath.Join(web, "releases/download/v"+version)
		if out, err := exec.Command("../../bin/release", version, folder, runtime.GOOS+"/"+runtime.GOARCH).CombinedOutput(); err != nil {
			t.Fatalf("bin/release: %v\n%s", err, out)
		}
	}
	files := http.FileServer(http.Dir(web))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			http.Redirect(w, r, "/o/r/releases/tag/v"+newest.Load().(string), http.StatusFound)
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer server.Close()
	home := newHome(t, false)
	t.Setenv("PF_RELEASES", server.URL+"/releases")
	place, state := filepath.Join(home, ".local/bin/pf"), filepath.Join(home, ".local/state/pathfinder")
	settings := filepath.Join(home, ".claude/settings.json")
	run := func(ok bool, args string, want ...string) {
		t.Helper()
		out, err := exec.Command(place, strings.Fields(args)...).CombinedOutput()
		if (err == nil) != ok {
			t.Errorf("pf %s: %v\n%s", args, err, out)
		}
		for _, w := range want {
			if !strings.Contains(string(out), w) {
				t.Errorf("pf %s: no %q in\n%s", args, w, out)
			}
		}
	}
	is := func(version string) { t.Helper(); run(true, "version", "pf "+version+"\n") }
	text := func(path string) string { data, _ := os.ReadFile(path); return string(data) }

	if _, err := pf(home, "upgrade", ""); err == nil || !strings.Contains(err.Error(), "not there yet") {
		t.Errorf("without a pf: %v", err)
	}
	install := exec.Command("/bin/sh", filepath.Join(web, "releases/download/v"+old, "install.sh"), "--yes", "--harness", "claude")
	install.Env = append(os.Environ(), "PATH=/usr/bin:/bin:/usr/sbin:/sbin")
	if out, err := install.CombinedOutput(); err != nil {
		t.Fatalf("install.sh: %v\n%s", err, out)
	}
	is(old)
	os.WriteFile(web+"/old", []byte(text(place)), 0o700)
	run(true, "upgrade --yes", "there is nothing to do")
	newest.Store(new)
	run(true, "upgrade --check", "pf "+new+" is out. You have "+old+".", "/releases/tag/v"+new, "pf upgrade")
	run(true, "upgrade --dry-run", old+" becomes "+new, "Nothing changed.")
	run(false, "upgrade", "needs --yes")
	is(old)
	if left, _ := os.ReadDir(state + "/programs"); len(left) != 0 {
		t.Errorf("a download stayed: %v", left)
	}
	before := text(settings)
	run(true, "upgrade --yes", old+" becomes "+new, "Done.")
	is(new)
	record := text(state + "/last.json")
	run(true, "upgrade", "there is nothing to do")
	run(true, "rollback --yes", new+" becomes "+old)
	is(old)
	if text(settings) != before {
		t.Errorf("the settings of Claude Code are now\n%s", text(settings))
	}

	// As if the power went right before the last step: the old pf is still there, and the record is open.
	again := func() {
		run(true, "upgrade --yes")
		if err := os.Rename(state+"/last.json", state+"/run.json"); err != nil {
			t.Fatal(err)
		}
		var kept struct {
			Program struct{ Old struct{ Hash string } }
		}
		if err := json.Unmarshal([]byte(record), &kept); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(state+"/programs/"+kept.Program.Old.Hash, place+".new"); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(state+"/programs/"+kept.Program.Old.Hash, []byte(text(place+".new")), 0o700)
		os.Rename(place+".new", place)
		is(old)
	}
	again()
	run(false, "upgrade --yes", "the last apply is not finished")
	run(false, "apply --program --yes", "the last apply is not finished") // from an upgrade that waited for its yes
	run(true, "apply --yes", "pf "+new+" started the upgrade", "This finishes it", old+" becomes "+new, "Done.")
	is(new)
	run(true, "rollback --yes")
	again()
	run(true, "rollback --yes", "pf "+new+" started the upgrade", "This undoes it", old+" is there already", "Done.")
	is(old)
	if text(settings) != before {
		t.Errorf("undone, the settings of Claude Code are now\n%s", text(settings))
	}

	// Without the setup, an upgrade does not add it.
	run(true, "uninstall --yes")
	before = text(settings)
	run(true, "upgrade --yes", old+" becomes "+new, "Done.")
	is(new)
	if left, _ := os.ReadDir(home + "/.claude/skills"); text(settings) != before || len(left) > 0 {
		t.Errorf("the upgrade set up Claude Code: %v\n%s", left, text(settings))
	}
	run(true, "rollback --yes")
	again()
	run(true, "apply --yes", "Done.")
	if _, err := os.Stat(state + "/models.json"); err == nil {
		t.Error("the rest of an upgrade without the setup picked models")
	}

	// A download that was slow, while another upgrade went further.
	slow := filepath.Join(home, "slow")
	os.WriteFile(slow, []byte(text(web+"/old")), 0o700)
	if out, err := exec.Command(slow, "apply", "--program", "--yes").CombinedOutput(); err == nil || !strings.Contains(string(out), "it is newer than "+old) {
		t.Errorf("an older one: %v\n%s", err, out)
	}
	is(new)
	run(true, "rollback --yes")
}

func TestReleaseVersion(t *testing.T) {
	for _, version := range []string{"", "v0.1.0", "0.1", "0.1.0-beta", "00.1.0", "0.1.0 -X main.x=y", "0.1.0/../x"} {
		if out, err := exec.Command("../../bin/release", version, filepath.Join(t.TempDir(), "dist")).CombinedOutput(); err == nil {
			t.Errorf("bin/release took %q\n%s", version, out)
		}
	}
}
