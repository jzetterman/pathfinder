package hook_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"
)

// agy calls a hook as Antigravity does, and gives its answer. Any exit but 0 only goes to a log there.
func (m *machine) agy(name string, event obj) map[string]any {
	m.t.Helper()
	full := obj{"conversationId": "s", "rootConversationId": "s", "cwd": m.repo, "workspacePaths": []string{m.repo}, "error": ""}
	maps.Copy(full, event)
	data, _ := json.Marshal(full)
	got := m.raw(string(data), name, "--agent", "antigravity")
	if got.code == 2 {
		m.t.Errorf("%s: exit 2 blocks nothing in Antigravity", name)
	}
	var out map[string]any
	if strings.TrimSpace(got.stdout) != "" {
		if err := json.Unmarshal([]byte(got.stdout), &out); err != nil {
			m.t.Errorf("%s: %q: %v", name, got.stdout, err)
		}
	}
	return out
}

func call(name string, args obj) obj {
	return obj{"toolCall": obj{"id": "1", "name": name, "args": args}}
}

func TestAntigravityGuard(t *testing.T) {
	t.Parallel()
	m := newMachine(t, "[guard]\nbanned-models = [\"flash\"]\n")
	m.keys()
	key := m.home + "/.ssh/id_rsa"
	for why, event := range map[string]obj{
		"force-push":  call("run_command", obj{"CommandLine": "git push --force", "WaitMsBeforeAsync": 5}),
		"private key": call("run_command", obj{"CommandLine": "cat ~/.ssh/id_rsa"}),
		"in a folder": call("run_command", obj{"CommandLine": "cat id_rsa", "Cwd": m.home + "/.ssh"}),
		"a file":      call("read_file", obj{"Path": key}),
		"a link":      call("view_file", obj{"AbsolutePath": "file://" + key}),
		"deeper":      call("other", obj{"What": []any{obj{"ImagePaths": []any{"/x", key}}}}),
		"a server":    call("call_mcp_tool", obj{"ServerName": "x", "ToolName": "read", "Arguments": obj{"path": key}}),
		"its text":    call("call_mcp_tool", obj{"ServerName": "x", "ToolName": "read", "Arguments": `{"path": "` + key + `"}`}),
		"a model":     call("invoke_subagent", obj{"Model": "flash", "Prompt": "x"}),
	} {
		if got := m.agy("guard", event); got["decision"] != "deny" || got["reason"] == "" || len(got) != 2 {
			t.Errorf("%s: %v", why, got)
		}
	}
	for why, event := range map[string]obj{
		"a command":  call("run_command", obj{"CommandLine": "git push"}),
		"a text":     call("write_file", obj{"Path": m.repo + "/a.txt", "Content": key}),
		"a question": call("invoke_subagent", obj{"Model": "pro", "Prompt": "Read " + key}),
		"no call":    {},
	} {
		if got := m.agy("guard", event); got != nil { // an answer of "allow" would skip the question to the user
			t.Errorf("%s: %v", why, got)
		}
	}
}

// TestAntigravityResult: the answer replaces the result, so the result has to be in it.
func TestAntigravityResult(t *testing.T) {
	t.Parallel()
	m := newMachine(t, "[hooks]\nsync-main = true\n")
	m.script(m.repo+"/bin/check-file", `echo "bad: $*"; exit 1`)
	edit := func(more obj) obj {
		event := call("edit_file", obj{"Path": m.repo + "/a.txt"})
		maps.Copy(event, more)
		return event
	}
	got, _ := m.agy("post-edit", edit(obj{"result": "Made 1 <change>"}))["overwriteResult"].(string)
	if !strings.HasPrefix(got, "Made 1 <change>\n\nbin/check-file failed") || !strings.Contains(got, "bad: a.txt") {
		t.Errorf("an edit: %q", got)
	}
	link := call("write_to_file", obj{"TargetFile": "file://" + m.repo + "/b%20c.txt"})
	link["result"] = "ok"
	if got, _ := m.agy("post-edit", link)["overwriteResult"].(string); !strings.Contains(got, "bad: b c.txt") {
		t.Errorf("a link: %q", got)
	}
	if got := m.agy("post-edit", edit(obj{"error": "no such file", "result": ""})); got != nil {
		t.Errorf("an edit that failed: %v", got)
	}
	merge := call("run_command", obj{"CommandLine": "cd x && gh pr merge 1"})
	merge["result"] = "ok"
	if got, _ := m.agy("post-merge", merge)["overwriteResult"].(string); !strings.HasPrefix(got, "ok\n\nYou ran gh pr merge") {
		t.Errorf("a merge: %q", got)
	}
	if got := m.agy("post-edit", edit(obj{"conversationId": "child"})); got != nil { // another version can leave the result out
		t.Errorf("no result: %v", got)
	}
	if got := messages(m.agy("turn-start", nil)); !strings.Contains(got, "bad: a.txt") {
		t.Errorf("without a result, the user does not hear it: %q", got)
	}
	m.script(m.repo+"/bin/check-file", "exit 0")
	if got := m.agy("post-edit", edit(obj{"result": "x"})); got != nil {
		t.Errorf("a good edit: %v", got)
	}
}

