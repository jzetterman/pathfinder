package edit

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Read gives a file's text and the real file behind any links. A missing file has no text,
// exists is false, and target is where it would go.
func Read(path string) (text, target string, exists bool, err error) {
	target, err = filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return "", "", false, fmt.Errorf("%s links to a file that is not there", path)
		}
		target, err = Real(path)
		return "", target, false, err
	}
	if err != nil {
		return "", "", false, err
	}
	data, err := os.ReadFile(target)
	return string(data), target, err == nil, err
}

// Real gives the real path of a file: the folders above it can be links, and can be missing. It
// does not follow the file itself.
func Real(path string) (string, error) {
	dir := filepath.Dir(path)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil && dir != path {
		if info, err := os.Lstat(dir); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return "", fmt.Errorf("%s links to a folder that is not there", dir)
		}
		if real, err = Real(dir); err != nil {
			return "", err
		}
	}
	return filepath.Join(real, filepath.Base(path)), nil
}

// Quick is only for the tests of setup, which write tens of thousands of files. It leaves out what costs a Mac 3 to 7 ms
// each time: putting a file on the disk, for a power cut, and keeping its access list.
var Quick bool

func flush(file *os.File) error {
	if Quick {
		return nil
	}
	return file.Sync()
}

// Write replaces a file in one step, so no program reads half of it. target is the real file
// that Read gave, so a link stays a link, and one that moved since then changes nothing. The
// mode and any access list stay; a new file is the user's alone.
func Write(target, text string) error { return WriteNew(target, text, 0o600) }

// WriteNew is Write with another mode for a new file, which it has from the first moment.
func WriteNew(target, text string, mode fs.FileMode) error {
	_, err := write(target, text, mode, func() bool { return true })
	return err
}

// WriteIf is Write for a file that an open app can save at any time. It asks still at the last moment, and leaves the file
// alone when that says no.
func WriteIf(target, text string, still func() bool) (done bool, err error) {
	return write(target, text, 0o600, still)
}

func write(target, text string, mode fs.FileMode, still func() bool) (done bool, err error) {
	info, err := os.Lstat(target)
	exists := err == nil
	if exists && !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s is not a file any more", target)
	}
	if exists {
		mode = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	} else if err := makeFolder(filepath.Dir(target), 0o755); err != nil {
		return false, err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), tempName+"*")
	if err != nil {
		return false, err
	}
	defer os.Remove(temp.Name())
	if !Quick {
		if err = dropAccess(temp); err == nil && exists {
			err = keepAccess(target, temp)
		}
	}
	if err == nil {
		_, err = temp.WriteString(text)
	}
	if err = errors.Join(err, temp.Chmod(mode), flush(temp), temp.Close()); err != nil {
		return false, err
	}
	if !still() {
		return false, nil
	}
	if err := os.Rename(temp.Name(), target); err != nil {
		return false, err
	}
	return true, syncFolder(target)
}

// Link puts a link to another file or folder at target, in one step. It can replace a link, and nothing else.
func Link(to, target string) error {
	if info, err := os.Lstat(target); err == nil && info.Mode()&fs.ModeSymlink == 0 {
		return fmt.Errorf("%s is there, and is not a link", target)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := makeFolder(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	temp := filepath.Join(filepath.Dir(target), tempName+strconv.FormatUint(uint64(rand.Uint32()), 10))
	if err := os.Symlink(to, temp); err != nil {
		return err
	}
	defer os.Remove(temp)
	return Move(temp, target)
}

const tempName = ".pf-write-"

// Sweep removes what a Write that was killed left next to target, the real file. The caller
// holds the lock, so no other Write is busy there.
func Sweep(target string) {
	files, _ := os.ReadDir(filepath.Dir(target))
	for _, f := range files {
		if Leftover(f.Name()) {
			_ = os.Remove(filepath.Join(filepath.Dir(target), f.Name()))
		}
	}
}

// Leftover reports whether a file has the name of one that a Write makes, and that stays when
// something kills it.
func Leftover(name string) bool {
	number, ok := strings.CutPrefix(name, tempName)
	n, err := strconv.ParseUint(number, 10, 32)
	return ok && err == nil && strconv.FormatUint(n, 10) == number
}

// makeFolder makes a folder and those above it, and puts each of them on the disk.
func makeFolder(dir string, mode fs.FileMode) error {
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return nil
	}
	if err := makeFolder(filepath.Dir(dir), mode); err != nil {
		return err
	}
	if err := os.Mkdir(dir, mode); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return syncFolder(dir)
}

// syncFolder puts a rename or a removal on the disk, so a power cut cannot undo an earlier
// step and keep a later one.
func syncFolder(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return flush(dir)
}

// Move renames a file of pf's own, over one that is there.
func Move(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	return syncFolder(to)
}

// Remove deletes the real file that Read gave, or an empty folder. One that is gone already
// is fine.
func Remove(target string) error {
	if err := os.Remove(target); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	return syncFolder(target)
}
