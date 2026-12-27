package edit

import (
	"os"
	"syscall"
)

const accessList = "system.posix_acl_access"

// dropAccess takes away the access list (ACL) that a new file got from its folder.
func dropAccess(new *os.File) error {
	_ = syscall.Removexattr(new.Name(), accessList) // fails when there is none
	return nil
}

// keepAccess gives the new file the access list of the old one, if that has one.
func keepAccess(old string, new *os.File) error {
	size, err := syscall.Getxattr(old, accessList, nil)
	if err != nil || size == 0 {
		return nil
	}
	list := make([]byte, size)
	if size, err = syscall.Getxattr(old, accessList, list); err != nil {
		return err
	}
	return syscall.Setxattr(new.Name(), accessList, list[:size], 0)
}
