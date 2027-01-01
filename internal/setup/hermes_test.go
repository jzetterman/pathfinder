package setup

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/jzetterman/pathfinder/internal/config"
)

const (
	hermesList  = "/.hermes/config.yaml"
	hermesHooks = "/.hermes/plugins/pathfinder/__init__.py"
	soul        = "/.hermes/SOUL.md"
)

func hermesOnly() config.Config {
	cfg := only("hermes", "unslop")
	cfg.Instructions.Enabled = true
	return cfg
}

// hermesHome is a home folder in which Hermes has run.
func hermesHome(t *testing.T, list string) string {
	return home(t, map[string]string{hermesList[1:]: list, soul[1:]: "You are Hermes.", ".hermes/plugins/mine/plugin.yaml": "name: mine\n"})
}

const hermesConfig = "# Mine\nmodel:\n  default: x # keep\nplugins:\n  # about plugins\n  timeout: 3\n\n  enabled:\n    - google\n  disabled: []\nz: 1\n"

// TestHermesCallsEachHook: the plugin has its own list of the hooks, since Hermes has other events.
func TestHermesCallsEachHook(t *testing.T) {
	var calls, want []string
	for _, m := range regexp.MustCompile(`call\('([a-z-]+)', `).FindAllStringSubmatch(hermesPlugin, -1) {
		calls = append(calls, m[1])
	}
	for _, hook := range hooks {
		want = append(want, hook.name)
	}
	slices.Sort(calls)
	slices.Sort(want)
	if !slices.Equal(calls, want) {
		t.Errorf("the plugin calls %v, not %v", calls, want)
	}
}

func TestHermes(t *testing.T) {
	dir := hermesHome(t, hermesConfig)
	before := tree(t, dir)
	j := apply(t, dir, hermesOnly(), "")
	if j.has(t, "Hermes: ~/.hermes/config.yaml\n  plugins.enabled  add\n", "Hermes: ~/.hermes/plugins\n  pathfinder     add  calls the hooks\n"); !j.Calls ||
		text(dir+hermesHooks) != hermesPlugin || text(dir+"/.hermes/plugins/pathfinder/plugin.yaml") != hermesManifest ||
		text(dir+hermesList) != strings.Replace(hermesConfig, "- google\n", "- google\n    - pathfinder\n", 1) ||
		!strings.HasPrefix(text(dir+soul), "You are Hermes.\n\n<!-- pathfinder:begin") || text(dir+"/.hermes/skills/unslop/SKILL.md") == "" {
		t.Errorf("calls: %v\n%s\n%s", j.Calls, j.Text, text(dir+hermesList))
	}
	after := tree(t, dir)
	if j := apply(t, dir, hermesOnly(), ""); j.Changes != 0 || !j.Calls {
		t.Errorf("a second run: %d changes, calls: %v\n%s", j.Changes, j.Calls, j.Text)
	}
	undo(t, dir)
	same(t, "undone", tree(t, dir), before)
	apply(t, dir, hermesOnly(), "")
	if j := uninstall(t, dir); len(j.Left()) > 0 || j.Calls {
		t.Errorf("left %v, calls: %v", j.Left(), j.Calls)
	}
	same(t, "uninstalled", tree(t, dir), before)

	apply(t, dir, hermesOnly(), "")
	apply(t, dir, only("claude"), "").has(t, "plugins.enabled  take out", "pathfinder     take out")
	if text(dir+hermesHooks) != "" || text(dir+hermesList) != hermesConfig {
		t.Error("Hermes is out of the settings, and pf's parts stayed")
	}

	steps := 0
	for n := 1; ; n++ {
		dir := hermesHome(t, hermesConfig)
		if !cut(t, n, func() (*Job, error) { return Plan(dir, hermesOnly(), "") }) {
			break
		}
		steps++
		if open(t, dir) == "" {
			continue
		}
		if j := resume(t, dir); !j.Calls {
			t.Errorf("stopped at %d: the rest calls nothing", n)
		}
		same(t, fmt.Sprintf("stopped at %d", n), tree(t, dir), after)
		undo(t, dir)
		same(t, fmt.Sprintf("stopped at %d, undone", n), tree(t, dir), before)
	}
	if steps < 7 {
		t.Errorf("only %d steps", steps)
	}
}

