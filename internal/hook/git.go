package hook

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var (
	// secretPrefixes are dropped from every program a hook starts: credentials, the
	// harnesses' own settings, and Git settings that point at another repo or signer.
	secretPrefixes = []string{"OP_", "ANTHROPIC_", "OPENAI_", "XAI_", "GROK_", "CLAUDE_", "CODEX_", "CURSOR_", "GIT_"}
	secretName     = regexp.MustCompile(`(?i)TOKEN|SECRET|PASS|API_?KEY|(?:^|_)PRIVATE|CREDENTIAL|_PWD(?:_|$)|(?:^|_)(?:AUTH(?:ORIZATION)?|KEYS?|PAT)(?:_|$)`)
)

// cleanEnv is the environment for git and gh. It keeps SSH_AUTH_SOCK and the forge
// tokens, so a fetch can sign in.
func cleanEnv() (out []string) {
	for _, kv := range os.Environ() {
		if !hasAnyPrefix(kv, secretPrefixes) {
			out = append(out, kv)
		}
	}
	return out
}

// scriptEnv is the environment for a repo's own code, such as bin/check: no tokens,
// keys or SSH agent either.
func scriptEnv() (out []string) {
	for _, kv := range cleanEnv() {
		name, _, _ := strings.Cut(kv, "=")
		if name != "SSH_AUTH_SOCK" && !secretName.MatchString(name) {
			out = append(out, kv)
		}
	}
	return out
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// git runs one git command in dir, without the repo's hooks or fsmonitor. A fetch still
// uses what the user's own Git settings name, such as a credential helper.
func git(dir string, args ...string) (string, error) {
	return gitEnv(cleanEnv(), 30*time.Second, dir, args...)
}

func gitEnv(env []string, limit time.Duration, dir string, args ...string) (string, error) {
	return gitInput("", env, limit, dir, args...)
}

func gitInput(input string, env []string, limit time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", gitArgs(dir, args)...)
	cmd.Env, cmd.Stdin = env, strings.NewReader(input)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil {
			err = errors.New(tookLonger + limit.String())
		} else if errors.As(err, &exit) {
			err = errors.New(clip(strings.TrimSpace(string(exit.Stderr)), 300))
		}
		return "", fmt.Errorf("git %s failed: %w", args[0], err)
	}
	return string(out), nil
}

func gitArgs(dir string, args []string) []string {
	return append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-C", dir}, args...)
}

// gitToEnd runs a git command that changes files. Nothing stops it halfway, since that leaves a mix of old and new files.
// If it takes longer than limit, done is false and it goes on by itself, also after this hook ends or is stopped.
func gitToEnd(env []string, limit time.Duration, dir string, args ...string) (done bool, err error) {
	said, err := os.CreateTemp("", "pf-git-") // not a pipe, which would break when this hook ends
	if err != nil {
		return true, err
	}
	defer said.Close()
	os.Remove(said.Name())
	cmd := exec.Command("git", gitArgs(dir, args)...)
	cmd.Env, cmd.Stderr = env, said
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // a harness stops the group of the hook
	if err := cmd.Start(); err != nil {
		return true, err
	}
	ended := make(chan error, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				ended <- fmt.Errorf("internal error: %v", p)
			}
		}()
		ended <- cmd.Wait()
	}()
	select {
	case err = <-ended:
	case <-time.After(limit):
		return false, nil
	}
	if err != nil {
		said.Seek(0, io.SeekStart)
		text, _ := io.ReadAll(said)
		err = fmt.Errorf("git %s failed: %s", args[0], clip(strings.TrimSpace(string(text)), 300))
	}
	return true, err
}

// gitLine is git's output without its last newline.
func gitLine(dir string, args ...string) (string, error) {
	out, err := git(dir, args...)
	return strings.TrimSpace(out), err
}

// repoRoot is the top of the checkout that holds dir, or "".
func repoRoot(dir string) string {
	root, err := gitLine(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return realpath(root)
}

// Project gives the folders of the project that holds dir: its main checkout first, and then the worktree if dir is in another
// one. Outside Git there is no project, and it gives nothing.
func Project(dir string) []string {
	top := repoRoot(dir)
	if top == "" {
		return nil
	}
	common, err := gitLine(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	common = realpath(common)
	main := strings.TrimSuffix(common, "/.git")                        // without it, it is a bare repo with worktrees
	if err != nil || strings.Contains(main, "/.git/") || main == top { // that is a submodule
		return []string{top}
	}
	return []string{main, top}
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// realpath follows every link in an absolute path, one step at a time, so `link/..` is
// the parent of the link's target. A part that does not exist stays as written.
func realpath(path string) string {
	done, todo := "/", strings.Split(path, "/")
	for links := 0; len(todo) > 0; {
		step := todo[0]
		todo = todo[1:]
		switch step {
		case "", ".":
			continue
		case "..":
			done = filepath.Dir(done)
			continue
		}
		next := filepath.Join(done, step)
		target, err := os.Readlink(next)
		if err != nil || links == 255 {
			done = next
			continue
		}
		links++
		if strings.HasPrefix(target, "/") {
			done = "/"
		}
		todo = append(strings.Split(target, "/"), todo...)
	}
	return done
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// inside reports whether path is folder, or is in it. Both are clean and absolute.
func inside(path, folder string) bool {
	return path == folder || strings.HasPrefix(path, strings.TrimSuffix(folder, "/")+"/")
}
