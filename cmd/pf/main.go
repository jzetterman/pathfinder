// Command pf sets up coding agents. So far it adds its hooks, instructions and skills, takes them back, runs the
// hooks, picks the models for delegated work, and changes the settings.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/hook"
	"github.com/jzetterman/pathfinder/internal/models"
	"github.com/jzetterman/pathfinder/internal/release"
	"github.com/jzetterman/pathfinder/internal/setup"
)

const usage = `usage: pf COMMAND

  install                choose what pf sets up, see the plan, and do it. Without options it asks. To choose without questions:
      --harness LIST     antigravity,claude,codex,grok,hermes,pi; auto is each one that pf finds
      --skill LIST       turn these on; all is every skill
      --no-skill LIST    turn these off
      --t3               also for Antigravity in T3 Code, which gives it a folder of its own; --no-t3 takes that out
      --guard NAME=VALUE such as root=pkexec,signing=on
      --model JOB=MODEL  such as review="codex/sol high"
      --name NAME        yours, for agents to read; also --timezone and --style, which is how they should write
      --set KEY=VALUE    any other setting; see pf config get
  configure [PART]       change one part of that: harnesses, skills, guard, instructions, models or t3. Without a part,
                         it asks for one. It also takes the options of install
  apply                  add pf's hooks, instructions and skills to each harness
      --overwrite PART   only put back a part that you changed, such as claude/stop
  rollback               undo the last apply
      --forget           give up on a file that it cannot change
  uninstall              take out all that pf added
  upgrade                get the newest release of pf, and apply it. pf rollback brings the old one back
      --check            only say whether there is one
  models                 pick the newest models again, and show them
  instructions           show the text that pf adds to what your agents read
  config get [KEY]       show one setting, or all of them
  config set KEY VALUE   change one setting; a list takes commas
  version                show which pf this is
  hook NAME              what the harnesses call; not for people

install, configure, apply, rollback, uninstall and upgrade show their plan and ask first. They also take:
  --dry-run              only show the plan
  --yes                  do not ask
`

// configure is the command that changes one part of the settings.
const configure = "configure"

var lockLimit = 5 * time.Second

// version is that of the release. bin/release fills it in, since Go itself ignores a v2 tag on a module path
// without /v2.
var version string

// versionText tells which pf this is: the release, or the commit of a build from source.
func versionText() string {
	if version != "" {
		return "pf " + version
	}
	commit := "an unknown commit"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				commit = s.Value[:min(12, len(s.Value))]
			}
		}
	}
	return "pf (built from source at " + commit + ")"
}

func main() {
	args := os.Args[1:]
	if len(args) > 1 && args[0] == "hook" {
		result := hook.Run(args[1], args[2:], os.Stdin)
		io.WriteString(os.Stdout, result.Stdout)
		if result.Stderr != "" {
			fmt.Fprintln(os.Stderr, result.Stderr)
		}
		os.Exit(result.Exit)
	}
	home, err := os.UserHomeDir()
	if err == nil {
		in := os.Stdin
		if len(args) > 0 && args[0] == "install" && !term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
			if tty, err := os.Open("/dev/tty"); err == nil { // in "curl ... | sh", the script is on standard input
				in = tty
			}
		}
		c := cli{home, in, os.Stdout, os.Stderr, term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))}
		if err = c.handOver(args); err == nil {
			err = c.run(args)
		}
	}
	if err != nil {
		if err != errToldAlready {
			fmt.Fprintln(os.Stderr, "pf: "+err.Error())
		}
		os.Exit(1) // never 2: a harness reads that as "deny"
	}
}

// cli runs the commands for people.
type cli struct {
	home     string
	in       io.Reader
	out, log io.Writer
	terminal bool // a person can answer
}

