package edit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Lock lets one pf at a time change files for this home folder. It waits up to limit for
// another one to finish. The lock ends with unlock, or when the process does.
func Lock(home string, limit time.Duration) (unlock func(), err error) {
	path := filepath.Join(home, ".local/state/pathfinder/lock")
	for end := time.Now().Add(limit); ; time.Sleep(20 * time.Millisecond) {
		if err := makeFolder(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if errors.Is(err, fs.ErrNotExist) && time.Now().Before(end) {
			continue // an uninstall just removed the folder
		}
		if err != nil {
			return nil, err
		}
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			// An uninstall removes the file, and then a lock on it keeps nobody out.
			mine, _ := f.Stat()
			if now, err := os.Stat(path); err == nil && os.SameFile(mine, now) {
				return func() { f.Close() }, nil
			}
			err = syscall.EINTR
		}
		f.Close()
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) || time.Now().After(end) {
			if errors.Is(err, syscall.EWOULDBLOCK) {
				err = errors.New("another pf is changing files. Try again when it is done")
			}
			return nil, err
		}
	}
}
