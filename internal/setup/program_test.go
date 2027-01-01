package setup

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jzetterman/pathfinder/internal/config"
)

// fakePf is a program that only knows its version.
func fakePf(version string) string { return "#!/bin/sh\necho pf " + version + "\n" }

// upgradeTo plans an upgrade to a version.
func upgradeTo(t *testing.T, dir string, cfg config.Config, version string) func() (*Job, error) {
	from := t.TempDir() + "/pf"
	write(t, from, fakePf(version))
	return func() (*Job, error) {
		j, err := Plan(dir, cfg, "")
		if err == nil {
			err = j.Upgrade(from)
		}
		return j, err
	}
}

// hasPf checks which pf is at its place, and which copies pf keeps.
func hasPf(t *testing.T, what, dir, version string, copies int) {
	t.Helper()
	at := dir + "/.local/bin/pf"
	info, err := os.Stat(at)
	if err != nil || text(at) != fakePf(version) || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("%s: want pf %s, have %v %v\n%s", what, version, info, err, text(at))
	}
	if kept, _ := os.ReadDir(state(dir, programs)); len(kept) != copies {
		t.Errorf("%s: want %d copies, have %v", what, copies, kept)
	}
}

// TestOlderSettings: a rollback to a pf that cannot read a setting says so in the plan, before anything changes.
func TestOlderSettings(t *testing.T) {
	everyCase(t)
	old := `#!/bin/sh
case "$*" in
version) echo pf 1 ;;
"config get") echo "pf: $HOME/.config/pathfinder/config.toml: models.review is two" >&2; exit 1 ;;
"config get --profile work") echo "pf: $HOME/.config/pathfinder/config.toml: models.review is two
pf: $HOME/work/config.toml: no setting reviews" >&2; exit 1 ;;
*) echo "pf: I do not know those options" >&2; exit 1 ;;
esac
`
	dir := home(t, map[string]string{".local/bin/pf": old, ".config/pathfinder/profiles/work/config.toml": "", ".config/pathfinder/profiles/other/config.toml": ""})
	do(t, upgradeTo(t, dir, full, "2"))
	j, err := Undo(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := "  2 becomes 1\n  1 cannot use all of your settings. It says:\n" +
		"    " + dir + "/.config/pathfinder/config.toml: models.review is two\n    " + dir + "/work/config.toml: no setting reviews\n" +
		"  Its `pf apply` and `pf models` stop until you change that.\n"
	if !strings.Contains(j.Text, want) {
		t.Errorf("no %q in\n%s", want, j.Text)
	}
	undo(t, dir)
	if at := text(dir + "/.local/bin/pf"); at != old {
		t.Errorf("the old one is not back: %q", at)
	}
}

// TestStopUpgradeAnywhere stops an upgrade and its rollback after each change on the disk, and then finishes it and
// undoes it. There is an earlier upgrade, so the copies for its rollback are there too.
func TestStopUpgradeAnywhere(t *testing.T) {
	everyCase(t)
	first, second := full, full
	first.Skills = config.Skills{Enabled: true, Unslop: true}
	second.Skills = config.Skills{Enabled: true, Correct: true}
	second.Instructions.Name = "Ada"
	start := func() string {
		dir := home(t, map[string]string{claudeFile: mine, ".local/bin/pf": fakePf("1")})
		do(t, upgradeTo(t, dir, first, "2"))
		return dir
	}
	dir := start()
	old := tree(t, dir)
	hasPf(t, "the first upgrade", dir, "2", 2)
	do(t, upgradeTo(t, dir, second, "3"))
	new := tree(t, dir)
	hasPf(t, "the second upgrade", dir, "3", 2)
	j, err := upgradeTo(t, dir, second, "4")()
	if err != nil || !strings.HasPrefix(j.Text, "The program: ") || !strings.HasPrefix(j.Unchanged, "No change:\n") {
		t.Errorf("only the program changes: %v\n%s\n%s", err, j.Text, j.Unchanged)
	}
	undo(t, dir)
	same(t, "undone", tree(t, dir), old)
	hasPf(t, "undone", dir, "2", 0)

	for _, way := range []string{Apply, Rollback} {
		steps := 0
		for n := 1; ; n++ {
			run := func() (string, bool) {
				dir := start()
				if way == Apply {
					return dir, cut(t, n, upgradeTo(t, dir, second, "3"))
				}
				do(t, upgradeTo(t, dir, second, "3"))
				return dir, cut(t, n, func() (*Job, error) { return Undo(dir) })
			}
			dir, stopped := run()
			if !stopped {
				break
			}
			steps++
			name := fmt.Sprintf("%s stopped at %d", way, n)
			at := text(dir + "/.local/bin/pf")
			if at != fakePf("2") && at != fakePf("3") {
				t.Errorf("%s: half a program: %q", name, at)
			}
			switch {
			case open(t, dir) == "" && at == fakePf("2") && way == Apply: // it had not started, so the first one is still the last
				undo(t, dir)
				hasPf(t, name+", the first undone", dir, "1", 0)
			case open(t, dir) == "" && way == Apply: // it was as good as done
				same(t, name, tree(t, dir), new)
				apply(t, dir, second, "") // drops the copy that nothing needs any more
				hasPf(t, name, dir, "3", 2)
			case open(t, dir) == "" && at == fakePf("3"): // the rollback had not started
				undo(t, dir)
				same(t, name+", again", tree(t, dir), old)
				hasPf(t, name+", again", dir, "2", 0)
			case open(t, dir) == "":
				same(t, name, tree(t, dir), old)
			case way == Apply:
				resume(t, dir)
				same(t, name+", finished", tree(t, dir), new)
				hasPf(t, name+", finished", dir, "3", 2)
				undo(t, dir)
				same(t, name+", finished and undone", tree(t, dir), old)
				hasPf(t, name+", finished and undone", dir, "2", 0)

				dir, _ = run()
				undo(t, dir)
				same(t, name+", undone", tree(t, dir), old)
				if text(dir+"/.local/bin/pf") != fakePf("2") {
					t.Errorf("%s, undone: the program is %q", name, text(dir+"/.local/bin/pf"))
				}
				if j, err := Undo(dir); err != nil || j == nil { // the first upgrade can still go back
					t.Errorf("%s, undone: %v %v", name, j, err)
				}
				undo(t, dir)
				hasPf(t, name+", undone twice", dir, "1", 0)
			default:
				undo(t, dir) // the rest of it
				same(t, name+", finished", tree(t, dir), old)
				hasPf(t, name+", finished", dir, "2", 0)
			}
		}
		if steps < 8 {
			t.Errorf("%s has only %d steps", way, steps)
		}
	}
}

func TestUpgradeAlone(t *testing.T) {
	start := func() string {
		return home(t, map[string]string{claudeFile: mine, ".local/bin/pf": fakePf("1")})
	}
	at := "/.local/bin/pf"
	alone := func(dir, version string) func() (*Job, error) {
		from := t.TempDir() + "/pf"
		write(t, from, fakePf(version))
		return func() (*Job, error) {
			j, err := Nothing(dir)
			if err == nil {
				err = j.Upgrade(from)
			}
			return j, err
		}
	}

	dir := start()
	before := tree(t, dir)
	do(t, alone(dir, "2")).has(t, "1 becomes 2")
	hasPf(t, "alone", dir, "2", 2)
	same(t, "alone", tree(t, dir), before)
	if Applied(dir) {
		t.Error("pf counts as set up")
	}
	if j := do(t, alone(dir, "2")); j.Changes != 0 {
		t.Errorf("again: %d changes\n%s", j.Changes, j.Text)
	}
	hasPf(t, "again", dir, "2", 2)

	// Another way of installing put a third one there.
	write(t, dir+at, fakePf("9"))
	undo(t, dir).has(t, "stays, since another pf is there by now")
	hasPf(t, "another one", dir, "9", 0)

	// The program is gone.
	dir = start()
	do(t, alone(dir, "2"))
	os.Remove(dir + at)
	undo(t, dir)
	hasPf(t, "gone", dir, "1", 0)

	// It is gone, and each write of a new file is a program from its first moment.
	dir = start()
	do(t, alone(dir, "2"))
	os.Remove(dir + at)
	step = func() {
		for _, path := range []string{dir + at, state(dir, programs+"/"+sum(fakePf("1"))), state(dir, programs+"/"+sum(fakePf("2")))} {
			if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o100 == 0 {
				t.Errorf("%s has mode %v", path, info.Mode())
			}
		}
	}
	undo(t, dir)
	do(t, alone(dir, "2"))
	step = func() {}

	// A link stays a link.
	dir = start()
	os.Rename(dir+at, dir+"/real")
	os.Symlink(dir+"/real", dir+at)
	do(t, alone(dir, "2"))
	if link, err := os.Readlink(dir + at); err != nil || text(dir+"/real") != fakePf("2") {
		t.Errorf("the link: %q %v %q", link, err, text(dir+"/real"))
	}

	// The copy of the old one is gone.
	dir = start()
	do(t, alone(dir, "2"))
	os.RemoveAll(state(dir, programs))
	undo(t, dir).has(t, "stays, since pf has no copy of 1 any more")
	hasPf(t, "no copy", dir, "2", 0)

	// It changes between the plan and the yes, and during the run.
	dir = start()
	j, err := alone(dir, "2")()
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir+at, fakePf("9"))
	if err := j.Do(); err == nil || !strings.Contains(err.Error(), "changed while pf ran") || open(t, dir) != "" {
		t.Errorf("changed before the run: %v, open is %q", err, open(t, dir))
	}
	dir = start()
	count := 0
	step = func() {
		if count++; count == 3 { // the record is on the disk
			write(t, dir+at, fakePf("9"))
		}
	}
	defer func() { step = func() {} }()
	if j, err = alone(dir, "2")(); err != nil {
		t.Fatal(err)
	}
	if err := j.Do(); err == nil || !strings.Contains(err.Error(), "changed while pf ran") || open(t, dir) != Apply {
		t.Errorf("changed during the run: %v, open is %q", err, open(t, dir))
	}
	resume(t, dir)
	hasPf(t, "changed during the run", dir, "9", 2)

	// An uninstall leaves the program, and no copies.
	dir = start()
	do(t, upgradeTo(t, dir, full, "2"))
	uninstall(t, dir)
	hasPf(t, "uninstalled", dir, "2", 0)
	if _, err := os.Stat(state(dir, "")); err == nil {
		t.Error("the state folder stayed")
	}
}

