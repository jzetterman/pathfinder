package setup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
)

const grokConfig = ".grok-work/config.toml"

// TestApart: in an added profile, one setting keeps the plugins of Claude Code out of Grok. All else in the file stays.
func TestApart(t *testing.T) {
	const ours = "[claude_compat]\nimported = true\n"
	theirs := "[models]\ndefault = \"x\" # mine\n"
	first, work := pair(only("claude,grok"))
	work.Adopt = true
	alone := first
	alone.Profiles = nil
	remove := func(dir string) string {
		apply(t, dir, alone, "")
		return text(dir + "/" + grokConfig)
	}

	dir := home(t, map[string]string{".grok/config.toml": theirs, grokConfig: theirs})
	before := tree(t, dir)
	j := applyBoth(t, dir, first, work)
	j.has(t, "Grok (work): ~/.grok-work/config.toml\n  apart          add\n  note: this keeps the plugins")
	if text(dir+"/"+grokConfig) != theirs+"\n"+ours || text(dir+"/.grok/config.toml") != theirs {
		t.Error(text(dir+"/"+grokConfig), text(dir+"/.grok/config.toml"))
	}
	if j := applyBoth(t, dir, first, work); j.Changes != 0 {
		t.Error(j.Text)
	}
	undo(t, dir)
	same(t, "undone", tree(t, dir), before)
	applyBoth(t, dir, first, work)
	uninstall(t, dir)
	same(t, "out", tree(t, dir), before)

	// Grok writes the file anew, without the comments.
	applyBoth(t, dir, first, work)
	write(t, dir+"/"+grokConfig, "[models]\ndefault = \"x\"\n\n"+ours+"\n[mcp_servers.foo]\ncommand = \"true\"\n")
	if j := applyBoth(t, dir, first, work); j.Changes != 0 {
		t.Error(j.Text)
	}
	if now := remove(dir); now != "[models]\ndefault = \"x\"\n\n[mcp_servers.foo]\ncommand = \"true\"\n" {
		t.Errorf("%q", now)
	}

	// A file that pf made goes, and what the user wrote in it stays.
	dir = home(t, nil)
	j = applyBoth(t, dir, first, work)
	if j.has(t, grokConfig+" (new file)"); text(dir+"/"+grokConfig) != ours {
		t.Error(text(dir + "/" + grokConfig))
	}
	if remove(dir); slices.Contains(names(dir+"/.grok-work"), "config.toml") {
		t.Error("the file is still there")
	}
	applyBoth(t, dir, first, work)
	write(t, dir+"/"+grokConfig, ours+"more = 1\n")
	if now := remove(dir); now != "[claude_compat]\nmore = 1\n" {
		t.Errorf("%q", now)
	}

	// The setting can be the user's: with the same value, with another one, or taken out.
	dir = home(t, map[string]string{grokConfig: ours})
	if j := applyBoth(t, dir, first, work); strings.Contains(j.Text+j.Unchanged, "grok-work/config.toml") {
		t.Error(j.Text)
	}
	if now := remove(dir); now != ours {
		t.Errorf("%q", now)
	}
	applyBoth(t, dir, first, work)
	if uninstall(t, dir); text(dir+"/"+grokConfig) != ours {
		t.Error(text(dir + "/" + grokConfig))
	}
	off := strings.Replace(ours, "true", "false", 1)
	dir = home(t, map[string]string{grokConfig: off})
	applyBoth(t, dir, first, work).has(t, string(Changed), "pf apply --overwrite grok-work/apart")
	if text(dir+"/"+grokConfig) != off {
		t.Error(text(dir + "/" + grokConfig))
	}
	if j := do(t, func() (*Job, error) { return Plan(dir, first, "grok-work/apart", work) }); strings.Contains(j.Text+j.Unchanged, "pathfinder.json") || j.Calls {
		t.Error(j.Text)
	}
	if j, err := Undo(dir); err != nil || j.Calls {
		t.Error("this run touches no hook", err)
	}
	if text(dir+"/"+grokConfig) != ours {
		t.Error(text(dir + "/" + grokConfig))
	}
	write(t, dir+"/"+grokConfig, theirs)
	if applyBoth(t, dir, first, work).has(t, string(Gone)); text(dir+"/"+grokConfig) != theirs {
		t.Error(text(dir + "/" + grokConfig))
	}

	// A table of the user's stays, and so does a file that they moved.
	dir = home(t, map[string]string{grokConfig: "[claude_compat]\n"})
	applyBoth(t, dir, first, work)
	write(t, dir+"/"+grokConfig, ours+"\n[x]\n")
	if now := remove(dir); now != "[claude_compat]\n\n[x]\n" {
		t.Errorf("%q", now)
	}
	dir = home(t, nil)
	applyBoth(t, dir, first, work)
	os.Rename(dir+"/"+grokConfig, dir+"/moved.toml")
	os.Symlink("../moved.toml", dir+"/"+grokConfig)
	applyBoth(t, dir, first, work)
	if now := remove(dir); now != "" || !slices.Contains(names(dir), "moved.toml") {
		t.Errorf("%q", now)
	}

	// Grok on its own in the default profile does not get it.
	dir = home(t, nil)
	first, work = pair(only("grok"))
	if applyBoth(t, dir, first, work); text(dir+"/.grok/config.toml") != "" || text(dir+"/"+grokConfig) != ours {
		t.Error("the setting is for the added profile")
	}
	first, work = pair(only("claude,grok"))
	work.Adopt = true

	// pf leaves a file that it cannot read or change, and one that the default profile has too.
	for name, c := range map[string]struct{ text, want string }{
		"broken":        {"[models\n", "it is not valid TOML"},
		"inline table":  {"claude_compat = { other = 1 }\n", "Set claude_compat.imported yourself"},
		"another shape": {"claude_compat = 1\n", "Set claude_compat.imported yourself"},
	} {
		dir := home(t, map[string]string{grokConfig: c.text})
		if applyBoth(t, dir, first, work).has(t, c.want); text(dir+"/"+grokConfig) != c.text {
			t.Errorf("%s: %q", name, text(dir+"/"+grokConfig))
		}
	}
	dir = home(t, map[string]string{".grok/config.toml": theirs, ".grok-work/x": ""})
	os.Symlink("../.grok/config.toml", dir+"/"+grokConfig)
	if applyBoth(t, dir, first, work).has(t, "this is also the file of Grok. So pf leaves it"); text(dir+"/.grok/config.toml") != theirs {
		t.Error("the default profile's Grok has the setting now")
	}
	dir = home(t, map[string]string{"shared.toml": theirs, ".grok/x": "", ".grok-work/x": ""})
	os.Symlink("../shared.toml", dir+"/.grok/config.toml")
	os.Symlink("../shared.toml", dir+"/"+grokConfig)
	if applyBoth(t, dir, first, work).has(t, "this is also the file of Grok. So pf leaves it"); text(dir+"/shared.toml") != theirs {
		t.Error("both have a link, and the setting is in the file")
	}

	write(t, dir+"/shared.toml", ours)
	if j := applyBoth(t, dir, first, work); strings.Contains(j.Text+j.Unchanged, grokConfig) {
		t.Error("the setting is on", j.Text)
	}

	// A link that leads to the default profile's file later: the setting in there is not pf's.
	dir = home(t, map[string]string{".grok/config.toml": ours + theirs, "other.toml": theirs, ".grok-work/x": ""})
	os.Symlink("../other.toml", dir+"/"+grokConfig)
	applyBoth(t, dir, first, work)
	os.Remove(dir + "/" + grokConfig)
	os.Symlink("../.grok/config.toml", dir+"/"+grokConfig)
	if uninstall(t, dir); text(dir+"/.grok/config.toml") != ours+theirs || text(dir+"/other.toml") != theirs {
		t.Error(text(dir+"/.grok/config.toml"), text(dir+"/other.toml"))
	}

	dir = home(t, map[string]string{".grok/config.toml": ours, ".grok-work/x": ""}) // also when the texts are the same
	os.Symlink("../other.toml", dir+"/"+grokConfig)
	write(t, dir+"/other.toml", "")
	applyBoth(t, dir, first, work)
	os.Remove(dir + "/" + grokConfig)
	os.Symlink("../.grok/config.toml", dir+"/"+grokConfig)
	if uninstall(t, dir); text(dir+"/.grok/config.toml") != ours || text(dir+"/other.toml") != "" {
		t.Error(text(dir+"/.grok/config.toml"), text(dir+"/other.toml"))
	}

	for _, place := range []string{".grok/config.toml", "theirs.toml"} { // a file becomes a link, and the first one cannot be read
		dir := home(t, map[string]string{place: ours})
		applyBoth(t, dir, first, work)
		link := dir + "/" + grokConfig
		os.Remove(link)
		if place == "theirs.toml" {
			write(t, dir+"/other.toml", "")
			os.Symlink("../other.toml", link)
			applyBoth(t, dir, first, work)
			os.Remove(dir + "/other.toml")
			os.Mkdir(dir+"/other.toml", 0o755)
			os.Remove(link)
		}
		os.Symlink("../"+place, link)
		if uninstall(t, dir); text(dir+"/"+place) != ours {
			t.Errorf("%s: %q", place, text(dir+"/"+place))
		}
	}
	for place, theirs := range map[string]string{".grok/config.toml": ours, "theirs.toml": ours + theirs} { // the first file becomes a link, and the link leads elsewhere
		dir := home(t, map[string]string{place: theirs, "other.toml": "", "new.toml": "", ".grok-work/x": ""})
		link := dir + "/" + grokConfig
		os.Symlink("../other.toml", link)
		applyBoth(t, dir, first, work)
		os.Remove(dir + "/other.toml")
		os.Symlink(place, dir+"/other.toml")
		os.Remove(link)
		os.Symlink("../new.toml", link)
		if uninstall(t, dir); text(dir+"/"+place) != theirs {
			t.Errorf("%s: %q", place, text(dir+"/"+place))
		}
	}
	dir = home(t, map[string]string{".grok-play/config.toml": ""})
	target, _ := filepath.EvalSymlinks(dir + "/.grok-play/config.toml")
	for profile, want := range map[string]string{"": "Grok (play)", "work": "Grok (play)", "play": ""} {
		if got := (doc{harness: called("grok", profile, "work", "play"), apart: true}).sharedWith(dir, target); got != want {
			t.Errorf("%s shares the file with %q", profile, got)
		}
	}

	// The user moves the file, and the link with it.
	dir = home(t, map[string]string{".grok/config.toml": ours, "other.toml": "", ".grok-work/x": ""})
	os.Symlink("../other.toml", dir+"/"+grokConfig)
	applyBoth(t, dir, first, work)
	os.Rename(dir+"/other.toml", dir+"/moved.toml")
	os.Remove(dir + "/" + grokConfig)
	os.Symlink("../moved.toml", dir+"/"+grokConfig)
	if uninstall(t, dir); text(dir+"/moved.toml") != "" {
		t.Error("the setting is still in the file that the user moved")
	}

	// With a dotted key in the file, pf writes one too.
	dir = home(t, map[string]string{grokConfig: "claude_compat.other = 1\n"})
	before = tree(t, dir)
	applyBoth(t, dir, first, work).has(t, "apart          add")
	undo(t, dir)
	same(t, "undone", tree(t, dir), before)
	applyBoth(t, dir, first, work)
	uninstall(t, dir)
	same(t, "out", tree(t, dir), before)
}

