package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/setup"
)

// install does "pf install", and "pf configure" too, which asks about one part. It takes the choices from the
// options, or from a person in the wizard. It shows them in the plan of an apply, and after one yes it saves the
// settings and applies them. With a profile, the choices go in its own file.
func (c cli) install(command, profile string, args []string) error {
	run := request{command: setup.Apply, saves: true, profile: profile}
	full := command
	if profile != "" {
		full += " --profile " + profile
	}
	part := ""
	if command == configure && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		part, args = args[0], args[1:]
		if !slices.Contains(partNames(), part) {
			return fmt.Errorf("there is no part %q. The parts are: %s", part, strings.Join(partNames(), ", "))
		}
		if len(args) > 0 {
			return errors.New("give a part to answer questions about it, or options to do without questions, not both")
		}
	}
	if open, err := setup.Cut(c.home); err != nil || open != "" {
		if err == nil {
			err = errors.New(setup.Ways(open))
		}
		return err
	}
	before, err := c.load(profile, nil)
	if err != nil {
		return err
	}
	chosen, err := installOptions(args, before.Skills.Enabled, &run)
	if err != nil {
		return err
	}
	file, err := c.saving(profile)
	if err != nil {
		return err
	}
	wizard := len(args) == 0 && c.terminal
	if command == configure && len(args) == 0 && !c.terminal {
		return errors.New("there is no terminal to ask in. Choose with options, such as `pf configure --model review=none --yes`")
	}
	if wizard && command != configure && !c.agents(before) && !setup.Applied(c.home) {
		fmt.Fprint(c.out, noAgent)
		return nil
	}
	if wizard {
		if err := setup.Ready(c.home); err != nil { // before a person answers all the questions
			return err
		}
	}
	start := newAnswers(c.home, before)
	start.one = profile != ""
	a := *start
	for {
		if wizard {
			ask := func() error { return c.ask(&a, before) }
			if command == configure {
				a.each = true
				ask = func() error { return c.askPart(&a, before, part) }
			}
			if err := ask(); errors.Is(err, errQuit) {
				fmt.Fprintln(c.out, "Nothing changed.")
				return nil
			} else if err != nil {
				return err
			}
			chosen = config.Diff(before, a.settings(before, start))
		}
		after, err := c.choose(&file, nil, before, chosen)
		if err != nil {
			return err
		}
		run.files = []saving{file}
		if run.back = wizard; wizard {
			run.again = asOptions(full, config.Default(), after)
			if command == configure {
				run.again = asOptions(full, before, after)
			}
		}
		if err := c.do(run); !errors.Is(err, errBack) {
			return err
		}
		part = "" // from here on the menu, to change another part too
	}
}

// choose puts the chosen settings in the file, and gives the settings after that. before are those from before it. unsaved
// has the other files of the run.
func (c cli) choose(file *saving, unsaved map[string]string, before config.Config, chosen []config.Setting) (after config.Config, err error) {
	all, err := setAll(file.before, chosen)
	if err != nil {
		return after, err
	}
	texts := map[string]string{file.path: all}
	maps.Copy(texts, unsaved)
	if after, err = c.load(file.profile, texts); err != nil {
		return after, err
	}
	// Save only what changes in the end. The plan shows the same list.
	file.after, err = setAll(file.before, config.Diff(before, after))
	return after, err
}

// setAll gives the text of a settings file with these settings changed, one after the other.
func setAll(text string, settings []config.Setting) (string, error) {
	for _, s := range settings {
		var err error
		if text, err = config.Set(text, s.Key, s.Value); err != nil {
			return "", err
		}
	}
	return text, nil
}

