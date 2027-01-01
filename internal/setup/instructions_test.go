package setup

import (
	"os"
	"strings"
	"testing"

	"github.com/jzetterman/pathfinder/internal/config"
)

func TestInstructionsFollowSettings(t *testing.T) {
	dir := home(t, nil)
	show := func(cfg config.Config) string {
		t.Helper()
		text, err := Instructions(dir, cfg)
		if err != nil || strings.Contains(text, "\n\n\n") || strings.Contains(text, "{{") || strings.Contains(text, "no value") ||
			!strings.HasPrefix(text, "<!-- pathfinder:begin ") || !strings.HasSuffix(text, "\n<!-- pathfinder:end -->") {
			t.Errorf("%v\n%s", err, text)
		}
		for _, line := range strings.Split(text, "\n") {
			if strings.TrimRight(line, " \t") != line {
				t.Errorf("a space at the end of %q", line)
			}
		}
		return text
	}
	plain := show(config.Default())
	if _, rest, _ := strings.Cut(plain, "\n## "); strings.Count(plain, "\n\n## ") != strings.Count(plain, "\n## ") || !strings.HasPrefix(rest, "How to talk") {
		t.Errorf("a heading without an empty line above it:\n%s", plain)
	}
	for _, c := range []struct {
		change    func(*config.Config)
		out, in   string // what goes from the text, and what comes
		untouched bool
	}{
		{change: func(c *config.Config) { c.Instructions.Name = "Ada" }, in: "\n## About me\n\n- My name is Ada.\n\n## How to talk"},
		{change: func(c *config.Config) { c.Instructions.Timezone = "Europe/Paris" }, in: "\n## About me\n\n- My timezone is Europe/Paris. "},
		{change: func(c *config.Config) { c.Instructions.Style = "Use <b> & \"short\" words." }, in: "leads to.\n- Use <b> & \"short\" words.\n\n## How to work"},
		{change: func(c *config.Config) { c.Guard.ForcePush = false }, out: "- Never force-push."},
		{change: func(c *config.Config) { c.Guard.Root = config.RootPkexec }, in: "Use `pkexec`, never `sudo`."},
		{change: func(c *config.Config) { c.Guard.Root = config.RootBlock }, out: "- Before you run anything as root", in: "- Never run anything as root."},
		{change: func(c *config.Config) {
			c.Models = config.Models{Hard: "none", Review: config.Reviewers{"none"}, Quick: "auto"}
		}, untouched: true},
		{change: func(c *config.Config) {
			c.Models = config.Models{Hard: "none", Review: config.Reviewers{"none"}, Quick: "none"}
		}, out: ModelsFile(config.Config{})},
		{change: func(c *config.Config) { c.Reviews.Start = config.StartAlways }, out: "offer me a review", in: "get a review by an agent that didn't write it. Don't ask me first.\n"},
		{change: func(c *config.Config) { // no reviewer
			c.Reviews.Start, c.Reviews.AlwaysIn, c.Models.Review = config.StartAlways, config.Names{"~/a"}, config.Reviewers{config.NoModel}
		}, untouched: true},
		{change: func(c *config.Config) { c.Reviews.AlwaysIn = config.Names{"~/a"} }, out: "change, offer me", in: "run `~/.local/bin/pf config get --project reviews.start` in"},
		{change: func(c *config.Config) { c.Reviews.AskIn, c.Profile = config.Names{"~/a"}, "work" }, in: "reviews.start --profile work` in"},
	} {
		cfg := config.Default()
		c.change(&cfg)
		got := show(cfg)
		if (got == plain) != c.untouched || strings.Contains(plain, c.in) != (c.in == "") || !strings.Contains(got, c.in) ||
			!strings.Contains(plain, c.out) || c.out != "" && strings.Contains(got, c.out) {
			t.Errorf("out %q, in %q:\n%s", c.out, c.in, got)
		}
	}
	// The user's own rules go last, whatever their line ends.
	write(t, dir+"/.config/pathfinder/AGENTS.md", "\ufeff# Mine\r\n\r\n- Use tabs.\r\n\r\n")
	if got := show(config.Default()); !strings.HasSuffix(got, "it asked you to.\n\n# Mine\n\n- Use tabs.\n<!-- pathfinder:end -->") {
		t.Error(got)
	}
	write(t, dir+"/.config/pathfinder/AGENTS.md", " \n\n    <!-- pathfinder:end -->\n")
	if got := show(config.Default()); !strings.HasSuffix(got, "\n\n    <!-- pathfinder:end -->\n<!-- pathfinder:end -->") {
		t.Error(got)
	} else if _, _, err := span(got); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"a\n<!-- pathfinder:end -->\n", "caf\xe9"} {
		write(t, dir+"/.config/pathfinder/AGENTS.md", bad)
		if text, err := Instructions(dir, config.Default()); err == nil || text != "" {
			t.Errorf("%q: %v\n%s", bad, err, text)
		}
	}
	// Such a mistake keeps the block out, and nothing else.
	j := apply(t, dir, full, "")
	if j.has(t, "skipped: pf cannot use your rules"); j.Changes != parts(full)-2 || !j.Skipped {
		t.Error(j.Text)
	}
}