// messages gives what the agent has to tell the user.
func messages(answer map[string]any) string {
	steps, _ := answer["injectSteps"].([]any)
	if len(steps) != 1 {
		return ""
	}
	text, _ := steps[0].(map[string]any)["systemMessage"].(map[string]any)["systemMessage"].(string)
	news, _ := strings.CutPrefix(text, "Tell the user this before you go on:\n")
	return news
}

func TestAntigravityStop(t *testing.T) {
	t.Parallel()
	m := newMachine(t, "")
	m.script(m.repo+"/bin/check", "echo broken; exit 1")
	stop := func(more obj) map[string]any {
		event := obj{"terminationReason": "NO_TOOL_CALL", "fullyIdle": true}
		maps.Copy(event, more)
		return m.agy("stop", event)
	}
	m.agy("turn-start", obj{"invocationNum": 0})
	if got := stop(nil); got != nil {
		t.Errorf("no change: %v", got)
	}
	m.write(m.repo+"/a.txt", "new\n")
	m.agy("turn-start", obj{"invocationNum": 3}) // this comes before each call to the model
	if got := stop(obj{"terminationReason": "USER_CANCELED"}); got != nil {
		t.Errorf("the user stopped it: %v", got)
	}
	for range 2 {
		if got := stop(nil); got["decision"] != "continue" || !strings.Contains(got["reason"].(string), "broken") || len(got) != 2 {
			t.Errorf("a change: %v", got)
		}
	}
	if got := stop(nil); got != nil {
		t.Errorf("a third time: %v", got)
	}
	if got := stop(nil); got != nil { // the hook of another plugin can keep the agent going
		t.Errorf("a new round in the same turn: %v", got)
	}
	if got := messages(m.agy("turn-start", nil)); !strings.Contains(got, "still fails") {
		t.Errorf("the user does not hear it: %q", got)
	}
	if got := m.agy("turn-start", nil); got != nil {
		t.Errorf("the user hears it twice: %v", got)
	}

	// A subagent works on. Antigravity ends the turn, and starts another when the subagent is done.
	if got := stop(obj{"fullyIdle": false}); got != nil {
		t.Errorf("too early: %v", got)
	}
	m.agy("turn-start", obj{"conversationId": "child"})
	m.write(m.repo+"/a.txt", "from the subagent\n")
	if got := stop(obj{"conversationId": "child"}); got != nil {
		t.Errorf("the subagent has to fix it: %v", got)
	}
	m.agy("turn-start", nil)
	if got := stop(nil); got["decision"] != "continue" {
		t.Errorf("what the subagent changed was not checked: %v", got)
	}

	// The hook of another plugin keeps the agent going, so the work in the background is done in the same turn.
	for _, idle := range []bool{true, false} { // whether all of it is done as the user types the next prompt
		m.agy("turn-start", nil)
		m.write(m.repo+"/a.txt", fmt.Sprintln("one", idle))
		stop(obj{"fullyIdle": false})
		for range 3 {
			stop(nil)
		}
		stop(obj{"fullyIdle": idle})
		m.agy("turn-start", nil)
		m.write(m.repo+"/a.txt", fmt.Sprintln("two", idle))
		if got := stop(nil); idle && got["decision"] != "continue" {
			t.Errorf("the next turn was not checked: %v", got)
		} else if news := messages(m.agy("turn-start", nil)); !idle && !strings.Contains(news, "still fails") {
			t.Errorf("the next turn was not checked, with work in the background: %q", news)
		}
	}

	m.script(m.repo+"/bin/check", "echo ran >> ran; kill -9 $$")
	m.write(m.repo+"/.git/info/exclude", "ran\n")
	m.agy("turn-start", nil)
	m.write(m.repo+"/a.txt", "cut off\n")
	for range 3 {
		stop(nil)
	}
	if got, _ := os.ReadFile(m.repo + "/ran"); string(got) != "ran\n" {
		t.Errorf("a check that does not finish ran again in the turn: %q", got)
	}
}

func TestAntigravityMessages(t *testing.T) {
	t.Parallel()
	m := newMachine(t, "[guard\n")
	if got := messages(m.agy("turn-start", nil)); !strings.Contains(got, "config.toml") {
		t.Errorf("a mistake in the settings: %q", got)
	}
	if got := m.agy("turn-start", obj{"invocationNum": 1}); got != nil {
		t.Errorf("more than once in a turn: %v", got)
	}
	if got := m.agy("session-start", obj{"conversationId": "child"}); got != nil {
		t.Errorf("in a subagent: %v", got)
	}
	if got := m.raw("{", "guard", "--agent", "antigravity"); got.code != 1 || got.stdout != "" {
		t.Errorf("an event that is not JSON: %+v", got)
	}
}