// TestHermesList: pf adds one name to the list, however the user wrote it, and takes only that out again.
func TestHermesList(t *testing.T) {
	for name, c := range map[string]struct{ before, after, out string }{ // out is without pf, if not before
		"no plugins":     {"a: 1", "a: 1\nplugins:\n  enabled:\n    - pathfinder\n", "a: 1\n"},
		"empty plugins":  {"plugins:\na: 1\n", "plugins:\n  enabled:\n    - pathfinder\na: 1\n", ""},
		"no list":        {"plugins:\n    # x\n    b: 1\n", "plugins:\n    enabled:\n      - pathfinder\n    # x\n    b: 1\n", ""},
		"empty list":     {"plugins:\n  enabled: # mine\n  b: 1\n", "plugins:\n  enabled: # mine\n    - pathfinder\n  b: 1\n", ""},
		"[]":             {"plugins:\n  enabled: []\n", "plugins:\n  enabled: [pathfinder]\n", ""},
		"on one line":    {"plugins:\n  enabled: [a, \"b\"] # c\n", "plugins:\n  enabled: [a, \"b\", pathfinder] # c\n", ""},
		"with spaces":    {"plugins:\n  enabled: [ a ,   b ]\n", "plugins:\n  enabled: [ a ,   b, pathfinder ]\n", ""},
		"a last comma":   {"plugins:\n  enabled: [ a ,   b, ]\n", "plugins:\n  enabled: [ a ,   b, pathfinder, ]\n", ""},
		"[ ]":            {"plugins:\n  enabled: [ ]\n", "plugins:\n  enabled: [pathfinder ]\n", ""},
		"without indent": {"plugins:\n  enabled:\n  - a\n  - b # c\n  c: 1", "plugins:\n  enabled:\n  - a\n  - b # c\n  - pathfinder\n  c: 1", ""},
		"at the end":     {"plugins:\n  enabled:\n    - a", "plugins:\n  enabled:\n    - a\n    - pathfinder\n", "plugins:\n  enabled:\n    - a\n"},
		"line ends":      {"plugins:\r\n  enabled:\r\n    - a\r\n", "plugins:\r\n  enabled:\r\n    - a\r\n    - pathfinder\r\n", ""},
	} {
		after, err := putListed(c.before, listedHook(), "")
		if err != nil || after != c.after {
			t.Errorf("%s: %v\n%s", name, err, after)
		}
		if again, err := putListed(after, listedHook(), ""); err != nil || again != after {
			t.Errorf("%s: twice: %v\n%s", name, err, again)
		}
		if c.out == "" {
			c.out = c.before
		}
		if out, err := putListed(after, nil, c.before); err != nil || out != c.out {
			t.Errorf("%s: taken out: %v\n%s", name, err, out)
		}
	}
	for name, text := range map[string]string{
		"a map on one line": "plugins: {enabled: [a]}\n", "over two lines": "plugins:\n  enabled: [a,\n    b]\n", "a word": "plugins:\n  enabled: yes\n",
		"an alias": "x: &x [a]\nplugins:\n  enabled: *x\n", "two texts": "a: 1\n---\nb: 1\n", "one line": "{a: 1}\n",
		"a bracket in a name": "plugins:\n  enabled: [\"a]\", b]\n", "a rare line end": "# a\u2028b: 1\nplugins:\n  enabled:\n    - a\n",
	} {
		if after, err := putListed(text, listedHook(), ""); err == nil || !strings.Contains(err.Error(), "hermes plugins enable pathfinder") {
			t.Errorf("%s: %v\n%s", name, err, after)
		}
	}
	for name, text := range map[string]string{"twice": "a: 1\na: 2\n", "broken": "a: [\n", "a list": "- a\n"} {
		if valid(text, "hermes", false, false) == nil {
			t.Errorf("%s is valid", name)
		}
	}
}