func TestBlockIsExact(t *testing.T) {
	everyCase(t)
	want, _ := Instructions(home(t, nil), full)
	for _, before := range []string{"", "\n", "\n\n\n", "# Mine", "# Mine\n", "# Mine\n\n", "a\r\nb\r\n", "a\r\nb", "\ufeff# Mine\n", "a\r\nb\nc\n"} {
		dir := home(t, map[string]string{claudeRules: before})
		file := dir + "/" + claudeRules
		for way, back := range map[string]func(*testing.T, string) *Job{"undo": undo, "uninstall": uninstall} {
			apply(t, dir, full, "")
			now := text(file)
			if !strings.HasPrefix(now, before) || strings.Count(unixLines(now), want) != 1 {
				t.Errorf("%q became %q", before, now)
			}
			if before != "" && !strings.Contains(unixLines(now), "\n\n<!-- pathfinder:begin") {
				t.Errorf("%q: no empty line above the block: %q", before, now)
			}
			if strings.Contains(before, "\r\n") && strings.Count(now, "\n")-strings.Count(now, "\r\n") != strings.Count(before, "\n")-strings.Count(before, "\r\n") {
				t.Errorf("%q got other line ends: %q", before, now)
			}
			if j := apply(t, dir, full, ""); j.Changes != 0 {
				t.Errorf("%q, again:\n%s", before, j.Text)
			}
			if back(t, dir); text(file) != before {
				t.Errorf("%q, %s: came back as %q", before, way, text(file))
			}
			if _, err := os.Stat(file); err != nil {
				t.Error(err)
			}
			if _, err := os.Stat(dir + "/.codex"); err == nil {
				t.Errorf("%s: the folder that pf made stayed", way)
			}
		}
	}
}

// TestBlockAmongYourText: the user edits the file around the block.
func TestBlockAmongYourText(t *testing.T) {
	everyCase(t)
	for _, c := range []struct{ before, above, below, want string }{
		{"# Mine\n", "", "\n# Later\n", "# Mine\n\n# Later\n"},
		{"# Mine\n", "# First\n", "", "# First\n# Mine\n"},
		{"# Mine\n\n", "# First\n", "", "# First\n# Mine\n\n"},
		{"# Mine\n", "", "# Later\n", "# Mine\n\n# Later\n"},
		{"", "", "# Later\n", "# Later\n"},
		{"", "# First\n\n", "\n# Later\n", "# First\n\n# Later\n"},
		{"a", "", "\nb\n", "a\n\nb\n"},
		{"a\r\n", "", "\r\nb\r\n", "a\r\n\r\nb\r\n"},
	} {
		for _, back := range []func(*testing.T, string) *Job{undo, uninstall} {
			dir := home(t, nil)
			if c.before != "" {
				write(t, dir+"/"+claudeRules, c.before)
			}
			apply(t, dir, full, "")
			write(t, dir+"/"+claudeRules, c.above+text(dir+"/"+claudeRules)+c.below)
			// A new setting changes the block where it is.
			named := full
			named.Instructions.Name = "Ada"
			if j := apply(t, dir, named, ""); j.Changes != 2 || !strings.HasSuffix(text(dir+"/"+claudeRules), c.below) ||
				!strings.HasPrefix(text(dir+"/"+claudeRules), c.above+c.before) {
				t.Errorf("%+v:\n%s\n%s", c, j.Text, text(dir+"/"+claudeRules))
			}
			apply(t, dir, full, "")
			back(t, dir)
			if uninstall(t, dir); text(dir+"/"+claudeRules) != c.want {
				t.Errorf("%+v: got %q", c, text(dir+"/"+claudeRules))
			}
		}
	}
}