func (c cli) run(args []string) error {
	command := strings.Join(args[:min(1, len(args))], "")
	changes := slices.Contains([]string{"install", configure, setup.Apply, setup.Rollback, setup.Uninstall}, command)
	if open, _ := setup.Cut(c.home); open != "" && !changes {
		fmt.Fprintln(c.log, "pf: "+setup.Ways(open)+".")
	}
	switch {
	case command == "help" || command == "-h" || command == "--help":
		fmt.Fprint(c.out, usage)
		return nil
	case command == "version" || command == "--version":
		fmt.Fprintln(c.out, versionText())
		return nil
	case command == "upgrade":
		return c.upgrade(args[1:])
	case command == "install" || command == configure:
		return c.install(command, args[1:])
	case changes:
		return c.change(command, args[1:])
	case command == "models" && len(args) == 1:
		unlock, err := edit.Lock(c.home, lockLimit)
		if err != nil {
			return err
		}
		defer unlock()
		report, err := c.models()
		if err != nil {
			return err
		}
		fmt.Fprint(c.out, report)
		return nil
	case command == "instructions" && len(args) == 1:
		cfg, broken := config.Load(c.home)
		text, err := setup.Instructions(c.home, cfg)
		if err != nil {
			return err
		}
		fmt.Fprintln(c.out, text)
		if !cfg.Instructions.Enabled {
			fmt.Fprintln(c.log, "pf: this text is turned off. To add it: pf config set instructions.enabled on, and then pf apply.")
		}
		return broken
	case command == "config" && len(args) > 1 && args[1] == "get" && len(args) < 4:
		cfg, broken := config.Load(c.home) // still the settings that the hooks use
		if len(args) == 2 {
			fmt.Fprint(c.out, cfg)
			return broken
		}
		text, err := cfg.Get(args[2])
		fmt.Fprint(c.out, text)
		return errors.Join(err, broken)
	case command == "config" && len(args) == 4 && args[1] == "set":
		return c.set(args[2], args[3])
	}
	return errors.New("I do not know that command\n\n" + usage)
}

func (c cli) set(key, value string) error {
	unlock, err := edit.Lock(c.home, lockLimit)
	if err != nil {
		return err
	}
	defer unlock()
	text, target, _, err := edit.Read(config.Path(c.home))
	if err != nil {
		return err
	}
	before := c.instructions()
	if text, err = config.Set(text, key, value); err != nil {
		return err
	}
	if err := edit.Write(target, text); err != nil {
		return err
	}
	switch {
	case !setup.Applied(c.home):
	case strings.HasPrefix(key, "skills."):
		fmt.Fprintln(c.out, "Run `pf apply` to add skills, or take them out, by this setting.")
	case key == "harnesses":
		fmt.Fprintln(c.out, "Run `pf apply` to set up these harnesses, and to clean up the others.")
	case c.instructions() != before:
		fmt.Fprintln(c.out, "The text that your agents read changes with this. Run `pf apply` to update it.")
	}
	mine := strings.HasPrefix(key, "models.")
	if mine || (key == "guard.banned-models" || key == "harnesses") && models.Picked(c.home) {
		report, err := c.models()
		if err != nil {
			return fmt.Errorf("the setting is saved, but pf did not pick the models: %w", err)
		}
		if mine || report.Changed {
			fmt.Fprint(c.out, report.Lines())
		}
	}
	return nil
}

// instructions gives the text that agents should read by the settings, or "" for none.
func (c cli) instructions() string {
	cfg, _ := config.Load(c.home)
	text, err := setup.Instructions(c.home, cfg)
	if err != nil || !cfg.Instructions.Enabled {
		return ""
	}
	return text
}

// models picks the models. The caller holds the lock. Half the settings could move a job to
// another account, so a mistake in them stops it.
func (c cli) models() (*models.Report, error) {
	cfg, err := config.Load(c.home)
	if err != nil {
		return nil, err
	}
	return models.Update(c.home, cfg)
}

// change reads the options of apply, rollback or uninstall, and does it.
func (c cli) change(command string, args []string) error {
	run := request{command: command}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&run.preview, "dry-run", false, "")
	flags.BoolVar(&run.yes, "yes", false, "")
	switch command {
	case setup.Apply:
		flags.StringVar(&run.only, "overwrite", "", "")
		flags.BoolVar(&run.program, "program", false, "") // for `pf upgrade`; not in the usage
	case setup.Rollback:
		flags.BoolVar(&run.forget, "forget", false, "")
	}
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return errors.New("I do not know those options\n\n" + usage)
	}
	if run.only != "" && run.program {
		return errors.New("--overwrite and --program do not go together")
	}
	if run.only != "" && !slices.Contains(setup.Parts(), run.only) {
		return fmt.Errorf("there is no part %q. The parts are: %s", run.only, strings.Join(setup.Parts(), ", "))
	}
	return c.do(run)
}

// request is one run of a command that changes files.
type request struct {
	command              string
	preview, yes, forget bool
	only                 string // the one part to put back
	program              bool   // this pf also takes the place of the one that is there

	// For an install: the text of the settings file before, and the text to save.
	saves          bool
	target         string // the real file, behind any link
	file, settings string
	back           bool   // a person can go back to the wizard
	again          string // the command that makes the same choices
}