// TestHermesListComment: a comment that the user wrote next to our name stays.
func TestHermesListComment(t *testing.T) {
	for before, want := range map[string]string{
		"plugins:\n  enabled:\n    - a\n    - pathfinder # why\n": "plugins:\n  enabled:\n    - a\n    # why\n",
		"plugins:\n  enabled:\n    - 'pathfinder'  # why\n":       "plugins:\n  enabled: []\n    # why\n",
	} {
		if got, err := putListed(before, nil, "plugins:\n  enabled: []\n"); err != nil || got != want {
			t.Errorf("%v\n%s", err, got)
		}
	}
}

// TestHermesListLater: a change of the user's after the install keeps the list that pf made, and no longer than needed.
func TestHermesListLater(t *testing.T) {
	oneLine := regexp.MustCompile(`enabled:\n +- pathfinder`)
	for _, list := range []string{"model: a\n", "plugins:\n  timeout: 3\nmodel: a\n", "plugins:\nmodel: a\n", "plugins:\n  enabled:\nmodel: a\n"} {
		dir := hermesHome(t, list)
		apply(t, dir, hermesOnly(), "")
		write(t, dir+hermesList, strings.Replace(text(dir+hermesList), "model: a", "model: b", 1))
		if uninstall(t, dir); text(dir+hermesList) != strings.Replace(list, "model: a", "model: b", 1) {
			t.Errorf("%q became %q", list, text(dir+hermesList))
		}
		for _, form := range []string{"enabled: [pathfinder]", "enabled:  [ pathfinder ]"} { // and with the list on one line
			dir = hermesHome(t, list)
			apply(t, dir, hermesOnly(), "")
			write(t, dir+hermesList, oneLine.ReplaceAllString(text(dir+hermesList), form))
			if uninstall(t, dir); text(dir+hermesList) != list {
				t.Errorf("%s: %q became %q", form, list, text(dir+hermesList))
			}
			dir = hermesHome(t, list) // a comment of the user's stays, whatever it says
			apply(t, dir, hermesOnly(), "")
			write(t, dir+hermesList, oneLine.ReplaceAllString(text(dir+hermesList), form+" # keep: []"))
			if uninstall(t, dir); !strings.Contains(text(dir+hermesList), " # keep: []\n") {
				t.Errorf("%s with a comment: %q became %q", form, list, text(dir+hermesList))
			}
		}
		dir = hermesHome(t, list)
		apply(t, dir, hermesOnly(), "")
		write(t, dir+hermesList, strings.Replace(text(dir+hermesList), "- pathfinder", "- pathfinder\n    - mine", 1))
		if uninstall(t, dir); !strings.Contains(text(dir+hermesList), "- mine") || len(findListed(text(dir+hermesList))) > 0 {
			t.Errorf("%q became %q", list, text(dir+hermesList))
		}
	}
	if out, err := putListed("plugins:\n  enabled:\n    -\n      'pathfinder' # keep\n", nil, ""); err == nil {
		t.Errorf("a dash on its own line: %q", out)
	}
}

// TestHermesListAlias: Hermes follows an alias, so a name behind one counts.
func TestHermesListAlias(t *testing.T) {
	off := "off: &off [pathfinder]\nplugins:\n  disabled: *off\n"
	dir := hermesHome(t, off)
	if apply(t, dir, hermesOnly(), "").has(t, string(Changed)); text(dir+hermesList) != off {
		t.Error(text(dir + hermesList))
	}
	if j, err := Plan(dir, hermesOnly(), "hermes/plugins.enabled"); err != nil || !strings.Contains(j.Text, "Take pathfinder out of plugins.disabled in it yourself") {
		t.Errorf("%v\n%s", err, j.Text)
	}
}

