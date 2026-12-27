// Command pf sets up coding agents. So far it runs the hooks, changes the settings and
// shows what it would add.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/hook"
	"github.com/jzetterman/pathfinder/internal/setup"
)

const usage = `usage: pf COMMAND

  apply --dry-run        show what pf would add to each harness
  config get [KEY]       show one setting, or all of them
  config set KEY VALUE   change one setting; a list takes commas
  hook NAME              what the harnesses call; not for people
`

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
	text, err := run(args)
	fmt.Print(text)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pf: "+err.Error())
		os.Exit(1) // never 2: a harness reads that as "deny"
	}
}

// run gives the output of a command for people.
func run(args []string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	is := func(n int, words ...string) bool {
		if len(args) != n {
			return false
		}
		for i, w := range words {
			if args[i] != w {
				return false
			}
		}
		return true
	}
	switch {
	case is(1, "help"), is(1, "-h"), is(1, "--help"):
		return usage, nil
	case is(2, "apply", "--dry-run"):
		return preview(home)
	case is(1, "apply"):
		return "", errors.New("this version cannot write to a harness yet. `pf apply --dry-run` shows what it would add")
	case is(2, "config", "get"), is(3, "config", "get"):
		cfg, broken := config.Load(home) // still the settings that the hooks use
		if len(args) == 2 {
			return cfg.String(), broken
		}
		text, err := cfg.Get(args[2])
		return text, errors.Join(err, broken)
	case is(4, "config", "set"):
		unlock, err := edit.Lock(home, 5*time.Second)
		if err != nil {
			return "", err
		}
		defer unlock()
		path := config.Path(home)
		text, _, _, err := edit.Read(path)
		if err != nil {
			return "", err
		}
		text, err = config.Set(text, args[2], args[3])
		if err != nil {
			return "", err
		}
		return "", edit.Write(path, text)
	}
	return "", errors.New("I do not know that command\n\n" + usage)
}

func preview(home string) (string, error) {
	cfg, err := config.Load(home)
	if err != nil {
		return "", err // a plan from half the settings would mislead
	}
	files := setup.Plan(home, cfg)
	if len(files) == 0 {
		return "No harness to set up. Choose with `pf config set harnesses claude,codex`, or auto for each one it finds.\n", nil
	}
	text := setup.Text(home, files) + "This was a preview. Nothing changed.\n"
	for _, f := range files {
		if f.Err != nil {
			err = errors.New("pf cannot add to every file; see the reasons above")
		}
	}
	return text, errors.Join(err, setup.Ready(home))
}
