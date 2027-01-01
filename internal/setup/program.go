package setup

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
)

// An upgrade is an apply by the new pf that also puts itself at Program, as the last write. It first keeps a
// copy of both programs, each under its checksum:
//   - the old one, for a rollback
//   - the new one, since only that one surely understands the record that it wrote. If the run is cut off,
//     an older pf at Program hands it the rest. See Finisher.
//
// A copy stays as long as run.json or last.json names it.
const programs = "programs"

type program struct {
	Hash    string `json:"hash"`
	Version string `json:"version"`
}

// programChange is what an upgrade does to Program. It keeps this order in a rollback too, so New is always the
// one that wrote the record.
type programChange struct {
	Old program `json:"old"`
	New program `json:"new"`
}

func programPath(home string) string { return filepath.Join(home, strings.TrimPrefix(Program, "~/")) }

// NewFolder makes a folder for a download. A run on a later day removes one that stays behind.
func NewFolder(home string) (string, error) {
	if err := os.MkdirAll(state(home, programs), 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(state(home, programs), "download-")
}

// Version gives the version of the pf at Program. Call Ready first: this runs it.
func Version(home string) (string, error) { return versionOf(programPath(home)) }

func versionOf(path string) (string, error) {
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second) // a Mac checks a new program first
	defer stop()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return "", fmt.Errorf("%s version: %w", path, err)
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "pf "), nil
}

// hash gives the checksum of a file, or "" when there is none.
func hash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), err
}

// Nothing is a run that changes nothing yet. Upgrade uses it for a pf that is not set up.
func Nothing(home string) (*Job, error) {
	notes, skills, err := loadNotes(home)
	if err != nil {
		return nil, err
	}
	return newJob(home, record{Version: fileVersion, Kind: Apply, Notes: notes, SkillNotes: skills}, nil), nil
}

// Upgrade adds to an apply that it puts the program from at Program.
func (j *Job) Upgrade(from string) (err error) {
	var c programChange
	for path, p := range map[string]*program{programPath(j.home): &c.Old, from: &c.New} {
		if p.Hash, err = hash(path); err != nil {
			return err
		}
		if p.Version, err = versionOf(path); err != nil {
			return err
		}
	}
	if c.Old.Hash == c.New.Hash {
		return nil
	}
	j.record.Program, j.from = &c, from
	return j.planProgram()
}

// Upgrades reports whether the job is an upgrade, or takes one back.
func (j *Job) Upgrades() bool { return j.record.Program != nil }

// goal gives the program that a run should leave at Program, and the one it takes away.
func (j *Job) goal() (goal, other program) {
	c := j.record.Program
	if j.undo || j.record.Kind == Rollback {
		return c.Old, c.New
	}
	return c.New, c.Old
}

// planProgram works out what the run does with Program.
func (j *Job) planProgram() error {
	if j.record.Program == nil {
		return nil
	}
	goal, other := j.goal()
	now, err := hash(programPath(j.home))
	if err != nil {
		return err
	}
	does := goal.Version + " is there already"
	switch now {
	case goal.Hash:
	case other.Hash, "":
		if j.from == "" { // the copy that an earlier run kept
			if kept, _ := hash(state(j.home, programs+"/"+goal.Hash)); kept != goal.Hash {
				does = "stays, since pf has no copy of " + goal.Version + " any more"
				break
			}
		}
		does, j.replaces = other.Version+" becomes "+goal.Version, true
		if j.from == "" && goal == j.record.Program.Old {
			does += complaints(j.home, goal)
		}
		j.Changes++
	default:
		does = "stays, since another pf is there by now"
	}
	j.Text += fmt.Sprintf("The program: %s\n  %s\n\n", Program, does)
	return nil
}

