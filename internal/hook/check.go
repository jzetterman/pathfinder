package hook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	checkLimit     = 300 * time.Second
	fileCheckLimit = 60 * time.Second
	maxBlocks      = 2 // times a failing check keeps the agent working
	failedMark     = "bin/check failed"
)

// hermesLimit is for the check at the end of a turn in Hermes, which gives up on it after 30 seconds. It counts from the
// start of the hook, since looking at the files can take long too.
var hermesLimit = 25 * time.Second

// session is what the hooks remember about the current turn of one session.
type session struct {
	path     string
	Root     string `json:"root"`     // the checkout the turn started in
	Baseline string `json:"baseline"` // its files when the turn started
	Passed   string `json:"passed"`   // its files when bin/check last passed
	Pending  bool   `json:"pending"`  // the last turn ended in a block
	Blocks   int    `json:"blocks"`
	Told     bool   `json:"told,omitempty"`    // no further check in this turn, also when another plugin's hook keeps the agent going
	Working  bool   `json:"working,omitempty"` // the turn goes on when a subagent or a command is done

	News []string `json:"news,omitempty"` // for the user, see antigravity.go
}

func stateDir(home string) string { return filepath.Join(home, ".local/state/pathfinder/hooks") }

func loadSession(home, id string) *session {
	sum := sha256.Sum256([]byte(id))
	s := &session{path: filepath.Join(stateDir(home), hex.EncodeToString(sum[:16])+".json")}
	if data, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(data, s) // a damaged file counts as an empty one
	}
	return s
}

func (s *session) save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(s.path), "write-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if err = errors.Join(err, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), s.path)
}

// prune removes the state of sessions that ended a week ago or more.
func prune(home string) {
	entries, _ := os.ReadDir(stateDir(home))
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 7*24*time.Hour {
			os.Remove(filepath.Join(stateDir(home), e.Name()))
		}
	}
}

