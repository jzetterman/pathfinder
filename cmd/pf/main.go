// Command pf sets up and starts coding agents. So far it has the hooks only.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/jzetterman/pathfinder/internal/hook"
)

const usage = "usage: pf hook NAME [--agent AGENT]"

func main() {
	if len(os.Args) < 3 || os.Args[1] != "hook" {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(1) // never 2: a harness reads that as "deny"
	}
	result := hook.Run(os.Args[2], os.Args[3:], os.Stdin)
	io.WriteString(os.Stdout, result.Stdout)
	if result.Stderr != "" {
		fmt.Fprintln(os.Stderr, result.Stderr)
	}
	os.Exit(result.Exit)
}
