// Package wsl tells Windows' side from Linux' side in WSL, where Windows' drives and programs are in reach too.
package wsl

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Drives is the folder with Windows' drives. A test sets it, and On.
var Drives = "/mnt"

// On reports whether this is WSL.
var On = func() bool {
	release, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.Contains(strings.ToLower(string(release)), "microsoft")
}

// drive gives the parts of a clean path on a Windows drive, after the drive: "/mnt/c/Users/sam" has Users and sam.
func drive(path string) (parts []string, ok bool) {
	rest, ok := strings.CutPrefix(path, Drives+"/")
	parts = strings.Split(rest, "/")
	return parts[1:], ok && len(parts[0]) == 1
}

// Keys reports whether a clean path is the .ssh folder of a Windows user, or is in it. Windows does not
// tell capital letters from small ones.
func Keys(path string) bool {
	parts, ok := drive(path)
	return ok && len(parts) > 2 && strings.EqualFold(parts[0], "Users") && strings.EqualFold(parts[2], ".ssh")
}

// LookPath finds a program as exec.LookPath does, but in WSL it passes over those on a Windows drive: a
// harness there has its files in Windows, and not in the home folder here.
func LookPath(program string) (string, error) {
	path, err := exec.LookPath(program)
	if err != nil || !On() {
		return path, err
	}
	for _, folder := range filepath.SplitList(os.Getenv("PATH")) {
		path, err := exec.LookPath(filepath.Join(folder, program))
		if err != nil || !filepath.IsAbs(path) {
			continue
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		if _, windows := drive(real); !windows {
			return path, nil
		}
	}
	return "", &exec.Error{Name: program, Err: exec.ErrNotFound}
}
