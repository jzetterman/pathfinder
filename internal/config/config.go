// Package config reads the settings in ~/.config/pathfinder/config.toml.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

// Root says what the guard does with a command that takes root.
type Root string

const (
	RootAllow  Root = "allow"  // let it run
	RootPkexec Root = "pkexec" // only through pkexec, which asks the user in a dialog
	RootBlock  Root = "block"  // never
)

// Deny is a rule of the user's own: a program that agents may not run.
type Deny struct {
	Program string `toml:"program"`
	Reason  string `toml:"reason"`
}

// Guard switches the rules that can block a tool call.
type Guard struct {
	ForcePush    bool     `toml:"force-push"`
	PrivateKeys  bool     `toml:"private-keys"`
	Paths        []string `toml:"paths"` // more files and folders that agents may not open
	Root         Root     `toml:"root"`
	Signing      bool     `toml:"signing"`
	Checkouts    bool     `toml:"checkouts"`
	BannedModels []string `toml:"banned-models"`
	CommitText   bool     `toml:"commit-text"`
	Deny         []Deny   `toml:"deny"`
}

// Hooks switches the hooks that do work instead of blocking a call.
type Hooks struct {
	Check    bool `toml:"check"`     // bin/check and bin/check-file
	SyncMain bool `toml:"sync-main"` // update local main after a merge
}

// Config is the whole settings file.
type Config struct {
	Guard Guard `toml:"guard"`
	Hooks Hooks `toml:"hooks"`
}

// Default is what a machine with no settings file gets.
func Default() Config {
	return Config{
		Guard: Guard{ForcePush: true, PrivateKeys: true, Root: RootAllow},
		Hooks: Hooks{Check: true},
	}
}

// Path is the settings file of the user with this home folder.
func Path(home string) string { return filepath.Join(home, ".config/pathfinder/config.toml") }

// Load reads the settings. A missing file gives the defaults. A file it cannot read
// gives the defaults and an error, so the caller can go on and still say so.
func Load(home string) (Config, error) {
	path := Path(home)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	c := Default()
	if err := toml.Unmarshal(data, &c); err != nil {
		return Default(), fmt.Errorf("%s: %w", path, err)
	}
	switch c.Guard.Root {
	case RootAllow, RootPkexec, RootBlock:
	default:
		return Default(), fmt.Errorf("%s: guard.root is %q; use allow, pkexec or block", path, c.Guard.Root)
	}
	return c, nil
}
