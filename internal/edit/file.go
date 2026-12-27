package edit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
// the file behind it changes. The mode stays; a new file is the user's alone.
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
	} else if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".pf-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.WriteString(text)
	if err = errors.Join(err, temp.Chmod(mode), temp.Sync(), temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}
