package edit

import (
	"os"
	"syscall"
)

const accessList = "system.posix_acl_access"

// keepAccess gives the new file the access list (ACL) of the old one, if that has one.
func keepAccess(old string, new *os.File) error {
	size, err := syscall.Getxattr(old, accessList, nil)
	if err != nil || size == 0 {
		return nil // no list, or a disk without them
	}
	list := make([]byte, size)
	if size, err = syscall.Getxattr(old, accessList, list); err != nil {
		return err
	}
	return syscall.Setxattr(new.Name(), accessList, list[:size], 0)
}
