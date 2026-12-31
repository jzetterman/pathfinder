package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"

	"github.com/jzetterman/pathfinder/internal/setup"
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

// codexFolder is the folder of the profile that Codex runs in.
func codexFolder() string {
	if folder := os.Getenv("CODEX_HOME"); folder != "" {
		return folder
	}
	return os.Getenv("HOME") + "/.codex"
}

func trustFile() string { return codexFolder() + "/trust.json" }

func loadTrust() map[string]trust {
	all := map[string]trust{}
	data, _ := os.ReadFile(trustFile())
	json.Unmarshal(data, &all)
	return all
}

// codexHooks lists the hooks as Codex 0.180 does: the key has the place, and the hash has not.
func codexHooks() (list []map[string]any) {
	path := codexFolder() + "/hooks.json"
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
		case "initialize":
			folder := codexFolder()
			if mode == "elsewhere" {
				folder = os.Getenv("HOME")
			}
			os.MkdirAll(folder+"/skills/.system", 0o755) // Codex has skills of its own, and puts them there when it starts
			answer["result"] = map[string]any{"codexHome": folder}
		case "initialized":
			continue
		case "hooks/list":
			fmt.Println(`{"method":"configWarning","params":{}}`)
			fmt.Printf(`{"id":%v,"method":"a/request","params":{}}`+"\n", m.ID)
			switch mode {
			case "someone types": // a person changes the settings while pf waits for Codex
				path := config.Path(os.Getenv("HOME"))
				if text := readFile(path); !strings.Contains(text, "style") {
					os.WriteFile(path, []byte(text+"[instructions]\nstyle = \"new\"\n"), 0o600)
				}
				answer["result"] = map[string]any{"data": []any{map[string]any{"hooks": codexHooks()}}}
			case "one short":
				some := slices.DeleteFunc(codexHooks(), func(h map[string]any) bool { return strings.Contains(h["command"].(string), "guard") })
				answer["result"] = map[string]any{"data": []any{map[string]any{"hooks": some}}}
			case "bad file":
				answer["result"] = map[string]any{"data": []any{map[string]any{"hooks": []any{}, "warnings": []any{"unknown field theme"}}}}
			case "hooks off":
				answer["result"] = map[string]any{"data": []any{map[string]any{"hooks": []any{}}}}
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

var approved = []string{"guard trusted", "post-edit trusted", "post-merge trusted", "session-start trusted", "stop trusted", "turn-start trusted"}

func TestCodexApproval(t *testing.T) {
	home := codexHome(t)
	os.RemoveAll(home + "/.codex")
	tryAll(t, home, []try{{"apply --dry-run", "", "as /hooks in Codex does: guard, post-edit, post-merge, turn-start, stop, session-start.", ""}})
	if _, err := os.Stat(home + "/.codex"); err == nil {
		t.Error("a preview made Codex's folder")
	}
	tryAll(t, home, []try{
		{"apply", "n\n", "Nothing changed", ""},
	})
	expect(t)
	tryAll(t, home, []try{{"apply", "y\n", "Done.", ""}})
	expect(t, approved...)
	if len(loadTrust()) != 6 {
		t.Errorf("pf approved a hook in another file: %v", loadTrust())
	}
	tryAll(t, home, []try{{"apply", "", "nothing to do", ""}})
	// A run that was cut off after it wrote the file, or a user who never said yes.
	os.Remove(trustFile())
	tryAll(t, home, []try{{"apply", "", "pf approves these for you", "needs --yes"}, {"apply --yes", "", "Done.", ""}})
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
	expect(t, "guard trusted off", "post-edit trusted", "post-merge trusted", "session-start trusted", "stop modified", "turn-start trusted")
	tryAll(t, home, []try{{"apply --yes --overwrite codex/stop", "", "Done.", ""}})
	expect(t, "guard trusted off", "post-edit trusted", "post-merge trusted", "session-start trusted", "stop trusted", "turn-start trusted")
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
	tryAll(t, home, []try{{"apply --yes", "", "is turned off in Codex", ""}, {"apply", "", "nothing to do", ""}})
	expect(t, "guard untrusted off", "post-edit trusted", "post-merge trusted", "same trusted", "same trusted off", "session-start trusted", "stop trusted", "turn-start trusted")
}

// addCodexHooks puts hooks of the user's after the others.
func addCodexHooks(t *testing.T, home string, commands ...string) {
	t.Helper()
	file := home + "/.codex/hooks.json"
	data, _ := os.ReadFile(file)
	all := map[string]map[string][]any{"hooks": {}}
	json.Unmarshal(data, &all)
	for _, command := range commands {
		all["hooks"]["Stop"] = append(all["hooks"]["Stop"], map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command}}})
	}
	data, _ = json.Marshal(all)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Codex keeps an approval by place. When our hook goes, those after it move up.