// complaints tells what an older pf says about the settings, which can have something that it does not know. It gives ""
// if there is nothing.
func complaints(home string, p program) string {
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	asks := [][]string{{"config", "get"}}
	own, _ := filepath.Glob(config.ProfilePath(home, "*"))
	for _, path := range own {
		asks = append(asks, []string{"config", "get", "--profile", filepath.Base(filepath.Dir(path))})
	}
	var all []string
	for _, args := range asks {
		var said strings.Builder
		cmd := exec.CommandContext(ctx, state(home, programs+"/"+p.Hash), args...)
		cmd.Env, cmd.Stderr = append(os.Environ(), "HOME="+home), &said
		if cmd.Run() == nil {
			continue
		}
		for line := range strings.Lines(said.String()) {
			line = "    " + strings.TrimPrefix(strings.TrimSpace(line), "pf: ") + "\n"
			if strings.Contains(line, "config.toml") && !slices.Contains(all, line) { // one that knows no profiles says something else
				all = append(all, line)
			}
		}
	}
	if len(all) == 0 {
		return ""
	}
	return fmt.Sprintf("\n  %s cannot use all of your settings. It says:\n%s  Its `pf apply` and `pf models` stop until you change that.", p.Version, strings.Join(all, ""))
}

// keepPrograms saves a copy of both programs, before the record names them.
func (j *Job) keepPrograms(do func(error) error) error {
	c := j.record.Program
	if c == nil || j.from == "" {
		return nil
	}
	copies := func(from string, p program) error {
		return do(copyProgram(from, state(j.home, programs+"/"+p.Hash), p, 0o700))
	}
	if err := copies(programPath(j.home), c.Old); err != nil {
		return err
	}
	return copies(j.from, c.New)
}

// replace puts the right program at Program.
func (j *Job) replace(do func(error) error) error {
	if j.record.Program == nil || !j.replaces {
		return nil
	}
	goal, other := j.goal()
	path, err := edit.Real(programPath(j.home))
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(path); err == nil { // a link stays a link
		path = real
	}
	now, err := hash(path)
	if err != nil || now == goal.Hash {
		return err
	}
	if now != other.Hash && now != "" {
		return fmt.Errorf("%s changed while pf ran", Program)
	}
	edit.Sweep(path)
	return do(copyProgram(state(j.home, programs+"/"+goal.Hash), path, goal, 0o755))
}

// copyProgram writes a program in one step, since a harness can call it at any time.
func copyProgram(from, to string, p program, mode fs.FileMode) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != p.Hash {
		return fmt.Errorf("%s changed while pf ran", from)
	}
	return edit.WriteNew(to, string(data), mode)
}

// dropPrograms removes each copy that no record names, and downloads that something killed. A new one can still be busy.
func dropPrograms(home string) {
	keep := map[string]bool{}
	for _, name := range []string{runFile, lastFile} {
		var r record
		if _, err := load(state(home, name), &r); err != nil {
			return
		}
		if r.Program != nil {
			keep[r.Program.Old.Hash], keep[r.Program.New.Hash] = true, true
		}
	}
	files, _ := os.ReadDir(state(home, programs))
	for _, f := range files {
		info, err := f.Info()
		if busy := f.IsDir() && err == nil && time.Since(info.ModTime()) < 24*time.Hour; !busy && !keep[f.Name()] {
			_ = os.RemoveAll(state(home, programs+"/"+f.Name()))
		}
	}
	_ = os.Remove(state(home, programs)) // stays when something is in it
}

// Finisher gives the program that has to go on with an upgrade that was cut off, and its version. It gives "" when
// there is none, or when it is the one that asks.
func Finisher(home string) (path, version string) {
	var r struct { // no more than this, since a newer pf can have changed the rest
		Program *programChange `json:"program"`
	}
	if ok, err := load(state(home, runFile), &r); !ok || err != nil || r.Program == nil {
		return "", ""
	}
	want := r.Program.New
	path = state(home, programs+"/"+want.Hash)
	self, _ := os.Executable()
	if now, _ := hash(self); now == want.Hash {
		return "", ""
	}
	if kept, _ := hash(path); kept != want.Hash {
		return "", ""
	}
	return path, want.Version
}