// TestApartOverwrite: the user's own value comes back when pf's goes, also after a stop, and what they changed since stays.
func TestApartOverwrite(t *testing.T) {
	const off, on = "[claude_compat]\nimported = false\n", "[claude_compat]\nimported = true\n"
	const more = "\n[ui]\nx = 1\n"
	first, work := pair(only("grok"))
	work.Adopt = true
	ready := func(added string) string {
		dir := home(t, map[string]string{grokConfig: off})
		applyBoth(t, dir, first, work)
		do(t, func() (*Job, error) { return Plan(dir, first, "grok-work/apart", work) })
		applyBoth(t, dir, first, work) // the next run keeps what the user had
		if now := text(dir + "/" + grokConfig); now != on {
			t.Fatal(now)
		}
		write(t, dir+"/"+grokConfig, on+added)
		return dir
	}
	expect := func(dir, want string) {
		t.Helper()
		if now := text(dir + "/" + grokConfig); now != want {
			t.Errorf("%q, not %q", now, want)
		}
	}
	for _, added := range []string{"", more} {
		dir := ready(added)
		uninstall(t, dir).has(t, "apart          put back as it was")
		expect(dir, off+added)

		dir = ready(added)
		alone := first
		alone.Profiles = nil
		apply(t, dir, alone, "")
		expect(dir, off+added)
		undo(t, dir)
		expect(dir, on+added)

		for n, stopped := 1, true; stopped; n++ {
			for _, back := range []bool{false, true} {
				dir = ready(added)
				if stopped = cut(t, n, func() (*Job, error) { return Remove(dir) }); !stopped {
					break
				}
				if kind, _ := Cut(dir); kind == "" { // before the first record, or after the last one
					continue
				}
				if back {
					undo(t, dir)
					expect(dir, on+added)
				} else {
					resume(t, dir)
					expect(dir, off+added)
				}
			}
		}
	}

	// A value that the user puts there after pf's is theirs.
	dir := ready("")
	write(t, dir+"/"+grokConfig, off+"# mine\n")
	uninstall(t, dir)
	expect(dir, off+"# mine\n")
}