func TestCodexKeepsYourApprovals(t *testing.T) {
	for _, command := range []string{"uninstall --yes", "rollback --yes"} {
		t.Run(command, func(t *testing.T) {
			home := codexHome(t)
			tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
			// What the user did with each, in the order of the file: approved it, turned it off.
			hooks := []struct {
				command       string
				approved, off bool
			}{{"a", true, false}, {"b", true, true}, {"c", false, false}, {"d", false, true}, {"e", false, false},
				{"same", false, false}, {"same", true, false}, {"same", true, true}, {"f", true, false}}
			for _, h := range hooks {
				addCodexHooks(t, home, h.command)
			}
			all, off := loadTrust(), false
			for i, h := range codexHooks()[len(codexHooks())-len(hooks)-1:] { // after them comes turn-start
				if i == len(hooks) {
					break
				}
				var state trust
				if hooks[i].approved {
					state.Hash = h["currentHash"].(string)
				}
				if hooks[i].off {
					state.Enabled = &off
				}
				if state != (trust{}) {
					all[h["key"].(string)] = state
				}
			}
			data, _ := json.Marshal(all)
			os.WriteFile(trustFile(), data, 0o600)
			tryAll(t, home, []try{{command, "", "Done.", ""}})
			for i, h := range codexHooks() {
				if want := hooks[i]; h["command"] != want.command || (h["trustStatus"] == "trusted") != want.approved || h["enabled"] == want.off {
					t.Errorf("%d: Codex has %v, not %v", i, h, want)
				}
			}
			if left := loadTrust(); len(left) != 6 {
				t.Errorf("Codex still keeps %v", left)
			}
		})
	}
}

// pf approves nothing that its plan did not show.
func TestCodexNoSurprise(t *testing.T) {
	home := codexHome(t)
	t.Setenv("FAKE_CODEX", "old")
	var out bytes.Buffer
	upgrade := reader(func() { os.Setenv("FAKE_CODEX", "") }) // while pf waits for the answer
	err := cli{home, upgrade, &out, &out, true}.run([]string{"apply"})
	if err == nil || !strings.Contains(err.Error(), "something changed in Codex") || len(codexHooks()) != 0 {
		t.Errorf("%v\n%s", err, out.String())
	}
	// The user has our guard from another machine, and has not approved it. A rollback of the
	// other four has nothing to say about it.
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	data, _ := os.ReadFile(home + "/.codex/hooks.json")
	var all map[string]map[string]any
	json.Unmarshal(data, &all)
	all["hooks"] = map[string]any{"PreToolUse": all["hooks"]["PreToolUse"]}
	data, _ = json.Marshal(all)
	os.RemoveAll(home + "/.local/state")
	os.Remove(trustFile())
	os.WriteFile(home+"/.codex/hooks.json", data, 0o600)
	t.Setenv("FAKE_CODEX", "old")
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	t.Setenv("FAKE_CODEX", "")
	tryAll(t, home, []try{{"rollback --yes", "", "Done.", ""}})
	expect(t, "guard untrusted")
}

// A hook that the user changed, approved and turned off stays off when pf puts its own back,
// also when that one goes to another place. The guard is not a part of that.
func TestCodexOverwrite(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(fmt.Sprint("shared ", shared), func(t *testing.T) {
			home := codexHome(t)
			tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
			file := home + "/.codex/hooks.json"
			data, _ := os.ReadFile(file)
			changed := strings.Replace(string(data), "600", "601", 1)
			changed = strings.Replace(changed, "~/.local/bin/pf hook stop", "/opt/pf hook stop", 1)
			if shared { // the user put a hook of their own in our group
				ours := regexp.MustCompile(`\{[^{}]*pf hook stop[^{}]*\}`)
				changed = ours.ReplaceAllString(changed, `{"type": "command", "command": "mine"}, $0`)
			}
			os.WriteFile(file, []byte(changed), 0o600)
			all, off := loadTrust(), false
			for _, h := range codexHooks() {
				key := h["key"].(string)
				if strings.Contains(h["command"].(string), "hook stop") {
					all[key] = trust{h["currentHash"].(string), &off}
				} else if h["command"] == "mine" || strings.Contains(h["command"].(string), "guard") {
					delete(all, key)
				}
			}
			data, _ = json.Marshal(all)
			os.WriteFile(trustFile(), data, 0o600)
			out, err := pf(home, "apply --yes --overwrite codex/stop", "")
			if err != nil || !strings.Contains(out, "Codex waits for your approval") || strings.Contains(out, "pf approves") {
				t.Errorf("%v: %s", err, out)
			}
			if got := status(); slices.Contains(got, "mine untrusted") != shared {
				t.Errorf("Codex has %q", got)
			}
			for _, line := range status() {
				if strings.HasPrefix(line, "stop") && !strings.HasSuffix(line, " off") || strings.HasPrefix(line, "guard") && line != "guard untrusted" {
					t.Errorf("Codex has %q", line)
				}
			}
			// The user turns pf's on, and then goes back to their own, which they approve again.
			all = loadTrust()
			for _, h := range codexHooks() {
				if strings.Contains(h["command"].(string), "hook stop") {
					all[h["key"].(string)] = trust{h["currentHash"].(string), nil}
				}
			}
			data, _ = json.Marshal(all)
			os.WriteFile(trustFile(), data, 0o600)
			tryAll(t, home, []try{{"rollback --yes", "", "Codex waits for your approval", ""}})
			for _, line := range status() {
				if strings.HasSuffix(line, "stop trusted") {
					t.Error("pf approved a hook that the user wrote")
				}
			}
		})
	}
}

