package setup

import (
	"os"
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
		got, left := Environment(home, profile, []string{"work"}, shell)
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
