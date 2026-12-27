package edit

import (
	"os"
	"strings"
	"syscall"
	"testing"
)

// TestWriteKeepsAccessList: one user may not read the file, and everybody else may.
func TestWriteKeepsAccessList(t *testing.T) {
	path := t.TempDir() + "/f"
	os.WriteFile(path, []byte("old"), 0o644)
	const list = "\x02\x00\x00\x00" + // version 2, then a kind, the rights and an id for each entry
		"\x01\x00\x06\x00\xff\xff\xff\xff" + "\x02\x00\x00\x00\x39\x30\x00\x00" +
		"\x04\x00\x04\x00\xff\xff\xff\xff" + "\x10\x00\x04\x00\xff\xff\xff\xff" + "\x20\x00\x04\x00\xff\xff\xff\xff"
	if err := syscall.Setxattr(path, accessList, []byte(list), 0); err != nil {
		t.Skip("this disk has no access lists: ", err)
	}
	if err := Write(path, "new"); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 100)
	n, err := syscall.Getxattr(path, accessList, got)
	if err != nil || string(got[:n]) != list {
		t.Errorf("%v: %q", err, got[:max(n, 0)])
	}
	// A folder can give each new file a list. Neither an old file without one nor a file of pf's may get it.
	dir := t.TempDir()
	os.WriteFile(dir+"/f", []byte("old"), 0o640)
	if err := syscall.Setxattr(dir, "system.posix_acl_default", []byte(strings.Replace(list, "\x02\x00\x00\x00\x39", "\x02\x00\x04\x00\x39", 1)), 0); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"/f", "/new"} {
		if err := Write(dir+name, "new"); err != nil {
			t.Fatal(err)
		}
		if n, err := syscall.Getxattr(dir+name, accessList, got); err == nil {
			t.Errorf("%s: the folder's list came along: %q", name, got[:n])
		}
	}
	if text, _, _, _ := Read(path); text != "new" {
		t.Errorf("got %q", text)
	}
}