// The user adds a copy of their hook in the middle of an uninstall. The others keep their state.
func TestCodexCopyDuringRun(t *testing.T) {
	home := codexHome(t)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	addCodexHooks(t, home, "twice", "once")
	all := loadTrust()
	for _, h := range codexHooks() {
		all[h["key"].(string)] = trust{h["currentHash"].(string), nil}
	}
	data, _ := json.Marshal(all)
	os.WriteFile(trustFile(), data, 0o600)
	job, err := setup.Remove(home)
	if err != nil {
		t.Fatal(err)
	}
	approvals := job.Approvals()
	if err := job.Do(); err != nil {
		t.Fatal(err)
	}
	addCodexHooks(t, home, "twice")
	approvals.Settle()
	if got := status(); len(got) != 3 || got[0] != "once trusted" {
		t.Errorf("Codex has %q", got)
	}
}

// Hooks go off in Codex in the middle of an uninstall. Then pf leaves its records alone.
func TestCodexOffDuringRun(t *testing.T) {
	home := codexHome(t)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	addCodexHooks(t, home, "mine")
	job, err := setup.Remove(home)
	if err != nil {
		t.Fatal(err)
	}
	approvals := job.Approvals()
	if err := job.Do(); err != nil {
		t.Fatal(err)
	}
	before := loadTrust()
	t.Setenv("FAKE_CODEX", "hooks off")
	if left := approvals.Settle(); !strings.Contains(left, "does not see them") || !maps.Equal(before, loadTrust()) {
		t.Errorf("%q\n%v", left, loadTrust())
	}
}

// Only the part that --overwrite names gets an approval, and the plan says which.
func TestCodexOverwriteApprovesOne(t *testing.T) {
	home := codexHome(t)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	os.Remove(trustFile())
	file := home + "/.codex/hooks.json"
	data, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.Replace(string(data), "600", "601", 1)), 0o600)
	tryAll(t, home, []try{{"apply --yes --overwrite codex/stop", "", "as /hooks in Codex does: stop.", ""}})
	expect(t, "guard untrusted", "post-edit untrusted", "post-merge untrusted", "session-start untrusted", "stop trusted", "turn-start untrusted")
}

// Codex does not list hooks while they are off in its settings, so pf cannot keep their state.
func TestCodexUninstallHooksOff(t *testing.T) {
	home := codexHome(t)
	tryAll(t, home, []try{{"apply --yes", "", "Done.", ""}})
	addCodexHooks(t, home, "mine")
	t.Setenv("FAKE_CODEX", "hooks off")
	tryAll(t, home, []try{{"uninstall --yes", "", "Codex can want a new approval", ""}})
}

func TestCodexGivesNoAnswer(t *testing.T) {
	for mode, reason := range map[string]string{"old": "unknown method", "broken": "extra =", "forgets": "did not keep",
		"hooks off": "does not see them", "bad file": "unknown field theme", "one short": "does not see them", "elsewhere": "uses the folder"} {
		t.Run(mode, func(t *testing.T) {
			home := codexHome(t)
			t.Setenv("FAKE_CODEX", mode)
			again := reason // each time, until Codex answers
			if mode == "forgets" {
				again = "pf approves these for you"
			}
			tryAll(t, home, []try{{"apply --yes", "", reason, ""}, {"apply --yes", "", again, ""}})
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
	tryAll(t, home, []try{{"apply --yes", "", "finds no codex command", ""}, {"apply", "", "finds no codex command", ""}})
	addCodexHooks(t, home, "mine")
	tryAll(t, home, []try{{"uninstall --yes", "", "Codex can want a new approval", ""}})
}