// installOptions reads the options as settings, in the order in which they came. So "--no-skill all
// --skill unslop" leaves one skill. enabled is the setting skills.enabled so far. While that is off,
// "--skill" turns on what it names and no other skill.
func installOptions(args []string, enabled bool, run *request) (chosen []config.Setting, err error) {
	set := func(key, value string) {
		if chosen = append(chosen, config.Setting{Key: key, Value: value}); key == "skills.enabled" {
			enabled = value != "off" && value != "false"
		}
	}
	skills := func(value string) func(string) error {
		return func(names string) error {
			if value == "on" && !enabled {
				for _, name := range config.SkillNames() {
					set("skills."+name, "off")
				}
			}
			for name := range strings.SplitSeq(names, ",") {
				switch {
				case name == "all":
					for _, name := range config.SkillNames() {
						set("skills."+name, value)
					}
				case !slices.Contains(config.SkillNames(), name):
					return fmt.Errorf("there is no skill %q. The skills are: all, %s", name, strings.Join(config.SkillNames(), ", "))
				default:
					set("skills."+name, value)
				}
				if name == "all" || value == "on" {
					set("skills.enabled", value)
				}
			}
			return nil
		}
	}
	pairs := func(prefix string, many bool) func(string) error {
		return func(text string) error {
			items := []string{text}
			if many {
				items = strings.Split(text, ",")
			}
			for _, item := range items {
				key, value, ok := strings.Cut(item, "=")
				if !ok {
					return fmt.Errorf("write it as NAME=VALUE, not %q", item)
				}
				set(prefix+key, value)
			}
			return nil
		}
	}
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&run.preview, "dry-run", false, "")
	flags.BoolVar(&run.yes, "yes", false, "")
	flags.BoolVar(&run.adopt, "existing", false, "")
	flags.Func("harness", "", func(names string) error { set("harnesses", names); return nil })
	flags.BoolFunc("t3", "", func(yes string) error { set(t3, yes); return nil })
	flags.BoolFunc("no-t3", "", func(yes string) error {
		no, err := strconv.ParseBool(yes)
		set(t3, strconv.FormatBool(!no))
		return err
	})
	flags.Func("skill", "", skills("on"))
	flags.Func("no-skill", "", skills("off"))
	flags.Func("guard", "", pairs("guard.", true))
	flags.Func("model", "", pairs("models.", false))
	flags.Func("set", "", pairs("", false))
	for _, about := range []string{"name", "timezone", "style"} {
		flags.Func(about, "", func(text string) error { set("instructions."+about, text); return nil })
	}
	if err := flags.Parse(args); err != nil {
		return nil, fmt.Errorf("%w%s", err, seeHelp)
	}
	if flags.NArg() > 0 {
		return nil, fmt.Errorf("I do not know %q%s", flags.Arg(0), seeHelp)
	}
	return chosen, nil
}

// asOptions gives the command that changes the settings from one to the other. For a configure that changes
// nothing, it gives "".
func asOptions(command string, from, to config.Config) string {
	words := []string{"pf " + command}
	var on, off, guard, rest []string
	changes := config.Diff(from, to)
	if len(changes) == 0 && strings.HasPrefix(command, configure) {
		return ""
	}
	for _, s := range changes {
		area, name, _ := strings.Cut(s.Key, ".")
		switch {
		case s.Key == "skills.enabled" && s.Value == "on": // before "--skill", which leaves out the others while this is off
			words = append(words, "--set", s.Key+"="+s.Value)
		case s.Key == t3 && s.Value == "on":
			rest = append(rest, "--t3")
		case s.Key == t3:
			rest = append(rest, "--no-t3")
		case s.Key == "harnesses":
			rest = append(rest, "--harness", quote(s.Value))
		case area == "skills" && name != "enabled" && s.Value == "on":
			on = append(on, name)
		case area == "skills" && name != "enabled":
			off = append(off, name)
		case area == "guard" && !strings.Contains(s.Value, ","):
			guard = append(guard, name+"="+s.Value)
		case area == "instructions" && name != "enabled":
			rest = append(rest, "--"+name, quote(s.Value))
		case area == "models":
			rest = append(rest, "--model", quote(name+"="+s.Value))
		default:
			rest = append(rest, "--set", quote(s.Key+"="+s.Value))
		}
	}
	if len(on) > 0 {
		words = append(words, "--skill", strings.Join(on, ","))
	}
	if len(off) > 0 {
		words = append(words, "--no-skill", strings.Join(off, ","))
	}
	if len(guard) > 0 {
		words = append(words, "--guard", quote(strings.Join(guard, ",")))
	}
	return strings.Join(append(append(words, rest...), "--yes"), " ")
}

// command shows how to make the choices of the wizard again.
func (c cli) command(run request) {
	switch {
	case strings.HasPrefix(run.again, "pf "+configure):
		fmt.Fprintf(c.out, "To make this change without questions:\n  %s\n", run.again)
	case run.again != "":
		fmt.Fprintf(c.out, "To change one part later: pf configure\nTo set up another machine like this one:\n  %s\n", script+strings.TrimPrefix(run.again, "pf install"))
	}
	fmt.Fprint(c.out, run.then)
}

// quote writes a word so that a shell takes it as it is.
func quote(word string) string {
	if word != "" && !strings.ContainsFunc(word, func(r rune) bool {
		return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@%_+=:,./-", r)
	}) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// settingsPlan shows what a run saves in the settings files.
func (c cli) settingsPlan(run request) string {
	var b strings.Builder
	for _, file := range run.files {
		texts := run.unsaved()
		after, _ := c.load(file.profile, texts)
		texts[file.path] = file.before
		before, _ := c.load(file.profile, texts)
		changes := config.Diff(before, after)
		if len(changes) == 0 {
			continue
		}
		b.WriteString("Settings: " + c.short(file.path))
		if file.before == "" {
			b.WriteString(" (new file)")
		}
		b.WriteString("\n")
		for _, s := range changes {
			fmt.Fprintf(&b, "  %s = %s\n", s.Key, cmp.Or(s.Value, "(empty)"))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// short writes a path with ~ for the home folder.
func (c cli) short(path string) string {
	if rest, ok := strings.CutPrefix(path, c.home+"/"); ok {
		return "~/" + rest
	}
	return path
}