// TestOurFileGoes: pf made the file, and only empty lines came to it. A file that the user moved is
// theirs, so that one stays, with nothing in it.
func TestOurFileGoes(t *testing.T) {
	dir := home(t, nil)
	apply(t, dir, full, "")
	write(t, dir+"/"+claudeRules, "\n"+text(dir+"/"+claudeRules)+"\n\n")
	os.Mkdir(dir+"/dotfiles", 0o755)
	os.Rename(dir+"/"+codexRules, dir+"/dotfiles/AGENTS.md")
	os.Symlink("../dotfiles/AGENTS.md", dir+"/"+codexRules)
	uninstall(t, dir).has(t, "Claude Code: ~/.claude/CLAUDE.md (pf made", "Codex: ~/.codex/AGENTS.md (the real")
	if _, err := os.Lstat(dir + "/" + claudeRules); err == nil {
		t.Error("the file that pf made stayed")
	}
	if data, err := os.ReadFile(dir + "/dotfiles/AGENTS.md"); err != nil || len(data) != 0 {
		t.Errorf("%v %q", err, data)
	}
}

// TestYourBlockStays: the user changed the block, took it out, or broke its lines.
func TestYourBlockStays(t *testing.T) {
	dir := home(t, map[string]string{claudeRules: "# Mine\n"})
	file := dir + "/" + claudeRules
	apply(t, dir, full, "")
	ours := text(file)
	changed := strings.Replace(ours, "- Have an opinion.", "- Have none.", 1)
	named := full
	named.Instructions.Name = "Ada"
	for _, c := range []struct {
		text  string
		state State
	}{{changed, Changed}, {"# Mine\n", Gone}} {
		write(t, file, c.text)
		if j := apply(t, dir, named, ""); text(file) != c.text {
			t.Errorf("pf changed it:\n%s", text(file))
		} else {
			j.has(t, "instructions   "+string(c.state), "--overwrite claude/instructions")
		}
		j := apply(t, dir, full, "claude/instructions")
		if j.Changes != 1 || strings.Contains(j.Text, "guard") || strings.Contains(j.Text, "Codex") || text(file) != ours {
			t.Errorf("overwrite:\n%s\n%s", j.Text, text(file))
		}
		if undo(t, dir); text(file) != c.text {
			t.Errorf("undone:\n%s", text(file))
		}
		apply(t, dir, full, "claude/instructions")
	}
	for _, broken := range []string{
		strings.Replace(ours, "<!-- pathfinder:end -->", "", 1),
		strings.Replace(ours, "<!-- pathfinder:begin", "<!-- pathfinder:end", 1),
		ours + ours,
		strings.Replace(ours, "end -->", "end --> Keep this. <!-- mine -->", 1),
		"<!-- pathfinder:begin\n# Keep\n<!-- pathfinder:end -->\n",
		ours + "<!-- pathfinder:begin\n",
		ours + "caf\xe9\n",
	} {
		write(t, file, broken)
		if j := apply(t, dir, full, "claude/instructions"); text(file) != broken || !j.Skipped {
			t.Errorf("overwrite of a broken file:\n%s", j.Text)
		}
		for _, build := range []func() (*Job, error){
			func() (*Job, error) { return Plan(dir, full, "") },
			func() (*Job, error) { return Remove(dir) },
			func() (*Job, error) { return Undo(dir) },
		} {
			if j, err := build(); err != nil || !j.Skipped || !strings.Contains(j.Text, "CLAUDE.md\n  skipped: it") {
				t.Errorf("%v\n%s", err, j.Text)
			}
		}
	}
	// A changed block stays after an uninstall, and calls nothing.
	write(t, file, changed)
	if j := uninstall(t, dir); text(file) != changed || len(j.Left()) != 0 {
		t.Errorf("left %v\n%s", j.Left(), text(file))
	}
}

