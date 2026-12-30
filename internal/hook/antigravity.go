package hook

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Antigravity sends other fields than the other harnesses, and reads other answers. A hook blocks with an answer and
// exit 0. Any other exit only goes to a log, so what the user should hear waits for the next turn.

// antigravity is what Antigravity sends to a hook.
type antigravity struct {
	Session string  `json:"conversationId"`
	Root    string  `json:"rootConversationId"` // another one in a subagent
	Cwd     string  `json:"cwd"`                // of the session, also when a command in it went somewhere else
	Round   int     `json:"invocationNum"`      // of the calls to the model in a turn. The first one is 0
	Reason  string  `json:"terminationReason"`
	Idle    *bool   `json:"fullyIdle"` // false when a subagent or a command still works
	Error   string  `json:"error"`
	Result  *string `json:"result"` // what the tool said. The documentation does not name it
	Call    struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
}

var (
	pathArgument  = regexp.MustCompile(`(?i)(?:paths?|files?|ur[il]s?|dirs?|directory|directories|folders?|cwd)$`)
	modelArgument = regexp.MustCompile(`(?i)^model$`)
)

// argumentsNamed gives the strings of the arguments with such a name, at any depth. So a tool that pf does not know is
// covered too, and the text of a file is not read as a path.
func argumentsNamed(value any, name *regexp.Regexp, here bool) (out []any) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			out = append(out, argumentsNamed(item, name, name.MatchString(key))...)
		}
	case []any:
		for _, item := range v {
			out = append(out, argumentsNamed(item, name, here)...)
		}
	case string:
		if here {
			out = append(out, v)
		}
	}
	return out
}

// input gives the call in the form that the hooks read.
func (a antigravity) input() map[string]any {
	args := a.Call.Args
	if a.Call.Name == "call_mcp_tool" { // the tool's own arguments are inside
		inner, _ := args["Arguments"].(map[string]any)
		if text, ok := args["Arguments"].(string); ok {
			_ = json.Unmarshal([]byte(text), &inner)
		}
		return inner
	}
	input := map[string]any{"command": args["CommandLine"], "workdir": args["Cwd"]}
	var files, models []any
	for _, item := range argumentsNamed(args, pathArgument, false) {
		if link, err := url.Parse(item.(string)); err == nil && link.Scheme == "file" {
			item = link.Path
		}
		files = append(files, item)
	}
	for _, item := range argumentsNamed(args, modelArgument, false) {
		models = append(models, map[string]any{"model": item})
	}
	input["paths"], input["models"] = files, models
	return input
}

// antigravityHook runs a hook for Antigravity: it translates the event, and then the answer.
func (h *Hook) antigravityHook(name string, run func(*Hook, Event) Result, data []byte, broken error) Result {
	var a antigravity
	if err := json.Unmarshal(data, &a); err != nil {
		return failed(fmt.Errorf("cannot read the event: %w", err))
	}
	sub := a.Root != "" && a.Root != a.Session // the main agent answers for the files of the turn
	switch {
	case name == "turn-start" && a.Round > 0,
		sub && slices.Contains([]string{"session-start", "turn-start", "stop"}, name),
		strings.HasPrefix(name, "post-") && a.Error != "":
		return Result{}
	}
	e := Event{Cwd: a.Cwd, Session: a.Session, Input: a.input(), Working: a.Idle != nil && !*a.Idle}
	if a.Reason != "NO_TOOL_CALL" {
		e.Reason = a.Reason
	}
	result := run(h, e)
	if broken != nil && result == (Result{}) {
		result = failed(broken)
	}
	return h.translate(name, a, result)
}

// translate gives the answer of a hook in the form that Antigravity reads.
func (h *Hook) translate(name string, a antigravity, r Result) Result {
	var said struct {
		Message string `json:"systemMessage"`
		Output  struct {
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	_ = json.Unmarshal([]byte(r.Stdout), &said)
	forUser := said.Message
	if r.Exit == exitFailed {
		forUser = r.Stderr
	}
	switch name {
	case "guard":
		if r.Exit == exitBlock {
			return Result{Stdout: encode(map[string]any{"decision": "deny", "reason": r.Stderr})}
		}
		return Result{Exit: r.Exit, Stderr: r.Stderr} // turn-start tells about a mistake in the settings
	case "post-edit", "post-merge":
		text := said.Output.Context
		if r.Exit == exitBlock {
			text = r.Stderr
		}
		if text != "" && a.Result != nil {
			return Result{Stdout: encode(map[string]any{"overwriteResult": *a.Result + "\n\n" + text})}
		}
		h.later(cmp.Or(a.Root, a.Session), text) // a subagent has no turn-start that shows it
	case "stop":
		if r.Exit == exitBlock {
			return Result{Stdout: encode(map[string]any{"decision": "continue", "reason": r.Stderr})}
		}
		h.later(a.Session, forUser)
	case "session-start": // the turn starts right after it
		h.later(a.Session, forUser)
	case "turn-start":
		texts := h.waiting(a.Session)
		if forUser != "" {
			texts = append(texts, forUser)
		}
		if texts != nil { // Antigravity's own way to show the user a message does nothing in its command line
			text := "Tell the user this before you go on:\n" + strings.Join(texts, "\n")
			return Result{Stdout: encode(map[string]any{"injectSteps": []any{
				map[string]any{"systemMessage": map[string]any{"systemMessage": text}}}})}
		}
	}
	return Result{}
}

// later keeps a message for the user until the next turn starts.
func (h *Hook) later(id, text string) {
	if id == "" || text == "" {
		return
	}
	s := loadSession(h.home, id)
	s.News = append(s.News, text)
	_ = s.save()
}

// waiting gives the messages that wait for the user, once.
func (h *Hook) waiting(id string) []string {
	if id == "" {
		return nil
	}
	s := loadSession(h.home, id)
	news := s.News
	if s.News = nil; news != nil {
		_ = s.save()
	}
	return news
}
