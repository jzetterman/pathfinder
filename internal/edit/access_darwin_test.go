package edit

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestWriteKeepsAccessList: one user may not read the file, and everybody else may.
func TestWriteKeepsAccessList(t *testing.T) {
	path := t.TempDir() + "/f"
	os.WriteFile(path, []byte("a long old text"), 0o644)
	if out, err := exec.Command("/bin/chmod", "+a", "nobody deny read", path).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := Write(path, "new"); err != nil {
		t.Fatal(err)
	}
	if out, _ := exec.Command("/bin/ls", "-le", path).Output(); !strings.Contains(string(out), "nobody deny read") {
		t.Errorf("got %s", out)
	}
	// A folder can give each new file a list. An old file without one must not get it.
	dir := t.TempDir()
	os.WriteFile(dir+"/f", []byte("old"), 0o640)
	if out, err := exec.Command("/bin/chmod", "+a", "nobody allow read,file_inherit", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := Write(dir+"/f", "new"); err != nil {
		t.Fatal(err)
	}
	if out, _ := exec.Command("/bin/ls", "-le", dir+"/f").Output(); strings.Contains(string(out), "nobody") {
		t.Errorf("the folder's list came along: %s", out)
	}
	if text, _, _, _ := Read(path); text != "new" {
		t.Errorf("got %q", text)
	}
}