// TestLoose: a start tells when the guard or Grok's setting is gone.
func TestLoose(t *testing.T) {
	dir := home(t, nil)
	first, work := pair(only("claude,codex,grok"))
	applyBoth(t, dir, first, work)
	expect := func(name string, want ...string) {
		t.Helper()
		got := Loose(dir, name, "work")
		if len(got) != len(want) {
			t.Fatalf("%s: %q", name, got)
		}
		for i := range want {
			if !strings.Contains(got[i], want[i]) {
				t.Errorf("%s: %q", name, got[i])
			}
		}
	}
	expect("claude")
	expect("codex")
	expect("grok")
	write(t, dir+"/"+workClaude, strings.Replace(text(dir+"/"+workClaude), "PreToolUse", "Stop2", 1)) // there it does nothing
	expect("claude", "the guard is not in")
	write(t, dir+"/"+workClaude, "{}")
	expect("claude", ".claude-work/settings.json any more, so pf blocks nothing in this profile. To put it back: pf apply --overwrite claude-work/guard")
	write(t, dir+"/"+grokConfig, "[claude_compat]\nimported = false\n")
	expect("grok", "claude_compat.imported is not true in "+dir+"/.grok-work/config.toml")
	os.Remove(dir + "/" + grokConfig)
	os.Remove(dir + "/.grok-work/hooks/pathfinder.json")
	expect("grok", "--overwrite grok-work/guard", "claude_compat.imported is not true")
}

