// Package hook runs the hooks that the harnesses call as `pf hook NAME`.
//
// The guard prevents accidents. It is not a security boundary.
package hook

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jzetterman/pathfinder/internal/config"
)

const (
	exitFailed = 1 // the hook itself failed; every harness goes on
	exitBlock  = 2 // block the call, or send the text back to the agent
)

// maxEvent keeps a huge event from using up the memory. Go exits 2 then, which blocks.
const maxEvent = 64 << 20

// Result is what the process prints and exits with.
type Result struct {
	Exit           int
	Stdout, Stderr string
}

// Hook is one call from a harness.
type Hook struct {
	cfg   config.Config
	home  string
	agent string // from --agent; "" when the harness did not say
	start time.Time
}

// names are the hooks. A name is permanent, because a session that is open keeps calling
// the names it started with: add names, and never rename or remove one.
var names = map[string]func(*Hook, Event) Result{
	"guard":         (*Hook).guard,
	"session-start": (*Hook).sessionStart,
	"post-edit":     (*Hook).postEdit,
	"post-merge":    (*Hook).postMerge,
	"stop":          (*Hook).stop,
	"turn-start":    (*Hook).turnStart,
}

// Known reports whether pf has a hook with this name.
func Known(name string) bool { return names[name] != nil }

// Run runs the hook called name on the event in stdin. An unknown name allows the call:
// a newer or older pf may have written it into the harness's settings.
//
// Run turns a panic into exit 1. Go would exit 2, which Claude Code reads as "deny".
func Run(name string, args []string, stdin io.Reader) (result Result) {
	defer func() {
		if p := recover(); p != nil {
			result = failed(fmt.Errorf("internal error: %v", p))
		}
	}()
	start := time.Now()
	run, ok := names[name]
	if !ok {
		return Result{}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return failed(err)
	}
	data, err := readAll(stdin)
	if err != nil {
		return failed(err)
	}
	h := &Hook{home: home, start: start}
	profile := ""
	for i, a := range args {
		if i+1 == len(args) {
			break
		}
		switch a {
		case "--agent":
			h.agent = args[i+1]
		case "--profile":
			if config.ProfileName(args[i+1]) == nil { // it becomes a part of a path
				profile = args[i+1]
			}
		}
	}
	if h.agent == "claude" && os.Getenv("GROK_HOOK_EVENT") != "" { // Grok sets it for every hook, and runs those of Claude Code too
		h.agent = "grok"
	}
	var broken error
	if profile == "" {
		profile = h.standing()
	}
	h.cfg, broken = config.LoadProfile(home, profile)
	if h.agent == "antigravity" {
		return h.antigravityHook(name, run, data, broken)
	}
	event, err := readEvent(data)
	if err != nil {
		return failed(err)
	}
	result = run(h, event)
	if broken != nil && result == (Result{}) { // a message from the hook itself goes first
		result = failed(broken) // exit 1 shows the reason to the user and blocks nothing
	}
	return result
}

func failed(err error) Result {
	if err == nil {
		return Result{}
	}
	return Result{Exit: exitFailed, Stderr: "pathfinder: " + clip(err.Error(), 500)}
}

func encode(value any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(value) // only maps of strings come here
	return b.String()
}

func (h *Hook) guard(e Event) Result {
	project := ""
	if !slices.Contains([]string{"antigravity", "codex", "hermes", "pi"}, h.agent) { // these can inherit the variable. Grok sets it too
		project = os.Getenv("CLAUDE_PROJECT_DIR")
	}
	g := &guard{cfg: h.cfg.Guard, home: h.home, profile: h.cfg.Name(), added: h.cfg.Profiles, agent: h.agent}
	why := g.check(e, project)
	if why == "" {
		return Result{}
	}
	// A person who meets this weeks after the install has to know where it comes from.
	why = "Blocked by pf: " + strings.TrimPrefix(why, "Blocked: ")
	return Result{Exit: exitBlock, Stderr: why, Stdout: encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": why}})}
}

// Event is the part of a harness's JSON that the hooks use.
type Event struct {
	Tool    string
	Cwd     string
	Session string
	Prompt  string
	Input   map[string]any
	Reason  string // why the turn ended; only Grok and Antigravity say so
	Source  string // why the session started, such as "startup" or "compact"; "" when the harness does not say
	Working bool   // something still works for the agent, which goes on after it; only Antigravity says so
}

// readAll reads the JSON that a harness sends.
func readAll(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxEvent+1))
	if err == nil && len(data) > maxEvent {
		err = fmt.Errorf("the event is larger than %d MiB", maxEvent>>20)
	}
	return data, err
}