// TestSharedRules: two harnesses can read one file. It gets one block, and that stays for as long as
// one of them needs it.
func TestSharedRules(t *testing.T) {
	const theirs = "# Mine\n"
	shared := func() (string, string) {
		dir := home(t, map[string]string{"dotfiles/AGENTS.md": theirs, ".claude/x": "", ".codex/x": ""})
		os.Symlink("../dotfiles/AGENTS.md", dir+"/"+claudeRules)
		os.Symlink("../dotfiles/AGENTS.md", dir+"/"+codexRules)
		return dir, dir + "/dotfiles/AGENTS.md"
	}
	blocks := func(file string) int { return strings.Count(text(file), "pathfinder:begin") }
	one := func(name string) config.Config {
		cfg := full
		cfg.Harnesses = config.Names{name}
		return cfg
	}
	for _, back := range []func(*testing.T, string) *Job{undo, uninstall} {
		dir, file := shared()
		j := apply(t, dir, full, "")
		if j.has(t, "CLAUDE.md (the real file is ~/dotfiles/AGENTS.md)\n  instructions   add", string(Shared)); blocks(file) != 1 {
			t.Error(text(file))
		}
		if back(t, dir); text(file) != theirs {
			t.Errorf("got %q", text(file))
		}
	}
	for _, first := range []string{"claude", "codex"} {
		dir, file := shared()
		other := map[string]string{"claude": "codex", "codex": "claude"}[first]
		apply(t, dir, one(first), "")
		for _, cfg := range []config.Config{full, one(other), one(first), full} {
			if j := apply(t, dir, cfg, ""); blocks(file) != 1 || strings.Contains(j.Text, "instructions   take out") {
				t.Errorf("%v after %s:\n%s", cfg.Harnesses, first, j.Text)
			}
		}
		write(t, file, strings.Replace(text(file), "Have an opinion", "Have none", 1))
		if j := apply(t, dir, full, other+"/instructions"); j.Changes != 1 || !strings.Contains(text(file), "Have an opinion") {
			t.Errorf("overwrite:\n%s", j.Text)
		}
		// The file stays as it is when pf has to skip it.
		now := text(file)
		write(t, dir+"/.config/pathfinder/AGENTS.md", "<!-- pathfinder:end -->")
		if j := apply(t, dir, one(other), ""); text(file) != now || !j.Skipped {
			t.Errorf("no text:\n%s", j.Text)
		}
		os.Remove(dir + "/.config/pathfinder/AGENTS.md")
		write(t, file, now+"<!-- pathfinder:end -->\n")
		if j := apply(t, dir, full, ""); strings.Count(j.Text, "skipped: its lines") != 2 {
			t.Errorf("a broken file:\n%s", j.Text)
		}
		write(t, file, now)
		off := full
		off.Instructions.Enabled = false
		if j := apply(t, dir, off, ""); j.Changes != 1 || text(file) != theirs {
			t.Errorf("off after %s:\n%s\n%q", first, j.Text, text(file))
		}
		uninstall(t, dir)
		if text(file) != theirs {
			t.Errorf("got %q", text(file))
		}
	}
	// A block that the user took out is not there for the other harness either.
	dir, file := shared()
	apply(t, dir, full, "")
	write(t, file, theirs)
	if j := apply(t, dir, full, ""); strings.Count(j.Text, "instructions   "+string(Gone)) != 2 {
		t.Error(j.Text)
	}
	// Claude Code moves to another file, and then Codex goes from the settings.
	dir, file = shared()
	apply(t, dir, full, "")
	apply(t, dir, one("codex"), "")
	os.Remove(dir + "/" + claudeRules)
	os.Symlink("../dotfiles/new.md", dir+"/"+claudeRules)
	write(t, dir+"/dotfiles/new.md", "# New\n")
	if j := apply(t, dir, one("claude"), ""); text(file) != theirs || blocks(dir+"/dotfiles/new.md") != 1 {
		t.Errorf("%s\n%s", j.Text, text(file))
	}
	// Claude Code has another folder now. What it has in the first one stays.
	dir = home(t, nil)
	apply(t, dir, full, "")
	t.Setenv("CLAUDE_CONFIG_DIR", dir+"/other")
	apply(t, dir, one("claude"), "")
	if blocks(dir+"/"+claudeRules) != 1 || blocks(dir+"/other/CLAUDE.md") != 1 || blocks(dir+"/"+codexRules) != 0 {
		t.Error(tree(t, dir))
	}
	// The file with the user's own rules cannot hold the block that has a copy of them.
	dir, file = shared()
	os.MkdirAll(dir+"/.config/pathfinder", 0o755)
	os.Symlink("../../dotfiles/AGENTS.md", dir+"/.config/pathfinder/AGENTS.md")
	if j := apply(t, dir, full, ""); strings.Count(j.Text, "skipped: pf copies this file") != 2 || text(file) != theirs || !j.Skipped {
		t.Errorf("%s\n%s", j.Text, text(file))
	}
	// The user makes one a link to the other, after pf wrote both.
	for _, again := range []bool{true, false} {
		for from, to := range map[string]string{codexRules: claudeRules, claudeRules: codexRules} {
			dir := home(t, map[string]string{claudeRules: theirs, codexRules: theirs})
			apply(t, dir, full, "")
			os.Remove(dir + "/" + from)
			os.Symlink("../"+to, dir+"/"+from)
			if again {
				if j := apply(t, dir, full, ""); j.Changes != 0 || blocks(dir+"/"+to) != 1 {
					t.Errorf("linked %s:\n%s", from, j.Text)
				}
			}
			if j := uninstall(t, dir); strings.Contains(j.Text, "Codex: ~/.claude") || strings.Contains(j.Text, "Claude Code: ~/.codex") {
				t.Errorf("linked %s:\n%s", from, j.Text)
			}
			if text(dir+"/"+to) != theirs {
				t.Errorf("linked %s, again %v: got %q", from, again, text(dir+"/"+to))
			}
			if left, _ := os.ReadDir(state(dir, "")); len(left) != 0 {
				t.Errorf("left %v", left)
			}
		}
	}
}

