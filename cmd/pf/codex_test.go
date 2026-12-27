package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The test program is also a stand-in for Codex, when it runs under that name.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "codex" {
		fakeCodex()
		return
	}
	os.Exit(m.Run())
}

type trust struct {
	Hash    string `json:"trusted_hash"`
	Enabled *bool  `json:"enabled"`
}

func trustFile() string { return os.Getenv("HOME") + "/trust.json" }

func loadTrust() map[string]trust {
	all := map[string]trust{}
	data, _ := os.ReadFile(trustFile())
	json.Unmarshal(data, &all)
	return all
}

// codexHooks lists the hooks as Codex 0.180 does: the key has the place, and the hash has not.
func codexHooks() (list []map[string]any) {
	path := os.Getenv("HOME") + "/.codex/hooks.json"
	var file struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []map[string]any
		}
	}
	data, _ := os.ReadFile(path)
	json.Unmarshal(data, &file)
	all := loadTrust()
	for _, event := range slices.Sorted(maps.Keys(file.Hooks)) {
		for i, group := range file.Hooks[event] {
			for j, hook := range group.Hooks {
				content, _ := json.Marshal([]any{event, group.Matcher, hook})
				key, hash := fmt.Sprintf("%s:%s:%d:%d", path, event, i, j), fmt.Sprintf("sha256:%x", sha256.Sum256(content))
				status, state := "untrusted", all[key]
				if state.Hash == hash {
					status = "trusted"
				} else if state.Hash != "" {
					status = "modified"
				}
				list = append(list, map[string]any{"key": key, "sourcePath": path, "command": hook["command"],
					"currentHash": hash, "trustStatus": status, "enabled": state.Enabled == nil || *state.Enabled})
			}
		}
	}
	return list
}

func fakeCodex() {
	mode := os.Getenv("FAKE_CODEX")
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		var m struct {
			ID     any
			Method string
			Params struct {
				Edits []struct {
					KeyPath string
					Value   map[string]trust
				}
			}
		}
		json.Unmarshal(lines.Bytes(), &m)
		answer := map[string]any{"id": m.ID, "result": map[string]any{}}
		switch m.Method {
		case "initialized":
			continue
		case "hooks/list":
			fmt.Println(`{"method":"configWarning","params":{}}`)
			fmt.Printf(`{"id":%v,"method":"a/request","params":{}}`+"\n", m.ID)
			switch mode {
			case "old":
				answer = map[string]any{"id": m.ID, "error": map[string]any{"message": "unknown method"}}
			case "broken":
				answer["result"] = map[string]any{"data": []any{map[string]any{"hooks": []any{},
					"errors": []any{map[string]any{"message": "config.toml:3: extra ="}}}}}
			default:
				other := map[string]any{"key": "other", "sourcePath": os.Getenv("HOME") + "/.codex/config.toml", "currentHash": "x",
					"command": "~/.local/bin/pf hook guard --agent codex", "trustStatus": "untrusted", "enabled": true}
				answer["result"] = map[string]any{"data": []any{map[string]any{"hooks": append(codexHooks(), other)}}}
			}
		case "config/batchWrite":
			all := loadTrust()
			for _, edit := range m.Params.Edits {
				if edit.Value == nil {
					delete(all, strings.Trim(strings.TrimPrefix(edit.KeyPath, "hooks.state."), `"`))
				}
				for key, state := range edit.Value {
					if state.Enabled == nil {
						state.Enabled = all[key].Enabled
					}
					all[key] = state
				}
			}
			if data, _ := json.Marshal(all); mode != "forgets" {
				os.WriteFile(trustFile(), data, 0o600)
			}
		}
		data, _ := json.Marshal(answer)
		fmt.Println(string(data))
	}
}

// codexHome has Codex, and a hook of the user's in Codex's file.
func codexHome(t *testing.T) string {
	home := newHome(t, true)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(home+"/bin", 0o755)
	os.MkdirAll(home+"/.codex", 0o755)
	os.WriteFile(home+"/.codex/config.toml", nil, 0o600)
	if err := os.Symlink(self, home+"/bin/codex"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home+"/bin")
	t.Setenv("GORACE", "atexit_sleep_ms=0") // or the race detector makes each stand-in take a second
	tryAll(t, home, []try{{"config set harnesses codex", "", "", ""}})
	return home
}

// status gives each hook that Codex has, as "command status".
func status() (out []string) {
	for _, h := range codexHooks() {
		line := fmt.Sprint(strings.TrimSuffix(strings.TrimPrefix(h["command"].(string), "~/.local/bin/pf hook "), " --agent codex"), " ", h["trustStatus"])
		if h["enabled"] == false {
			line += " off"
		}
		out = append(out, line)
	}
	slices.Sort(out)
	return out
}

func expect(t *testing.T, want ...string) {
	t.Helper()
	if got := status(); !slices.Equal(got, want) {
		t.Errorf("Codex has %q, not %q", got, want)
	}
}

var approved = []string{"guard trusted", "post-edit trusted", "post-merge trusted", "stop trusted", "turn-start trusted"}

