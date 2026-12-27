// Command pf sets up coding agents. So far it adds its hooks, takes them back, runs them,
// and changes the settings.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/hook"
	"github.com/jzetterman/pathfinder/internal/setup"
)

const usage = `usage: pf COMMAND

  apply                  add pf's hooks to each harness
      --overwrite PART   only put back a hook that you changed, such as claude/stop
  rollback               undo the last apply
  config get [KEY]       show one setting, or all of them
  config set KEY VALUE   change one setting; a list takes commas
  hook NAME              what the harnesses call; not for people

apply and rollback show their plan and ask first. They also take:
  --dry-run              only show the plan
  --yes                  do not ask
`

var lockLimit = 5 * time.Second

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
		c := cli{home, os.Stdin, os.Stdout, os.Stderr, term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))}
		err = c.run(args)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "pf: "+err.Error())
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
	if setup.Unfinished(c.home) && command != "apply" && command != "rollback" {
		fmt.Fprintln(c.log, "pf: the last run was cut off. "+setup.CutOff)
	}
	switch {
	case command == "help" || command == "-h" || command == "--help":
		fmt.Fprint(c.out, usage)
		return nil
	case command == "apply" || command == "rollback":
		return c.change(command, args[1:])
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
	path := config.Path(c.home)
	text, _, _, err := edit.Read(path)
	if err != nil {
		return err
	}
	if text, err = config.Set(text, key, value); err != nil {
		return err
	}
	return edit.Write(path, text)
}

// change shows what apply or rollback would do, asks, and does it.
func (c cli) change(command string, args []string) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	preview := flags.Bool("dry-run", false, "")
	yes := flags.Bool("yes", false, "")
	only := ""
	if command == "apply" {
		flags.StringVar(&only, "overwrite", "", "")
	}
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return errors.New("I do not know those options\n\n" + usage)
	}
	if only != "" && !slices.Contains(setup.Parts(), only) {
		return fmt.Errorf("there is no part %q. The parts are: %s", only, strings.Join(setup.Parts(), ", "))
	}
	cut := setup.Unfinished(c.home)
	if cut && only != "" {
		return errors.New("the last run was cut off. First choose: " + setup.CutOff)
	}
	build := func() (*setup.Job, error) {
		switch {
		case command == "rollback":
			return setup.Undo(c.home)
		case cut:
			return setup.Resume(c.home)
		}
		cfg, err := config.Load(c.home)
		if err != nil {
			return nil, err // a plan from half the settings would mislead
		}
		return setup.Plan(c.home, cfg, only)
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
	case cut && command == "apply":
		fmt.Fprint(c.out, "The last run was cut off. This puts its changes in:\n\n")
	case cut:
		fmt.Fprint(c.out, "The last run was cut off. This takes its changes back:\n\n")
	case command == "rollback":
		fmt.Fprint(c.out, "This undoes the last run:\n\n")
	}
	if job.Text == "" {
		fmt.Fprintln(c.out, "No harness to set up. Choose with `pf config set harnesses claude,codex`, or auto for each one it finds.")
		return nil
	}
	fmt.Fprint(c.out, job.Text)
	idle := job.Changes == 0 && !cut && command == "apply"
	var ready, skipped error
	if command == "apply" { // hooks that are there already call it too
		ready = setup.Ready(c.home)
	}
	if job.Skipped {
		skipped = errors.New("pf cannot change every file; see the reasons above")
	}
	switch {
	case *preview:
		fmt.Fprintln(c.out, "This was a preview. Nothing changed.")
		return errors.Join(skipped, ready)
	case ready != nil:
		return fmt.Errorf("nothing changed. %w", ready)
	case idle:
		fmt.Fprintln(c.out, "There is nothing to do.")
	case !*yes && !c.terminal:
		return errors.New("nothing changed. Without a terminal, pf needs --yes to go on")
	case !*yes:
		fmt.Fprint(c.out, "Go on? [y/N] ")
		answer, _ := bufio.NewReader(c.in).ReadString('\n')
		if answer = strings.ToLower(strings.TrimSpace(answer)); answer != "y" && answer != "yes" {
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
	if setup.Unfinished(c.home) != cut {
		return errors.New("another pf ran in the meantime, so nothing changed. Try again")
	}
	if command == "apply" {
		if err := setup.Ready(c.home); err != nil {
			return fmt.Errorf("nothing changed. %w", err)
		}
	}
	now, err := build()
	if err != nil {
		return err
	}
	if now == nil || now.Text != job.Text {
		return errors.New("something changed since the plan, so pf did nothing. Try again")
	}
	if err := now.Do(); err != nil {
		return err
	}
	switch {
	case job.Skipped && command == "rollback":
		fmt.Fprintln(c.out, "pf keeps the record of what it skipped. Run `pf rollback` again when you have fixed that.")
	case job.Skipped && !idle:
		fmt.Fprintln(c.out, "Done, except for what pf skipped.")
	case !idle:
		fmt.Fprintln(c.out, "Done.")
	}
	return skipped
}
