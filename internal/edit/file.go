package edit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
		return "", missing(path), false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	data, err := os.ReadFile(target)
	return string(data), target, err == nil, err
}

// missing is the real path of a file that is not there: the folders above it can be links.
func missing(path string) string {
	dir := filepath.Dir(path)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil && dir != path {
		real = missing(dir)
	}
	return filepath.Join(real, filepath.Base(path))
}

// Write replaces a file in one step, so no program reads half of it. A link stays a link:
// the file behind it changes. The mode and any access list stay; a new file is the user's alone.
func Write(path, text string) error {
	_, target, exists, err := Read(path)
	if err != nil {
		return err
	}
	mode := fs.FileMode(0o600)
	if exists {
		info, err := os.Stat(target)
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	} else if err := makeFolder(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), tempName+"*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if exists {
		err = keepAccess(target, temp)
	}
	if err == nil {
		_, err = temp.WriteString(text)
	}
	if err = errors.Join(err, temp.Chmod(mode), temp.Sync(), temp.Close()); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), target); err != nil {
		return err
	}
	return syncFolder(target)
}

const tempName = ".pf-write-"

// Sweep removes what a Write that was killed left next to target, the real file. The caller
// holds the lock, so no other Write is busy there.
func Sweep(target string) {
	files, _ := os.ReadDir(filepath.Dir(target))
	for _, f := range files {
		if number, ok := strings.CutPrefix(f.Name(), tempName); ok && strings.Trim(number, "0123456789") == "" {
			_ = os.Remove(filepath.Join(filepath.Dir(target), f.Name()))
		}
	}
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
	return dir.Sync()
}

// Move renames a file of pf's own, over one that is there.
func Move(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	return syncFolder(to)
}

// Remove deletes the file behind any links. One that is gone already is fine.
func Remove(path string) error {
	_, target, exists, err := Read(path)
	if err != nil || !exists {
		return err
	}
	if err := os.Remove(target); err != nil {
		return err
	}
	return syncFolder(target)
}
