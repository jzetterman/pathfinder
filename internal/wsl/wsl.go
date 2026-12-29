// Package wsl tells Windows' side from Linux' side in WSL, where Windows' drives and programs are in reach too.
package wsl

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Drives is the folder where WSL puts Windows' drives. The build for a test sets it.
var Drives = "/mnt"

// On reports whether this is WSL. A test sets it.
var On = func() bool {
	release, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.Contains(strings.ToLower(string(release)), "microsoft")
}

// Keys reports whether a clean path is the .ssh folder of a Windows user, or is in it, as in
// /mnt/c/Users/sam/.ssh. Windows does not tell capital letters from small ones.
func Keys(path string) bool {
	rest, ok := strings.CutPrefix(path, Drives+"/")
	parts := strings.Split(rest, "/")
	return ok && len(parts) > 3 && len(parts[0]) == 1 && strings.EqualFold(parts[1], "Users") && strings.EqualFold(parts[3], ".ssh")
}

// LookPath finds a program as exec.LookPath does, but in WSL it passes over those for Windows: a
// harness there has its files in Windows, and not in the home folder here.
func LookPath(program string) (string, error) {
	path, err := exec.LookPath(program)
	if err != nil || !On() {
		return path, err
	}
	for _, folder := range filepath.SplitList(os.Getenv("PATH")) {
		path, err := exec.LookPath(filepath.Join(folder, program))
		if err == nil && filepath.IsAbs(path) && !forWindows(path) {
			return path, nil
		}
	}
	return "", &exec.Error{Name: program, Err: exec.ErrNotFound}
}

// forWindows reports whether a program is one for Windows. npm and its kind put a script for Git Bash there, such
// as codex, which WSL can start too. Next to it is the one for Windows itself, such as codex.cmd.
func forWindows(path string) bool {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	for _, end := range []string{".cmd", ".exe"} {
		if _, err := os.Stat(path + end); err == nil {
			return true
		}
	}
	return false
}
