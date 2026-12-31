package edit

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestAppendJSON(t *testing.T) {
	path := []string{"hooks", "Stop"}
	for name, c := range map[string]struct{ text, want string }{
		"no text":      {"", "{\n  \"hooks\": {\n    \"Stop\": [\n      1\n    ]\n  }\n}\n"},
		"empty object": {"{}", "{\n  \"hooks\": {\n    \"Stop\": [\n      1\n    ]\n  }\n}"},
		"other keys":   {"{\n\t\"b\": 1,\n\t\"a\": 2\n}\n", "{\n\t\"b\": 1,\n\t\"a\": 2,\n\t\"hooks\": {\n\t\t\"Stop\": [\n\t\t\t1\n\t\t]\n\t}\n}\n"},
		"empty list":   {"{\n    \"hooks\": {\n        \"Stop\": []\n    }\n}", "{\n    \"hooks\": {\n        \"Stop\": [\n            1\n        ]\n    }\n}"},
		"odd indent":   {"{\n \"hooks\": {\"Stop\": [\n     0\n]}}", "{\n \"hooks\": {\"Stop\": [\n     0,\n     1\n]}}"},
		"one line":     {`{"hooks":{"Stop":[0]},"x":"é\u00e9<"}`, `{"hooks":{"Stop":[0, 1]},"x":"é\u00e9<"}`},
		"line ends":    {"{\r\n  \"a\": 1\r\n}\r\n", "{\r\n  \"a\": 1,\r\n  \"hooks\": {\r\n    \"Stop\": [\r\n      1\r\n    ]\r\n  }\r\n}\r\n"},
		"key twice":    {"{\n  \"hooks\": 1,\n  \"hooks\": {\"Stop\": [\n    0\n  ]}\n}", "{\n  \"hooks\": 1,\n  \"hooks\": {\"Stop\": [\n    0,\n    1\n  ]}\n}"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := AppendJSON(c.text, path, 1)
			if err != nil || got != c.want {
				t.Errorf("err %v, got:\n%s", err, got)
			}
			if !json.Valid([]byte(got)) {
				t.Error("not valid JSON")
			}
		})
	}
	for text, want := range map[string]string{
		"{\"a\": 1,}": "not valid JSON", "[]": "object", `{"hooks": []}`: "hooks is not an object",
		`{"hooks": {"Stop": {}}}`: "hooks.Stop is not a list", "// x\n{}": "not valid JSON",
	} {
		if got, err := AppendJSON(text, path, 1); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %q, %v", text, got, err)
		}
	}
}

func TestAddJSON(t *testing.T) {
	path := []string{"a", "b"}
	for text, want := range map[string]string{
		"":                                    "{\n  \"a\": {\n    \"b\": 1\n  }\n}\n",
		`{"x":2}`:                             `{"x":2, "a": {"b":1}}`,
		"{\n\t\"a\": {\n\t\t\"c\": 0\n\t}\n}": "{\n\t\"a\": {\n\t\t\"c\": 0,\n\t\t\"b\": 1\n\t}\n}",
	} {
		if got, err := AddJSON(text, path, 1); err != nil || got != want {
			t.Errorf("%s: %v, got:\n%s", text, err, got)
		}
	}
	for text, want := range map[string]string{"{": "not valid JSON", "[]": "object", `{"a": 1}`: "a is not an object", `{"a": {"b": 2}}`: "a.b is there already"} {
		if got, err := AddJSON(text, path, 1); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %q, %v", text, got, err)
		}
	}
}

func TestEmptyKey(t *testing.T) {
	if got, err := AddJSON(`{"a": 1}`, []string{""}, 2); err != nil || got != `{"a": 1, "": 2}` {
		t.Error(got, err)
	}
}

// TestWriteIf: a file that an app saves at the last moment stays as the app left it.
func TestWriteIf(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/file"
	os.WriteFile(path, []byte("old"), 0o600)
	done, err := WriteIf(path, "pf", func() bool { os.WriteFile(path, []byte("app"), 0o600); return false })
	if text, _ := os.ReadFile(path); done || err != nil || string(text) != "app" {
		t.Error(done, err, string(text))
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Error("left", left)
	}
	done, err = WriteIf(path, "pf", func() bool { return true })
	if text, _ := os.ReadFile(path); !done || err != nil || string(text) != "pf" {
		t.Error(done, err, string(text))
	}
}