func names(dir string) (all []string) {
	there, _ := os.ReadDir(dir)
	for _, d := range there {
		all = append(all, d.Name())
	}
	return all
}

func TestEnvironment(t *testing.T) {
	home := home(t, nil)
	shell := []string{"PATH=/bin", "EDITOR=vi", "ANTHROPIC_API_KEY=k", "CLAUDE_CODE_OAUTH_TOKEN=k", "OPENAI_BASE_URL=u", "XAI_API_KEY=k", "GROK_AUTH=a", "CODEX_API_KEY=k",
		"CLAUDE_CODE_SSE_PORT=1", "GROK_CLAUDE_HOOKS_ENABLED=true", "CLAUDE_CONFIG_DIR=" + home + "/mine", "CODEX_HOME=" + home + "/.codex-work", "GROK_HOME=" + home + "/.grok-play", "HERMES_HOME=" + home + "/.hermes"}
	for profile, want := range map[string][]string{
		config.DefaultProfile: {"CLAUDE_CONFIG_DIR=" + home + "/mine", "HERMES_HOME=" + home + "/.hermes", "GROK_HOME=" + home + "/.grok-play", "GROK_CLAUDE_HOOKS_ENABLED=true"},
		"work": {"CLAUDE_CONFIG_DIR=" + home + "/.claude-work", "CODEX_HOME=" + home + "/.codex-work", "GROK_HOME=" + home + "/.grok-work", "HERMES_HOME=" + home + "/.hermes-work",
			"PI_CODING_AGENT_DIR=" + home + "/.pi/agent-work"},
	} {
		if profile == "work" {
			for _, vendor := range []string{"CLAUDE", "CODEX", "CURSOR"} {
				for _, what := range []string{"AGENTS", "HOOKS", "MCPS", "RULES", "SESSIONS", "SKILLS"} {
					want = append(want, "GROK_"+vendor+"_"+what+"_ENABLED=false")
				}
			}
		}
		want = append(want, "PATH=/bin", "EDITOR=vi", "CLAUDE_CODE_SSE_PORT=1")
		got, left := Environment(home, profile, []string{"work"}, shell, false)
		slices.Sort(got)
		if slices.Sort(want); !slices.Equal(got, want) {
			t.Errorf("%s has\n%q\nnot\n%q", profile, got, want)
		}
		stay := []string{"ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN", "OPENAI_BASE_URL", "XAI_API_KEY", "GROK_AUTH", "CODEX_API_KEY"}
		if profile == "work" {
			stay = append(stay, "GROK_CLAUDE_HOOKS_ENABLED")
		}
		if !slices.Equal(left, stay) {
			t.Errorf("%s leaves %q", profile, left)
		}
	}
}