func FuzzHermesList(f *testing.F) {
	f.Add(hermesConfig)
	f.Add("# a\rb\n\u2028\n")
	f.Add("plugins:\n  enabled: # x\nb: 1\n")
	f.Add("plugins:\n  enabled: [ a ,  b, ]\n")
	f.Add("plugins:\n  enabled: [a, pathfinder]\n  disabled:\n  - pathfinder\n")
	f.Fuzz(func(t *testing.T, text string) {
		if valid(text, "hermes", false, false) != nil {
			return
		}
		after, err := putListed(text, listedHook(), "")
		if err != nil {
			return
		}
		var all struct{ Plugins struct{ Enabled []any } }
		if err := yaml.Unmarshal([]byte(after), &all); err != nil || !slices.Contains(all.Plugins.Enabled, any(extension)) {
			t.Errorf("%v\n%q\n%q", err, text, after)
		}
		if out, err := putListed(after, nil, text); len(findListed(text)) == 0 && (err != nil || strings.TrimRight(out, "\r\n") != strings.TrimRight(text, "\r\n")) {
			t.Errorf("%v\n%q\n%q\n%q", err, text, after, out)
		}
		if out, err := putListed(after, nil, text); err == nil && len(findListed(out)) > 0 {
			t.Errorf("still there: %q", out)
		}
	})
}

// TestHermesKeepsYourChoice: the user can turn the plugin off with Hermes's own command, and can have another one with
// this name.
func TestHermesKeepsYourChoice(t *testing.T) {
	dir := hermesHome(t, hermesConfig)
	apply(t, dir, hermesOnly(), "")
	off := strings.Replace(hermesConfig, "disabled: []", "disabled:\n    - pathfinder", 1)
	write(t, dir+hermesList, off)
	apply(t, dir, hermesOnly(), "").has(t, string(Changed), "pf apply --overwrite hermes/plugins.enabled")
	if text(dir+hermesList) != off {
		t.Error("pf turned it on again")
	}
	apply(t, dir, hermesOnly(), "hermes/plugins.enabled")
	if got := findListed(text(dir + hermesList)); len(got) != 1 || got[0].hook.Event != "enabled" {
		t.Errorf("not on again:\n%s", text(dir+hermesList))
	}
	if undo(t, dir); text(dir+hermesList) != off {
		t.Errorf("not off again:\n%s", text(dir+hermesList))
	}
	if j := uninstall(t, dir); text(dir+hermesList) != off || len(j.Left()) > 0 {
		t.Errorf("left %v\n%s", j.Left(), text(dir+hermesList))
	}

	theirs := strings.Replace(hermesConfig, "- google", "- pathfinder", 1)
	for _, list := range []string{hermesConfig, theirs} {
		dir = hermesHome(t, list)
		write(t, dir+hermesHooks, "mine")
		apply(t, dir, hermesOnly(), "").has(t, "pathfinder     "+string(Taken))
		if uninstall(t, dir); text(dir+hermesList) != list || text(dir+hermesHooks) != "mine" {
			t.Errorf("the plugin of the user:\n%s", text(dir+hermesList))
		}
	}
}

// TestHermesCache: Python keeps a file of its own next to the plugin. That is no change by the user.
func TestHermesCache(t *testing.T) {
	dir := hermesHome(t, hermesConfig)
	before := tree(t, dir)
	apply(t, dir, hermesOnly(), "")
	cache := dir + "/.hermes/plugins/pathfinder/__pycache__/"
	write(t, cache+"__init__.cpython-314.pyc", "\xff")
	if j := apply(t, dir, hermesOnly(), ""); j.Changes != 0 || strings.Contains(j.Text, string(Odd)) {
		t.Errorf("the cache counts:\n%s", j.Text)
	}
	uninstall(t, dir)
	same(t, "uninstalled", tree(t, dir), before)

	apply(t, dir, hermesOnly(), "")
	write(t, cache+"mine.txt", "x")
	write(t, cache+"mine.cpython-314.pyc", "x")
	write(t, cache+"__init__.backup.pyc", "x")
	if uninstall(t, dir); text(cache+"mine.txt") != "x" || text(cache+"__init__.backup.pyc") != "x" || text(cache+"mine.cpython-314.pyc") != "x" {
		t.Error("a file of the user went")
	}
}

