package edit

import (
	"os"
	"syscall"
)

const accessList = "system.posix_acl_access"

// keepAccess gives the new file the access list (ACL) of the old one. If that has none, the
// new file loses the one that it got from its folder.
func keepAccess(old string, new *os.File) error {
	size, err := syscall.Getxattr(old, accessList, nil)
	if err != nil || size == 0 {
		_ = syscall.Removexattr(new.Name(), accessList) // fails when there is none
		return nil
	}
	list := make([]byte, size)
	if size, err = syscall.Getxattr(old, accessList, list); err != nil {
		return err
	}
	return syscall.Setxattr(new.Name(), accessList, list[:size], 0)
}
