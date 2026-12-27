package edit

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Lock lets one pf at a time change files for this home folder. It waits up to limit for
// another one to finish. The lock ends with unlock, or when the process does.
func Lock(home string, limit time.Duration) (unlock func(), err error) {
	path := filepath.Join(home, ".local/state/pathfinder/lock")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(limit); ; time.Sleep(20 * time.Millisecond) {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) || time.Now().After(end) {
			f.Close()
			if errors.Is(err, syscall.EWOULDBLOCK) {
				err = errors.New("another pf is changing files. Try again when it is done")
			}
			return nil, err
		}
	}
}
