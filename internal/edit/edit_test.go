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
	if err := Write(link, "b"); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(real)
	at, _ := os.Readlink(link)
	if data, _ := os.ReadFile(real); string(data) != "b" || at != "real" || info.Mode().Perm() != 0o640 {
		t.Errorf("%q %q %v", data, at, info.Mode())
	}
	os.Remove(real)
	if err := Write(link, "c"); err == nil {
		t.Error("wrote through a broken link")
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}