func sum(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// TestUpgradeMeetsOthers: another run of pf is busy at the same time.
func TestUpgradeMeetsOthers(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: mine, ".local/bin/pf": fakePf("1")})
	apply(t, dir, full, "")
	download, err := NewFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := NewFolder(dir)
	os.Chtimes(old, time.Now().Add(-48*time.Hour), time.Now().Add(-48*time.Hour))
	apply(t, dir, hooksOnly, "")
	if _, err := os.Stat(download); err != nil {
		t.Errorf("an apply removed a download that is busy: %v", err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("an old download stayed")
	}

	// As soon as an uninstall gives up the lock, an upgrade does all of its work.
	j, err := Remove(dir)
	if err != nil {
		t.Fatal(err)
	}
	upgraded := false
	step = func() {
		if _, err := os.Stat(state(dir, "lock")); err != nil && !upgraded && text(state(dir, lastFile)) == "" && open(t, dir) == "" {
			upgraded = true
			do(t, upgradeTo(t, dir, full, "2"))
			write(t, state(dir, programs+"/next"), "") // and the next one saves a copy, before its record
		}
	}
	defer func() { step = func() {} }()
	write(t, state(dir, "lock"), "")
	if err := j.Do(); err != nil || !upgraded {
		t.Fatal(err, upgraded)
	}
	step = func() {}
	hasPf(t, "after the uninstall", dir, "2", 3)
	undo(t, dir)
	hasPf(t, "undone", dir, "1", 0)
}