// TestHermesNotStarted: Hermes writes its files when they are missing, and pf's would keep it from that.
func TestHermesNotStarted(t *testing.T) {
	dir := home(t, map[string]string{".hermes/x": ""})
	before := tree(t, dir)
	j := apply(t, dir, hermesOnly(), "")
	if j.has(t, "Start Hermes once"); !j.Skipped || text(dir+hermesList) != "" || text(dir+soul) != "" {
		t.Errorf("skipped: %v\n%s", j.Skipped, j.Text)
	}
	uninstall(t, dir)
	same(t, "uninstalled", tree(t, dir), before)
}

func TestHermesProfile(t *testing.T) {
	dir := hermesHome(t, hermesConfig)
	write(t, dir+"/.hermes/active_profile", "work\n")
	apply(t, dir, hermesOnly(), "").has(t, "HERMES_HOME=~/.hermes/profiles/work pf apply")
	write(t, dir+"/.hermes/profiles/work/config.yaml", "a: 1\n")
	write(t, dir+"/.hermes/profiles/work/SOUL.md", "I am another.\n")
	t.Setenv("HERMES_HOME", "~/.hermes/profiles/work")
	if j := apply(t, dir, hermesOnly(), ""); strings.Contains(j.Text, "active") || !strings.Contains(text(dir+"/.hermes/profiles/work/config.yaml"), "- pathfinder") ||
		!strings.Contains(text(dir+hermesList), "- pathfinder") {
		t.Errorf("the other profile:\n%s", j.Text)
	}
}

