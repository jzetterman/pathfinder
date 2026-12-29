package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/setup"
)

// install takes the choices from the options, or from a person in the wizard. It shows them in the plan
// of an apply, and after one yes it saves the settings and applies them.
func (c cli) install(args []string) error {
	run := request{command: setup.Apply, saves: true}
	if open, err := setup.Cut(c.home); err != nil || open != "" {
		if err == nil {
			err = errors.New(setup.Ways(open))
		}
		return err
	}
	before, err := config.Load(c.home)
	if err != nil {
		return err
	}
	chosen, err := installOptions(args, before.Skills.Enabled, &run)
	if err != nil {
		return err
	}
	if run.file, run.target, _, err = edit.Read(config.Path(c.home)); err != nil {
		return err
	}
	wizard := len(args) == 0 && c.terminal
	if wizard {
		if err := setup.Ready(c.home); err != nil { // before a person answers all the questions
			return err
		}
	}
	start := newAnswers(c.home, before)
	a := *start
	for {
		if wizard {
			if err := c.ask(&a, before); errors.Is(err, errQuit) {
				fmt.Fprintln(c.out, "Nothing changed.")
				return nil
			} else if err != nil {
				return err
			}
			chosen = config.Diff(before, a.settings(before, start))
		}
		all, err := setAll(run.file, chosen)
		if err != nil {
			return err
		}
		after, err := config.Parse(all)
		if err != nil {
			return err
		}
		// Save only what changes in the end. The plan shows the same list.
		if run.settings, err = setAll(run.file, config.Diff(before, after)); err != nil {
			return err
		}
		run.back = wizard
		if err := c.do(run); !errors.Is(err, errBack) {
			return err
		}
	}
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
	flags.Func("harness", "", func(names string) error { set("harnesses", names); return nil })
	flags.Func("skill", "", skills("on"))
	flags.Func("no-skill", "", skills("off"))
	flags.Func("guard", "", pairs("guard.", true))
	flags.Func("model", "", pairs("models.", false))
	flags.Func("set", "", pairs("", false))
	if err := flags.Parse(args); err != nil {
		return nil, fmt.Errorf("%w\n\n%s", err, usage)
	}
	if flags.NArg() > 0 {
		return nil, fmt.Errorf("I do not know %q\n\n%s", flags.Arg(0), usage)
	}
	return chosen, nil
}

// asOptions gives the command that makes these choices on a machine without settings.
func asOptions(cfg config.Config) string {
	var on, off, guard, rest []string
	for _, s := range config.Diff(config.Default(), cfg) {
		area, name, _ := strings.Cut(s.Key, ".")
		switch {
		case s.Key == "harnesses":
			rest = append(rest, "--harness", quote(s.Value))
		case area == "skills" && name != "enabled" && s.Value == "on":
			on = append(on, name)
		case area == "skills" && name != "enabled":
			off = append(off, name)
		case area == "guard" && !strings.Contains(s.Value, ","):
			guard = append(guard, name+"="+s.Value)
		case area == "models":
			rest = append(rest, "--model", quote(name+"="+s.Value))
		default:
			rest = append(rest, "--set", quote(s.Key+"="+s.Value))
		}
	}
	words := []string{"pf install"}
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
	if cfg, err := config.Parse(run.settings); run.back && err == nil {
		fmt.Fprintf(c.out, "To set up another machine like this one:\n  %s\n", asOptions(cfg))
	}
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

// settingsPlan shows what a run saves in the settings file.
func settingsPlan(run request, cfg config.Config) string {
	var b strings.Builder
	before, _ := config.Parse(run.file)
	if changes := config.Diff(before, cfg); len(changes) > 0 {
		b.WriteString("Settings: ~/.config/pathfinder/config.toml")
		if run.file == "" {
			b.WriteString(" (new file)")
		}
		b.WriteString("\n")
		for _, s := range changes {
			fmt.Fprintf(&b, "  %s = %s\n", s.Key, s.Value)
		}
		b.WriteString("\n")
	}
	return b.String()
}