var errBack = errors.New("the user wants to go back")

// do shows what a run would change, asks, and does it.
func (c cli) do(run request) error {
	command, only, forget := run.command, run.only, run.forget
	open, err := setup.Cut(c.home)
	if err != nil {
		return err
	}
	if open != "" && (only != "" || run.saves || run.program || command != open && command != setup.Rollback) {
		return errors.New(setup.Ways(open))
	}
	build := func() (*setup.Job, error) {
		switch {
		case command == setup.Rollback:
			return setup.Undo(c.home)
		case open != "":
			return setup.Resume(c.home)
		case command == setup.Uninstall:
			return setup.Remove(c.home)
		}
		cfg, err := config.Load(c.home)
		if run.saves {
			cfg, err = config.Parse(run.settings)
		}
		if err != nil {
			return nil, err // a plan from half the settings would mislead
		}
		plan := func() (*setup.Job, error) { return setup.Plan(c.home, cfg, only) }
		if !run.program {
			return plan()
		}
		if !setup.Applied(c.home) { // a person who did not want the setup gets only the program
			plan = func() (*setup.Job, error) { return setup.Nothing(c.home) }
		}
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		if have, err := setup.Version(c.home); err != nil {
			return nil, err
		} else if release.Newer(have, version) { // two upgrades at the same time
			return nil, fmt.Errorf("pf %s is there by now, and it is newer than %s", have, version)
		}
		job, err := plan()
		if err == nil {
			err = job.Upgrade(self)
		}
		return job, err
	}
	if run.program {
		if err := setup.Ready(c.home); err != nil {
			return err
		}
	}
	job, err := build()
	if err != nil {
		return err
	}
	if job == nil {
		fmt.Fprintln(c.out, "There is no run to undo.")
		return nil
	}
	switch {
	case open == command:
		fmt.Fprintf(c.out, "The last %s is not finished. This finishes it:\n\n", open)
	case open != "":
		fmt.Fprintf(c.out, "The last %s is not finished. This undoes it:\n\n", open)
	case command == setup.Rollback:
		fmt.Fprint(c.out, "This undoes the last run:\n\n")
	}
	empty := job.Text+job.Unchanged == ""
	if empty && only != "" {
		return fmt.Errorf("by your settings, pf does not add %s", only)
	}
	if empty && command == setup.Apply && open == "" {
		fmt.Fprintln(c.out, "No harness to set up. Choose with `pf config set harnesses antigravity,claude,codex,grok,hermes,pi`, or auto for each one it finds.")
	}
	fmt.Fprint(c.out, job.Text)
	var picks *models.Report // for an install
	if run.saves {
		cfg, _ := config.Parse(run.settings) // the plan is made of it
		picks = models.Preview(c.home, cfg)
		fmt.Fprintf(c.out, "%sModels for work that an agent hands to another agent:\n\n%s\n", settingsPlan(run, cfg), picks.Lines())
	}
	switch {
	case job.Clears && job.Skipped:
		fmt.Fprint(c.out, "The record of the last run goes too. After that, there is no rollback.\n\n")
	case job.Clears:
		fmt.Fprint(c.out, "pf's own records go too, with their copies of your files. After that, there is no rollback.\n\n")
	}
	approvals := job.Approvals()
	approvalPlan := approvals.Plan()
	fmt.Fprint(c.out, approvalPlan+job.Unchanged)
	idle := job.Changes == 0 && open == "" && command != setup.Rollback && !job.Clears && !approvals.Waits() &&
		run.file == run.settings && (picks == nil || !picks.Stale && !picks.Changed)
	var ready, skipped error
	if job.Calls { // hooks that are there already call it too
		ready = setup.Ready(c.home)
	}
	if job.Skipped {
		skipped = errors.New("pf cannot change every file; see the reasons above")
	}
	switch {
	case run.preview:
		fmt.Fprintln(c.out, "This was a preview. Nothing changed.")
		return errors.Join(skipped, ready)
	case ready != nil:
		return fmt.Errorf("nothing changed. %w", ready)
	case idle:
		fmt.Fprintln(c.out, "There is nothing to do.")
		if run.saves { // an apply still saves the models that it finds
			c.command(run)
			return skipped
		}
	case !run.yes && !c.terminal:
		return errors.New("nothing changed. Without a terminal, pf needs --yes to go on")
	case !run.yes:
		question := "Go on? [y/N] "
		if run.back {
			question = "Go on? [y/N, or b to go back] "
		}
		fmt.Fprint(c.out, question)
		answer, _ := bufio.NewReader(c.in).ReadString('\n')
		answer = strings.ToLower(strings.TrimSpace(answer))
		if run.back && (answer == "b" || answer == "back") {
			return errBack
		}
		if answer != "y" && answer != "yes" {
			fmt.Fprintln(c.out, "Nothing changed.")
			return nil
		}
	}
	unlock, err := edit.Lock(c.home, lockLimit)
	if err != nil {
		return err
	}
	defer unlock()
	// Another pf or an app can have changed something since the plan.
	if now, err := setup.Cut(c.home); err != nil || now != open {
		return errors.Join(errors.New("another pf ran in the meantime, so nothing changed. Try again"), err)
	}
	if job.Calls {
		if err := setup.Ready(c.home); err != nil {
			return fmt.Errorf("nothing changed. %w", err)
		}
	}
	now, err := build()
	if err != nil {
		return err
	}
	if now == nil || !now.Same(job) {
		return errors.New("something changed since the plan, so pf did nothing. Try again")
	}
	if approvals = nil; !idle { // Codex can say something else by now, such as after an upgrade
		if approvals = now.Approvals(); approvals.Plan() != approvalPlan {
			return errors.New("something changed in Codex since the plan, so pf did nothing. Try again")
		}
	}
	if run.saves {
		cfg, _ := config.Parse(run.settings)
		if models.Preview(c.home, cfg).Lines() != picks.Lines() {
			return errors.New("a harness has other models since the plan, so pf did nothing. Try again")
		}
		// This goes last, since the checks above ask the harnesses, and that takes time.
		text, target, _, err := edit.Read(config.Path(c.home))
		if err != nil {
			return err
		}
		if text != run.file || target != run.target {
			return errors.New("your settings changed since the plan, so pf did nothing. Try again")
		}
		if run.settings != run.file {
			if err := edit.Write(target, run.settings); err != nil {
				return err
			}
		}
	}
	now.Forget = forget
	if err := now.Do(); err != nil {
		return err
	}
	if left := approvals.Settle(); left != "" {
		fmt.Fprintln(c.log, left)
	}
	if run.saves {
		if err := picks.Save(c.home); err != nil { // what the plan showed, also if a harness has a newer one by now
			fmt.Fprintf(c.log, "pf could not save the models: %v\nThen run `pf models`.\n", err)
		}
	} else if command == setup.Apply && (!now.Upgrades() || setup.Applied(c.home)) {
		if report, err := c.models(); err != nil {
			fmt.Fprintf(c.log, "pf could not pick the models: %v\nThen run `pf models`.\n", err)
		} else if report.Changed {
			fmt.Fprintf(c.out, "Models for work that an agent hands to another agent:\n\n%s\n", report.Lines())
		}
	}
	if now.GaveUp != nil {
		return fmt.Errorf("pf gave up on a file: %w", now.GaveUp)
	}
	switch {
	case job.Skipped && command == setup.Rollback && !forget:
		fmt.Fprintln(c.out, "pf keeps the record of what it skipped. Fix that and run `pf rollback` again, "+
			"or give up on it with `pf rollback --forget`.")
	case job.Skipped && !idle:
		fmt.Fprintln(c.out, "Done, except for what pf skipped.")
	case !idle:
		fmt.Fprintln(c.out, "Done.")
	}
	if run.back && job.Changes > 0 { // without changes, a rollback undoes an older run
		fmt.Fprintln(c.out, "To take this out of your harnesses again: pf rollback")
	}
	c.command(run)
	if now.More && !job.Skipped { // it was cut off, and had skipped a file before that
		return errors.New("a file that pf skipped earlier still has its hooks. Run `pf uninstall` again")
	}
	if command == setup.Uninstall && !job.Skipped {
		if left := now.Left(); len(left) > 0 {
			fmt.Fprintf(c.out, "Some hooks still call pf. Take them out before you delete the program:\n  %s\n",
				strings.Join(left, "\n  "))
		}
		fmt.Fprintf(c.out, "Your settings are still in %s, and the program in %s.\n", "~/.config/pathfinder", setup.Program)
	}
	return skipped
}