// TestEnvironmentInT3: what T3 Code tells the agent stays, and what is about an account does not.
func TestEnvironmentInT3(t *testing.T) {
	speaks := []string{"CLAUDE_AGENT_SDK_VERSION=1", "CLAUDE_CODE_ENTRYPOINT=x", "CLAUDE_CODE_TASK_LIST_ID=x", "CODEX_INTERNAL_ORIGINATOR_OVERRIDE=x"}
	stay := []string{"CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_SUBAGENT_MODEL", "CLAUDE_CODE_API_KEY_HELPER_TTL_MS", "ANTHROPIC_BASE_URL", "CODEX_API_KEY", "CODEX_CA_CERTIFICATE"}
	shell := slices.Clone(speaks)
	for _, name := range stay {
		shell = append(shell, name+"=k")
	}
	got, left := Environment(home(t, nil), "work", []string{"work"}, shell, true)
	if !slices.Equal(left, stay) {
		t.Errorf("left %q", left)
	}
	if _, left := Environment(home(t, nil), "work", []string{"work"}, shell, false); len(left) != len(shell) {
		t.Errorf("in a terminal, left %q", left)
	}
	for _, v := range speaks {
		if !slices.Contains(got, v) {
			t.Error("without", v)
		}
	}
}

func TestWhose(t *testing.T) {
	dir := home(t, map[string]string{".claude-work/x": "", ".claude/x": ""})
	os.Symlink(".claude-work", dir+"/alias")
	for value, want := range map[string]string{"": "default", "/.claude": "default", "/.claude/": "default", "/.claude-work": "work", "/x/../.claude-work/": "work", "/alias": "work",
		"/.claude-play": "", "/.claude-worker": "", "/.codex-work": "", "/other": ""} {
		if value != "" {
			value = dir + value
		}
		if got := Whose(dir, "CLAUDE_CONFIG_DIR", value, []string{"work"}); got != want {
			t.Errorf("%s is that of %q", value, got)
		}
	}
	if Whose(dir, "PI_CODING_AGENT_DIR", "~/.pi/agent-work", []string{"work"}) != "work" || Whose(dir, "CODEX_HOME", dir+"/.codex-work", []string{"work"}) != "work" ||
		Whose(dir, "PATH", "", nil) != "" {
		t.Error("another variable")
	}
}

// TestGuarded: what counts is that the harness calls the hooks, not that pf added something else.
func TestGuarded(t *testing.T) {
	dir := home(t, map[string]string{workClaude: "{broken", ".grok-work/hooks/pathfinder.json": "{broken"})
	first, work := pair(only("claude,codex,grok"))
	first.Instructions.Enabled, work.Instructions.Enabled, work.Adopt = true, true, true
	applyBoth(t, dir, first, work)
	for harness, want := range map[string]bool{"claude": false, "codex": true, "grok": false} {
		if Guarded(dir, harness, "work") != want || Guarded(dir, harness, "play") {
			t.Error(harness, !want)
		}
	}
}