// fingerprint is a hash of HEAD, the index, and the size, time and mode of every tracked
// and untracked file. It reads no file through git, so no clean filter or external diff
// that the repo configures can run, or hide a change.
func fingerprint(root string) (string, error) {
	hash := sha256.New()
	head, _ := git(root, "rev-parse", "HEAD") // a new repo has none
	stage, err := git(root, "ls-files", "--stage", "-z")
	if err != nil {
		return "", err
	}
	io.WriteString(hash, head+stage)
	out, err := git(root, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	files := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	slices.Sort(files)
	for _, f := range slices.Compact(files) {
		stat := "missing"
		if info, err := os.Lstat(filepath.Join(root, f)); err == nil {
			stat = fmt.Sprint(info.Size(), info.ModTime().UnixNano(), info.Mode())
			if sys, ok := info.Sys().(*syscall.Stat_t); ok {
				stat += fmt.Sprint(" ", sys.Ino)
			}
		}
		fmt.Fprintf(hash, "%s\x00%s\n", f, stat)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// turnStart records the checkout and its files at the start of a turn.
func (h *Hook) turnStart(e Event) Result {
	if !h.cfg.Hooks.Check || e.Session == "" {
		return Result{}
	}
	prune(h.home)
	s := loadSession(h.home, e.Session)
	// Codex sends a block back as a new prompt. Keep the count for that one only: a real
	// prompt, say after an interrupt, starts fresh.
	if s.Pending && strings.Contains(e.Prompt, failedMark) {
		return Result{}
	}
	if s.Working { // Antigravity wakes the agent as if a turn starts. What the subagent changed counts
		s.Working, s.Told = false, false
		return failed(s.save())
	}
	root, files := repoRoot(e.Cwd), ""
	if root != "" && executable(filepath.Join(root, "bin/check")) { // else nothing would use it
		files, _ = fingerprint(root) // when git fails, this turn has no check
	}
	if files == "" && s.Baseline == "" {
		return Result{}
	}
	return failed((&session{path: s.path, Root: root, Baseline: files, News: s.News}).save())
}

// stop runs bin/check when the turn changed files in the checkout it started in, even
// if the agent's shell is elsewhere by then. A failure keeps the agent working, twice at
// most.
func (h *Hook) stop(e Event) Result {
	if !h.cfg.Hooks.Check || e.Session == "" || e.Reason != "" && e.Reason != "end_turn" { // Grok also calls it as it closes
		return Result{}
	}
	s := loadSession(h.home, e.Session)
	script := filepath.Join(s.Root, "bin/check")
	if s.Baseline == "" || !executable(script) {
		return Result{}
	}
	if s.Working != e.Working {
		s.Working = e.Working
		if err := s.save(); err != nil {
			return failed(err)
		}
	}
	if s.Working {
		return Result{}
	}
	files, err := fingerprint(s.Root)
	if err != nil {
		return Result{}
	}
	if files == s.Baseline || files == s.Passed {
		s.Pending = false
		return failed(s.save())
	}
	if s.Told {
		return Result{}
	}
	limit := checkLimit
	if h.agent == "hermes" {
		limit = hermesLimit - time.Since(h.start)
	}
	code, output := runScript(s.Root, limit, script)
	switch {
	case code < 0 && h.agent == "hermes" && strings.HasPrefix(output, tookLonger):
		s.Told, s.Pending = true, true
		if err := s.save(); err != nil {
			return failed(err)
		}
		return Result{Exit: exitBlock, Stderr: "bin/check takes longer than Hermes lets a hook run. Run ./bin/check in " + s.Root +
			" yourself, wait for its result, and finish only when it passes. If you cannot make it pass, tell the user."}
	case code == 0:
		s.Passed, s.Pending, s.Blocks = files, false, 0
		return failed(s.save())
	case code < 0:
		s.Told, s.Pending = true, false
		return s.tell("bin/check did not finish: " + output + ". The changes were not checked.")
	case s.Blocks >= maxBlocks:
		s.Told, s.Pending = true, false
		return s.tell(fmt.Sprintf("bin/check still fails after %d retries. The agent was told to report it.", maxBlocks))
	}
	s.Blocks++
	s.Pending = true
	message := fmt.Sprintf("%s (exit %d) after this turn's changes. Fix the cause, run ./bin/check again, and "+
		"finish only when it passes.", failedMark, code)
	if s.Blocks == maxBlocks {
		message += " This is the last automatic retry. If you cannot make it pass, stop and report the failing check " +
			"and its output to the user. Do not claim that the work is done."
	}
	if err := s.save(); err != nil {
		return failed(err) // without the count, a block could repeat for ever
	}
	return Result{Exit: exitBlock, Stderr: message + "\n\nOutput tail:\n" + tail(output)}
}

// tell saves the state and shows the user a message.
func (s *session) tell(message string) Result {
	if err := s.save(); err != nil {
		return failed(err)
	}
	return Result{Stdout: encode(map[string]any{"systemMessage": "pathfinder: " + message})}
}

// postEdit runs bin/check-file on the files that a tool changed.
func (h *Hook) postEdit(e Event) Result {
	root := repoRoot(e.workdir())
	if !h.cfg.Hooks.Check || root == "" {
		return Result{}
	}
	script := filepath.Join(root, "bin/check-file")
	if !executable(script) {
		return Result{}
	}
	var files []string
	for _, p := range e.paths() {
		p = (&space{home: h.home}).tilde(p)
		if real := realpath(abs(p, e.workdir())); inside(real, root) && real != root {
			files = append(files, strings.TrimPrefix(real, root+"/"))
		}
	}
	if len(files) == 0 {
		return Result{}
	}
	code, output := runScript(root, fileCheckLimit, append([]string{script}, files...)...)
	if code <= 0 {
		return Result{}
	}
	return Result{Exit: exitBlock, Stderr: "bin/check-file failed for " + strings.Join(files, ", ") + ":\n" + tail(output)}
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

const tookLonger = "it took longer than "

// runScript runs a repo's check. The code is -1 when it could not start or took too
// long, and the output then says which. At the limit, or when the harness stops pf, it
// stops the whole process group, since a check can leave its test runner behind.
func runScript(root string, limit time.Duration, argv ...string) (int, string) {
	caught, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ctx, cancel := context.WithTimeout(caught, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = root, scriptEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if caught.Err() != nil {
		return -1, "it was interrupted"
	}
	if ctx.Err() != nil {
		return -1, tookLonger + limit.String()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if code := exit.ExitCode(); code > 0 {
			return code, string(out)
		}
		return -1, err.Error() // a signal ended it, such as when memory runs out
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return -1, err.Error()
	}
	return 0, string(out)
}

// tail keeps the end of a check's output, where the failure usually is.
func tail(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	text = strings.Join(lines[max(0, len(lines)-80):], "\n")
	return strings.ToValidUTF8(text[max(0, len(text)-6000):], "")
}