func TestCodexApproval(t *testing.T) {
	home := codexHome(t)
	tryAll(t, home, []try{
		{"apply --dry-run", "", "pf approves its own hooks for you", ""},
		{"apply", "n\n", "Nothing changed", ""},
	})
	expect(t)
	tryAll(t, home, []try{{"apply", "y\n", "Done.", ""}})
	expect(t, approved...)
	if len(loadTrust()) != 5 {
		t.Errorf("pf approved a hook in another file: %v", loadTrust())
	}
	tryAll(t, home, []try{{"apply", "", "nothing to do", ""}})
	// A run that was cut off after it wrote the file, or a user who never said yes.
	os.Remove(trustFile())
	tryAll(t, home, []try{{"apply", "", "have not approved them", "needs --yes"}, {"apply --yes", "", "Done.", ""}})
	expect(t, approved...)
	// A hook that the user turned off in Codex stays off, and so does one that they changed.
	all := loadTrust()
	off := false
	for key, state := range all {
		if strings.Contains(key, "PreToolUse") {
			all[key] = trust{state.Hash, &off}
		}
	}
	save := func() {
		data, _ := json.Marshal(all)
		os.WriteFile(trustFile(), data, 0o600)
	}
	save()
	file := home + "/.codex/hooks.json"
	data, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.Replace(string(data), "600", "601", 1)), 0o600)
	tryAll(t, home, []try{{"apply --yes", "", "nothing to do", ""}, {"apply --yes --overwrite codex/guard", "", "nothing to do", ""}})
	expect(t, "guard trusted off", "post-edit trusted", "post-merge trusted", "stop modified", "turn-start trusted")
	tryAll(t, home, []try{{"apply --yes --overwrite codex/stop", "", "Done.", ""}})
	expect(t, "guard trusted off", "post-edit trusted", "post-merge trusted", "stop trusted", "turn-start trusted")
	tryAll(t, home, []try{{"rollback --yes", "", "Codex waits for your approval", ""}})
}

// The user has the same hook twice, and turned one of them off. They also turned off one of
// ours that they had not approved.
func TestCodexSwitches(t *testing.T) {
	home := codexHome(t)
	same := `{"hooks":[{"type":"command","command":"same"}]}`
	os.WriteFile(home+"/.codex/hooks.json", []byte(`{"hooks":{"Stop":[`+same+","+same+`]}}`), 0o600)
	off, all := false, map[string]trust{}
	list := codexHooks()
	all[list[0]["key"].(string)] = trust{list[0]["currentHash"].(string), nil}
	all[list[1]["key"].(string)] = trust{list[1]["currentHash"].(string), &off}
	all[strings.Replace(list[0]["key"].(string), "Stop", "PreToolUse", 1)] = trust{"", &off}
	data, _ := json.Marshal(all)
	os.WriteFile(trustFile(), data, 0o600)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}, {"apply", "", "nothing to do", ""}})
	expect(t, "guard untrusted off", "post-edit trusted", "post-merge trusted", "same trusted", "same trusted off", "stop trusted", "turn-start trusted")
}

// Codex keeps an approval by place. When our hook goes, those after it move up.
func TestCodexKeepsYourApprovals(t *testing.T) {
	for _, command := range []string{"uninstall --yes", "rollback --yes"} {
		t.Run(command, func(t *testing.T) {
			home := codexHome(t)
			tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
			file := home + "/.codex/hooks.json"
			data, _ := os.ReadFile(file)
			var all map[string]map[string][]any
			json.Unmarshal(data, &all)
			for _, name := range []string{"yes", "off", "new"} {
				all["hooks"]["Stop"] = append(all["hooks"]["Stop"], map[string]any{"hooks": []any{map[string]any{"type": "command", "command": name}}})
			}
			data, _ = json.Marshal(all)
			os.WriteFile(file, data, 0o600)
			trusted, off := loadTrust(), false
			for _, h := range codexHooks() {
				switch h["command"] {
				case "yes":
					trusted[h["key"].(string)] = trust{h["currentHash"].(string), nil}
				case "off":
					trusted[h["key"].(string)] = trust{h["currentHash"].(string), &off}
				}
			}
			data, _ = json.Marshal(trusted)
			os.WriteFile(trustFile(), data, 0o600)
			tryAll(t, home, []try{{command, "", "Done.", ""}})
			got := status()
			if len(got) != 3 || got[1] != "off trusted off" || got[2] != "yes trusted" || got[0] != "new untrusted" {
				t.Errorf("%s: Codex has %q", command, got)
			}
			if left := loadTrust(); len(left) != 2 {
				t.Errorf("%s: Codex still keeps %v", command, left)
			}
		})
	}
}

func TestCodexGivesNoAnswer(t *testing.T) {
	for mode, reason := range map[string]string{"old": "unknown method", "broken": "extra =", "forgets": "did not keep"} {
		t.Run(mode, func(t *testing.T) {
			home := codexHome(t)
			t.Setenv("FAKE_CODEX", mode)
			tryAll(t, home, []try{{"apply --yes", "", reason, ""}, {"apply --yes", "", "Codex", ""}})
			if data, _ := os.ReadFile(home + "/.codex/hooks.json"); !strings.Contains(string(data), "pf hook guard") {
				t.Errorf("%s: no hooks", mode)
			}
			out, err := pf(home, "uninstall --yes", "")
			if err != nil || strings.Contains(out, "your own hooks") {
				t.Errorf("%s: %v %s", mode, err, out)
			}
		})
	}
	home := codexHome(t)
	os.Remove(home + "/bin/codex")
	tryAll(t, home, []try{{"apply --yes", "", "open Codex and type /hooks", ""}, {"uninstall --yes", "", "Done.", ""}})
}