// TestUpgradeSkips: an upgrade that has to skip a file still brings the program.
func TestUpgradeSkips(t *testing.T) {
	dir := home(t, map[string]string{claudeFile: "{broken", ".local/bin/pf": fakePf("1")})
	j := do(t, upgradeTo(t, dir, full, "2"))
	if !j.Skipped {
		t.Error("nothing was skipped")
	}
	hasPf(t, "skipped", dir, "2", 2)
	// The file goes bad after the upgrade: the rollback waits, and the new pf stays to finish it.
	dir = home(t, map[string]string{claudeFile: mine, ".local/bin/pf": fakePf("1")})
	do(t, upgradeTo(t, dir, full, "2"))
	good := text(dir + "/" + claudeFile)
	write(t, dir+"/"+claudeFile, "{broken")
	undo(t, dir)
	hasPf(t, "a rollback that waits", dir, "2", 2)
	if path, version := Finisher(dir); version != "2" || text(path) != fakePf("2") {
		t.Errorf("the finisher is %q, %q", path, version)
	}
	write(t, dir+"/"+claudeFile, good)
	undo(t, dir)
	hasPf(t, "a rollback that waited", dir, "1", 0)
	if path, _ := Finisher(dir); path != "" {
		t.Errorf("there is a finisher: %q", path)
	}
}
