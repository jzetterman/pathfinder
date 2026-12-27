package edit

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestWriteKeepsAccessList: one user may not read the file, and everybody else may. The checks
// look for the rule and not for the user, because ls shows an ID when macOS finds no name for it.
func TestWriteKeepsAccessList(t *testing.T) {
	path := t.TempDir() + "/f"
	os.WriteFile(path, []byte("a long old text"), 0o644)
	if out, err := exec.Command("/bin/chmod", "+a", "nobody deny read", path).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := Write(path, "new"); err != nil {
		t.Fatal(err)
	}
	if out, _ := exec.Command("/bin/ls", "-le", path).Output(); !strings.Contains(string(out), "deny read") {
		t.Errorf("got %s", out)
	}
	// A folder can give each new file a list. Neither an old file without one nor a file of pf's may get it.
	dir := t.TempDir()
	os.WriteFile(dir+"/f", []byte("old"), 0o640)
	if out, err := exec.Command("/bin/chmod", "+a", "nobody allow read,file_inherit", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	os.WriteFile(dir+"/plain", nil, 0o640)
	if out, _ := exec.Command("/bin/ls", "-le", dir+"/plain").Output(); !strings.Contains(string(out), "allow read") {
		t.Fatalf("the folder gives no list, so this test proves nothing: %s", out)
	}
	for _, name := range []string{"/f", "/new"} {
		if err := Write(dir+name, "new"); err != nil {
			t.Fatal(err)
		}
		if out, _ := exec.Command("/bin/ls", "-le", dir+name).Output(); strings.Contains(string(out), "allow read") {
			t.Errorf("%s: the folder's list came along: %s", name, out)
		}
	}
	if text, _, _, _ := Read(path); text != "new" {
		t.Errorf("got %q", text)
	}
}
