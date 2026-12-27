package edit

import (
	"fmt"
	"os"
	"os/exec"
)

// keepAccess gives the new file the access list (ACL) of the old one. Go cannot reach those
// on macOS, and cp -p copies them, together with the text. chmod -N first takes away the one
// that the new file got from its folder.
func keepAccess(old string, new *os.File) error {
	if out, err := exec.Command("/bin/chmod", "-N", new.Name()).CombinedOutput(); err != nil {
		return fmt.Errorf("chmod -N: %w: %s", err, out)
	}
	if out, err := exec.Command("/bin/cp", "-p", old, new.Name()).CombinedOutput(); err != nil {
		return fmt.Errorf("cp -p: %w: %s", err, out)
	}
	return new.Truncate(0)
}