// TestRulesLinkMoves: a link led to a file of its own, and then to the file of the other harness.
func TestRulesLinkMoves(t *testing.T) {
	dir := home(t, map[string]string{claudeRules: "# Mine\n", "dotfiles/AGENTS.md": "# Old\n", ".codex/x": ""})
	os.Symlink("../dotfiles/AGENTS.md", dir+"/"+codexRules)
	apply(t, dir, full, "")
	os.Remove(dir + "/" + codexRules)
	os.Symlink("../.claude/CLAUDE.md", dir+"/"+codexRules)
	apply(t, dir, full, "")
	uninstall(t, dir)
	if text(dir+"/dotfiles/AGENTS.md") != "# Old\n" || text(dir+"/"+claudeRules) != "# Mine\n" {
		t.Errorf("got %q and %q", text(dir+"/dotfiles/AGENTS.md"), text(dir+"/"+claudeRules))
	}
}

// TestBlockFromElsewhere: a dotfiles repo can bring the block from another machine.
func TestBlockFromElsewhere(t *testing.T) {
	ours, _ := Instructions(home(t, nil), full)
	dir := home(t, map[string]string{claudeRules: "# Mine\n\n" + ours + "\n"})
	if j := apply(t, dir, full, "claude/stop"); strings.Contains(j.Text, "CLAUDE.md") {
		t.Error(j.Text)
	}
	apply(t, dir, full, "").has(t, "No change:\n  Claude Code: ~/.claude/CLAUDE.md\n")
	if uninstall(t, dir); text(dir+"/"+claudeRules) != "# Mine\n" {
		t.Errorf("got %q", text(dir+"/"+claudeRules))
	}
	write(t, dir+"/"+claudeRules, ours+"\n") // and pf has no notes
	if uninstall(t, dir); text(dir+"/"+claudeRules) != "" {
		t.Errorf("got %q", text(dir+"/"+claudeRules))
	}
	if _, err := os.Stat(dir + "/" + claudeRules); err != nil {
		t.Error(err)
	}
}

// TestDeletedRulesStayOut: the block was all that the file had, and the user deleted it.
func TestDeletedRulesStayOut(t *testing.T) {
	dir := home(t, nil)
	apply(t, dir, full, "")
	after := tree(t, dir)
	os.Remove(dir + "/" + claudeRules)
	for range 2 {
		j := apply(t, dir, full, "")
		if j.has(t, "CLAUDE.md\n  instructions   "+string(Gone)); j.Changes != 0 {
			t.Error(j.Text)
		}
	}
	apply(t, dir, full, "claude/instructions")
	same(t, "overwrite", tree(t, dir), after)
	os.RemoveAll(dir + "/.claude") // Claude Code starts anew
	apply(t, dir, full, "")
	same(t, "a new folder", tree(t, dir), after)
	os.Remove(dir + "/" + claudeRules)
	apply(t, dir, full, "")
	uninstall(t, dir)
	same(t, "out", tree(t, dir), map[string]string{"": "folder"})
}

func TestInstructionsOff(t *testing.T) {
	dir := home(t, map[string]string{".claude/x": "", ".codex/x": ""})
	before := tree(t, dir)
	apply(t, dir, config.Default(), "")
	write(t, dir+"/.codex/AGENTS.override.md", "x\n")
	after := tree(t, dir)
	noText := full
	noText.Harnesses, noText.Instructions.Enabled = config.Names{config.Auto}, false
	j := apply(t, dir, noText, "")
	if j.has(t, "CLAUDE.md (not in your settings any more) (pf made this file and deletes it)"); j.Changes != 2 {
		t.Error(j.Text)
	}
	undo(t, dir)
	same(t, "undone", tree(t, dir), after)
	apply(t, dir, config.Default(), "").has(t, "note: Codex reads AGENTS.override.md in place of this file")
	os.Remove(dir + "/.codex/AGENTS.override.md")
	uninstall(t, dir)
	same(t, "out", tree(t, dir), before)

	// The hooks made the folder, and the instructions came later.
	dir = home(t, nil)
	off := full
	off.Instructions.Enabled = false
	apply(t, dir, off, "")
	apply(t, dir, full, "")
	uninstall(t, dir)
	same(t, "out", tree(t, dir), map[string]string{"": "folder"})
}