func FuzzAppendJSON(f *testing.F) {
	f.Add("{\n  \"hooks\": {\"Stop\": [ {\"a\": \"]\"} ]}, \"b\": [1, 2]\n}")
	f.Fuzz(func(t *testing.T, text string) {
		got, err := AppendJSON(text, []string{"hooks", "Stop"}, map[string]any{"x": "y"})
		if err != nil {
			return
		}
		var before, after map[string]any
		if err := json.Unmarshal([]byte(got), &after); err != nil {
			t.Fatalf("%v in %q", err, got)
		}
		if strings.TrimSpace(text) != "" {
			if err := json.Unmarshal([]byte(text), &before); err != nil {
				t.Fatal(err)
			}
		}
		stop := func(m map[string]any) []any {
			hooks, _ := m["hooks"].(map[string]any)
			list, _ := hooks["Stop"].([]any)
			return list
		}
		if a, b := stop(after), stop(before); len(a) != len(b)+1 {
			t.Errorf("%d items became %d in %q", len(b), len(a), got)
		}
	})
}

func TestWriteKeepsLinkAndMode(t *testing.T) {
	dir := t.TempDir()
	real, link := dir+"/real", dir+"/link"
	os.WriteFile(real, []byte("a"), 0o640)
	os.Chmod(real, 0o640)
	os.Symlink("real", link)
	_, target, _, _ := Read(link)
	if err := Write(target, "b"); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(real)
	at, _ := os.Readlink(link)
	if data, _ := os.ReadFile(real); string(data) != "b" || at != "real" || info.Mode().Perm() != 0o640 {
		t.Errorf("%q %q %v", data, at, info.Mode())
	}
	os.Remove(real)
	if _, _, _, err := Read(link); err == nil {
		t.Error("read a broken link")
	}
	// The file became a link after Read. Its new target is not pf's to change.
	if err := Write(link, "c"); err == nil {
		t.Error("wrote through a link")
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

// TestRemoveUndoesAppend: taking out what was added gives the same bytes back, unless the
// list or the object was empty and held spaces.
func TestRemoveUndoesAppend(t *testing.T) {
	for _, text := range []string{
		"{\n  \"hooks\": {\n    \"Stop\": [\n      0\n    ]\n  }\n}\n", `{"hooks":{"Stop":[0]},"x":1}`,
		"{\r\n\t\"hooks\": {\"Stop\": [\r\n\t\t0,\r\n\t\t{}\r\n]}}", "{\n  \"hooks\": {\n    \"Stop\": []\n  }\n}",
	} {
		more, err := AppendJSON(text, []string{"hooks", "Stop"}, map[string]any{"a": []int{1}})
		if err != nil {
			t.Fatal(err)
		}
		last := strings.Count(GetJSON(text, "hooks", "Stop"), "0") + strings.Count(GetJSON(text, "hooks", "Stop"), "{}")
		if got, err := RemoveJSON(more, "hooks", "Stop", last); err != nil || got != text {
			t.Errorf("err %v, %q became %q", err, text, got)
		}
	}
}

func TestReplaceAndRemove(t *testing.T) {
	text := "{\n  \"a\": 1,\n  \"b\": [\n    {\"x\": 1},\n    2\n  ],\n  \"c\": 3\n}\n"
	for name, c := range map[string]struct {
		got  func() (string, error)
		want string
	}{
		"first member": {func() (string, error) { return RemoveJSON(text, "a") }, strings.Replace(text, "\"a\": 1,\n  ", "", 1)},
		"last member":  {func() (string, error) { return RemoveJSON(text, "c") }, strings.Replace(text, ",\n  \"c\": 3", "", 1)},
		"first item":   {func() (string, error) { return RemoveJSON(text, "b", 0) }, strings.Replace(text, "{\"x\": 1},\n    ", "", 1)},
		"only member":  {func() (string, error) { return RemoveJSON(text, "b", 0, "x") }, strings.Replace(text, "{\"x\": 1}", "{}", 1)},
		"replace": {func() (string, error) { return ReplaceJSON(text, json.RawMessage(`{"z":[1],"y":2}`), "b", 0) },
			strings.Replace(text, "{\"x\": 1}", "{\n      \"z\": [\n        1\n      ],\n      \"y\": 2\n    }", 1)},
	} {
		if got, err := c.got(); err != nil || got != c.want {
			t.Errorf("%s: %v\n%s", name, err, got)
		}
	}
	if _, err := RemoveJSON(text, "b", 5); err == nil {
		t.Error("removed what is not there")
	}
}

// TestSweep removes only what Write leaves behind.
func TestSweep(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".pf-write-123", ".pf-write-settings.json", ".pf-write-42949672960", ".pf-write-0123", "x"} {
		os.WriteFile(dir+"/"+name, nil, 0o600)
	}
	Sweep(dir + "/x")
	left, _ := os.ReadDir(dir)
	if len(left) != 4 {
		t.Errorf("left: %v", left)
	}
}
