package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/jzetterman/pathfinder/internal/release"
	"github.com/jzetterman/pathfinder/internal/setup"
)

// upgrade gets the newest release, and lets that one do the rest: `pf apply --program`. So the plan, and the run that
// it saves, are those of the new version. That command is a promise to every older pf, like the name of a hook.
func (c cli) upgrade(args []string) error {
	var check, preview, yes bool
	flags := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&check, "check", false, "")
	flags.BoolVar(&preview, "dry-run", false, "")
	flags.BoolVar(&yes, "yes", false, "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return errors.New("I do not know those options\n\n" + usage)
	}
	if open, err := setup.Cut(c.home); !check && (err != nil || open != "") {
		if err == nil {
			err = errors.New(setup.Ways(open))
		}
		return err
	}
	if err := setup.Ready(c.home); err != nil {
		return err
	}
	have, err := setup.Version(c.home)
	if err != nil {
		return err
	}
	// Ctrl-C also reaches the new pf. This one goes on, to clean up.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	newest, err := release.Latest(ctx)
	if err != nil {
		return err
	}
	if !release.Newer(newest, have) {
		fmt.Fprintf(c.out, "You have pf %s. The newest release is %s, so there is nothing to do.\n", have, newest)
		return nil
	}
	fmt.Fprintf(c.out, "pf %s is out. You have %s.\nWhat is new: %s\n", newest, have, release.Page(newest))
	if check {
		fmt.Fprintln(c.out, "To get it: pf upgrade")
		return nil
	}
	folder, err := setup.NewFolder(c.home)
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	fmt.Fprint(c.out, "Downloading it.\n\n")
	program, err := release.Download(ctx, newest, folder)
	if err != nil {
		return err
	}
	next := exec.CommandContext(ctx, program, "apply", "--program")
	next.Cancel = func() error { return next.Process.Signal(syscall.SIGTERM) } // a signal can be for this one only
	if preview {
		next.Args = append(next.Args, "--dry-run")
	}
	if yes {
		next.Args = append(next.Args, "--yes")
	}
	next.Stdin, next.Stdout, next.Stderr = c.in, c.out, c.log
	if err := next.Run(); err != nil {
		return errToldAlready
	}
	return nil
}

// errToldAlready is the error of another pf, which printed the reason itself.
var errToldAlready = errors.New("the new pf stopped")

// handOver lets another pf do this command, if an upgrade by that one was cut off. It returns only when it does not.
func (c cli) handOver(args []string) error {
	if len(args) == 0 || args[0] != setup.Apply && args[0] != setup.Rollback {
		return nil
	}
	path, version := setup.Finisher(c.home)
	if path == "" {
		return nil
	}
	fmt.Fprintf(c.log, "pf: pf %s started the upgrade that is not finished, so that one goes on with it.\n", version)
	return syscall.Exec(path, append([]string{path}, args...), os.Environ())
}