// TestHermesPlugin loads the plugin as Hermes does, with a stand-in for pf.
func TestHermesPlugin(t *testing.T) {
	real, err := exec.Command("python3", "-c", "import sys; print(sys.executable)").Output() // a version manager's needs the home folder
	if err != nil {
		t.Skip("no python3")
	}
	python := strings.TrimSpace(string(real))
	dir := hermesHome(t, hermesConfig)
	t.Setenv("HOME", dir) // the plugin calls the pf there
	apply(t, dir, hermesOnly(), "")
	write(t, dir+"/.local/bin/pf", "#!/bin/sh\n/bin/cat >> \"$HOME/events\"\ncase $2 in\n"+
		"guard) echo 'not that' >&2; exit 2;;\nstop) echo 'fix it' >&2; exit 2;;\npost-edit) echo 'bad file' >&2; exit 2;;\n"+
		"turn-start) echo '{\"systemMessage\": \"news\"}';;\nsession-start) echo broken >&2; exit 1;;\n"+
		"post-merge) echo '{\"hookSpecificOutput\": {\"additionalContext\": \"merged\"}}';;\nesac\n")
	os.Chmod(dir+"/.local/bin/pf", 0o755)
	write(t, dir+"/slow", "#!/bin/sh\nexec /bin/sleep 3\n")
	os.Chmod(dir+"/slow", 0o755)
	script := `
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location('p', sys.argv[1]); p = importlib.util.module_from_spec(spec); spec.loader.exec_module(p)
on = {}
class C: register_hook = register_middleware = staticmethod(on.__setitem__)
p.register(C)
def show(name, **kw): print(name, json.dumps(on[name](**kw)))
show('pre_tool_call', tool_name='terminal', args={'command': 'x'}, session_id='s')
show('tool_execution', tool_name='patch', args={}, next_call=lambda args: '{"files_modified": ["é"]}', new='field')
show('tool_execution', tool_name='patch', args={'device': 'user'}, next_call=lambda args: '{}')
show('tool_execution', tool_name='write_file', args={}, next_call=lambda args: '{"error": "no"}')
show('tool_execution', tool_name='terminal', args={}, next_call=lambda args: '{"error": "refused"}')
show('tool_execution', tool_name='terminal', args={}, next_call=lambda args: '{"exit_code": 1, "error": null}')
show('tool_execution', tool_name='terminal', args={}, next_call=lambda args: 'text')
show('tool_execution', tool_name='read_file', args={}, next_call=lambda args: 'text')
show('pre_llm_call', user_message='hi', is_first_turn=True, session_id='s')
show('pre_llm_call', platform='subagent')
show('pre_verify', session_id='s')
show('pre_verify', session_id='s', platform='subagent')
import types
sys.modules['tools'] = types.ModuleType('tools'); far = sys.modules['tools.terminal_tool'] = types.ModuleType('tools.terminal_tool')
sys.modules['tools'].terminal_tool = far
far._get_env_config = lambda: {'env_type': 'ssh', 'cwd': '/far'}; far.tool_session_cwd = lambda task: None
show('tool_execution', tool_name='patch', args={}, next_call=lambda args: '{}')
show('pre_verify', session_id='s')
show('pre_tool_call', tool_name='terminal', args={'command': 'x'}, session_id='s')
p.call('session-start', 30, 'elsewhere', None)
p.news.pop('elsewhere', None)
far._get_env_config = lambda: {'env_type': 'local', 'cwd': '/far'}
w = sys.modules['terminal_backends'] = types.ModuleType('terminal_backends'); w = w.workspace_paths = sys.modules['terminal_backends.workspace_paths'] = types.ModuleType('w')
w._terminal_env_type_for_task = lambda task: 'docker' if task == 'far' else 'local'
show('tool_execution', tool_name='patch', args={}, next_call=lambda args: '{}', task_id='far')
show('tool_execution', tool_name='patch', args={}, next_call=lambda args: '{}', task_id='near')
p.PROGRAM = sys.argv[2]
print(p.call('stop', .5, 'u', 'near')[1], 'timed out' in p.news.pop('u')[0])
p.PROGRAM = '/none'
show('pre_tool_call', tool_name='terminal', args={'command': 'x'}, session_id='t')
show('pre_tool_call', tool_name='terminal', args=None, session_id='t')
print(p.news)
`
	out, err := exec.Command(python, "-B", "-c", script, dir+hermesHooks, dir+"/slow").Output()
	block := text(dir + soul)
	block = strings.TrimSpace(block[strings.Index(block, "<!--"):])
	quoted := strings.NewReplacer("\\", `\\`, "\n", `\n`, `"`, `\"`).Replace(block)
	want := `pre_tool_call {"action": "block", "message": "not that"}
tool_execution "{\"files_modified\": [\"\u00e9\"], \"pathfinder\": \"bad file\"}"
tool_execution "{}"
tool_execution "{\"error\": \"no\"}"
tool_execution "{\"error\": \"refused\"}"
tool_execution "{\"exit_code\": 1, \"error\": null, \"pathfinder\": \"merged\"}"
tool_execution "text\n\nmerged"
tool_execution "text"
pre_llm_call {"context": "Tell the user this before you go on:\nbroken\nnews"}
pre_llm_call {"context": "` + quoted + `"}
pre_verify {"action": "continue", "message": "fix it"}
pre_verify null
tool_execution "{}"
pre_verify null
pre_tool_call {"action": "block", "message": "not that"}
tool_execution "{}"
tool_execution "{\"pathfinder\": \"bad file\"}"
False True
pre_tool_call null
pre_tool_call null
{'t': ["pathfinder: a hook did not run: [Errno 2] No such file or directory: '/none'"]}
`
	if string(out) != want {
		t.Errorf("%v\ngot  %s\nwant %s", err, out, want)
	}
	if events := text(dir + "/events"); !strings.Contains(events, `{"session_id": "elsewhere", "cwd": "/"}`) { // so pf updates no repo here
		t.Error(events)
	}
	if events := text(dir + "/events"); !strings.Contains(events, `"cwd": "/`) || !strings.Contains(events, `"session_id": "s"`) || !strings.Contains(events, `"prompt": "hi"`) {
		t.Error(events)
	}
}
