package edit

import (
	"fmt"
	"os"
	"os/exec"
)

// dropAccess takes away the access list (ACL) that a new file got from its folder. Go cannot
// reach those on macOS.
func dropAccess(new *os.File) error {
	if out, err := exec.Command("/bin/chmod", "-N", new.Name()).CombinedOutput(); err != nil {
		return fmt.Errorf("chmod -N: %w: %s", err, out)
	}
	return nil
}

// keepAccess gives the new file the access list of the old one. cp -p copies it, together
// with the text.
func keepAccess(old string, new *os.File) error {
	if out, err := exec.Command("/bin/cp", "-p", old, new.Name()).CombinedOutput(); err != nil {
		return fmt.Errorf("cp -p: %w: %s", err, out)
	}
	return new.Truncate(0)
}