func readEvent(data []byte) (e Event, err error) {
	var raw struct {
		Cwd     string `json:"cwd"`
		Session string `json:"session_id"`
		Prompt  any    `json:"prompt"`
		Tool    any    `json:"tool_name"`
		Input   any    `json:"tool_input"`
		Reason  any    `json:"reason"`
		Source  any    `json:"source"`
	}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &raw); err != nil {
			return Event{}, fmt.Errorf("cannot read the event: %w", err)
		}
	}
	e = Event{Cwd: raw.Cwd, Session: raw.Session}
	e.Tool, _ = raw.Tool.(string)
	e.Prompt, _ = raw.Prompt.(string)
	e.Input, _ = raw.Input.(map[string]any)
	e.Reason, _ = raw.Reason.(string)
	e.Source, _ = raw.Source.(string)
	// Grok sends a call to an MCP tool as {"tool_name": NAME, "tool_input": what the tool gets}. With another field
	// next to these, it is not that, and no call can hide the field this way.
	if inner, ok := e.Input["tool_input"].(map[string]any); ok && len(e.Input) == 2 && e.Input["tool_name"] != nil {
		e.Tool, _ = e.Input["tool_name"].(string)
		e.Input = inner
	}
	if e.Cwd == "" {
		e.Cwd, err = os.Getwd()
	}
	return e, err
}

// command is the shell command of the tool call. Codex sends a patch in the same field.
func (e Event) command() (string, bool) {
	command, ok := e.Input["command"].(string)
	return command, ok && !strings.HasPrefix(strings.TrimSpace(command), "*** Begin Patch")
}

// workdir is where the command starts. Codex names it apart from the session's cwd.
func (e Event) workdir() string {
	if dir, _ := e.Input["workdir"].(string); dir != "" {
		return abs(dir, e.Cwd)
	}
	return e.Cwd
}

// patchHeader matches the file headers of a patch. Codex and Hermes share Add, Update
// and Delete. Codex moves with `*** Move to: B`, Hermes with `*** Move File: A -> B`.
var patchHeader = regexp.MustCompile(`^\*\*\*\s*(?:(?:Add|Update|Delete)\s+File:\s*(.+)|Move\s+to:\s*(.+)|Move\s+File:\s*(.+?)\s*->\s*(.+))`)

// patchCommand is a patch in place of a command, or a command that starts apply_patch.
var patchCommand = regexp.MustCompile(`^\s*\*\*\* Begin Patch|(?m:(?:^|&&|\|\||;)\s*apply_patch\b)`)

// paths gives the files that a file tool or a patch names.
func (e Event) paths() (out []string) {
	add := func(p string) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	for _, key := range []string{"file_path", "path", "notebook_path", "target_file", "target_notebook", "target_directory"} {
		p, _ := e.Input[key].(string)
		add(p)
	}
	list, _ := e.Input["paths"].([]any)
	for _, item := range list {
		p, _ := item.(string)
		add(p)
	}
	patch, _ := e.Input["patch"].(string)
	if command, _ := e.Input["command"].(string); patchCommand.MatchString(command) {
		patch += "\n" + command
	}
	for line := range strings.SplitSeq(patch, "\n") { // one at a time, as the parsers do
		if m := patchHeader.FindStringSubmatch(line); m != nil {
			for _, p := range m[1:] {
				add(p)
			}
		}
	}
	return out
}
