package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"github.com/jzetterman/pathfinder/internal/edit"
)

// Approvals is what Codex knows about the hooks in its file, around a job that changes it.
//
// Codex runs a hook only after the user approves it. It keeps each approval in its own
// config.toml, under the hook's place in the file and with a hash of the hook. So a new hook of
// ours needs one, and a hook of the user's that moves up when ours goes would lose its own.
// Only Codex makes the hashes and writes that file: pf asks its app server, as the /hooks
// screen does.
type Approvals struct {
	home, folder string // the user's, and Codex's
	target       string // the real file with the hooks
	before       []codexHook
	wants        bool // the file has hooks of ours after the job
	adds         bool
	err          error // why Codex did not answer
}

type codexHook struct {
	Key, SourcePath, Command, CurrentHash, TrustStatus string
	Enabled                                            bool
}

func (h codexHook) approved() bool { return h.TrustStatus == "trusted" || h.TrustStatus == "managed" }

// stored reports whether Codex keeps something about the hook's place in its config.toml.
func (h codexHook) stored() bool {
	return h.TrustStatus == "trusted" || h.TrustStatus == "modified" || !h.Enabled
}

var codexLimit = 30 * time.Second // for all that pf asks Codex at one time

// Approvals asks Codex about its hooks as they are now. It gives nil when the job does not
// touch them.
func (j *Job) Approvals() *Approvals {
	a := &Approvals{home: j.home, folder: codex().root(j.home)}
	for _, f := range j.files {
		if f.Harness != "codex" || f.Path != codex().path(j.home) {
			continue
		}
		a.target = f.Target
		for _, p := range f.Parts {
			a.adds = a.adds || slices.Contains([]State{Add, Update, PutBack}, p.State)
			a.wants = a.wants || a.adds || p.State == Present
		}
		if a.wants || slices.ContainsFunc(f.Parts, func(p Part) bool { return p.State == TakeOut }) {
			if _, a.err = os.Stat(a.folder); a.err != nil { // Codex would make it, also for a preview
				_, a.err = exec.LookPath(codex().program)
				return a
			}
			a.err = a.ask(func(s *codexServer) (err error) {
				a.before, err = a.list(s)
				return err
			})
			return a
		}
	}
	return nil
}

func codex() harness {
	return harnesses[slices.IndexFunc(harnesses, func(h harness) bool { return h.name == "codex" })]
}

// Plan tells what pf does about the approvals, or "" for nothing. pf approves no hook without
// this text.
func (a *Approvals) Plan() string {
	switch {
	case a == nil || !a.wants:
	case errors.Is(a.err, exec.ErrNotFound) && a.adds:
		return "Codex runs a new hook only after you approve it: open Codex and type /hooks.\n\n"
	case errors.Is(a.err, exec.ErrNotFound): // this machine has no Codex to look at
	case a.err != nil:
		return fmt.Sprintf("Codex runs a hook only after you approve it, and pf cannot do that for you: %v. "+
			"Open Codex and type /hooks.\n\n", a.err)
	case a.adds:
		return "Codex runs a hook only after you approve it. pf approves its own hooks for you, as /hooks in Codex does.\n\n"
	case a.Waits():
		return "Codex does not run every hook of pf's yet, since you have not approved them. pf approves them for you, as /hooks in Codex does.\n\n"
	}
	return ""
}

// Waits reports whether Codex skips a hook of ours that is in the file already.
func (a *Approvals) Waits() bool {
	return a != nil && a.wants && a.err == nil && len(a.edits(a.before)) > 0
}

// Settle approves our hooks after the job, and gives a hook that moved the state that it had.
// It returns what is left for the user to do, or "".
func (a *Approvals) Settle() string {
	if a == nil || a.wants && a.err != nil { // the plan said it
		return ""
	}
	if _, err := os.Stat(a.folder); err != nil { // it went with our hooks
		return ""
	}
	var now []codexHook
	err := a.err
	if err == nil {
		err = a.ask(func(s *codexServer) (err error) {
			if now, err = a.list(s); err != nil {
				return err
			}
			edits := append(a.empty(now), a.edits(now)...)
			if len(edits) == 0 {
				return nil
			}
			if err = s.call("config/batchWrite", map[string]any{"edits": edits, "reloadUserConfig": true}, nil); err != nil {
				return err
			}
			if now, err = a.list(s); err == nil && len(a.edits(now)) > 0 {
				err = errors.New("Codex did not keep the approvals")
			}
			return err
		})
	}
	text, _, _, _ := edit.Read(a.target)
	switch {
	case err != nil && a.wants:
		return fmt.Sprintf("pf could not approve its hooks in Codex: %v. Until you approve them, Codex does not run them. "+
			"Open Codex and type /hooks.", err)
	case err != nil && edit.GetJSON(text, "hooks") != "":
		return fmt.Sprintf("pf could not ask Codex about your own hooks: %v. Codex can want a new approval for them. "+
			"Open Codex and type /hooks.", err)
	case slices.ContainsFunc(now, func(h codexHook) bool { return ours.MatchString(h.Command) && h.Enabled && !h.approved() }):
		return "Codex waits for your approval of a hook that calls pf. Open Codex and type /hooks."
	case slices.ContainsFunc(now, func(h codexHook) bool { return ours.MatchString(h.Command) && !h.Enabled }):
		return "A hook that calls pf is turned off in Codex. To turn it on, open Codex and type /hooks."
	}
	return ""
}

// codexEdit is one change to Codex's config.toml, which Codex makes itself.
type codexEdit struct {
	Path  string `json:"keyPath"`
	Value any    `json:"value"`
	How   string `json:"mergeStrategy"`
}

type codexState struct {
	Hash    string `json:"trusted_hash,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

// edits gives what Codex has to change when it lists these hooks. A hook that is exactly as pf
// writes it gets an approval, and one that moved gets the state that it had. A hook that the
// user turned off stays off, also when pf replaces it.
func (a *Approvals) edits(now []codexHook) (edits []codexEdit) {
	exact := a.exact()
	states := map[string]codexState{}
	for _, h := range now {
		approve, on, moved := h.approved(), h.Enabled, false
		if was := a.was(h, now); was != nil && was.Key != h.Key {
			approve, on, moved = was.approved(), was.Enabled, true
		}
		approve = approve || exact[h.Command] && on
		if approve == h.approved() && on == h.Enabled {
			continue
		}
		if moved && h.stored() { // the state of the hook that was here before
			edits = append(edits, forget(h.Key))
		}
		state := codexState{}
		if approve {
			state.Hash = h.CurrentHash
		}
		if !on {
			state.Enabled = &on
		}
		if state != (codexState{}) {
			states[h.Key] = state
		}
	}
	if len(states) > 0 {
		edits = append(edits, codexEdit{"hooks.state", states, "upsert"})
	}
	return edits
}

// exact gives the commands of the hooks that are in the file exactly as pf writes them, and that
// the job wants there.
func (a *Approvals) exact() map[string]bool {
	text, _, _, _ := edit.Read(a.target)
	exact := map[string]bool{}
	for i, hook := range hooks {
		if spots := find(text, hook.name); a.wants && len(spots) == 1 && spots[0].hook.same(codex().want(i)) {
			exact[hookCommand(hook.name, "codex")] = true
		}
	}
	return exact
}

// was finds a hook in the list from before the job. Copies of one hook have the same hash, and
// keep their order.
func (a *Approvals) was(h codexHook, now []codexHook) *codexHook {
	same := func(list []codexHook) (at []int) {
		for i, other := range list {
			if other.CurrentHash == h.CurrentHash {
				at = append(at, i)
			}
		}
		return at
	}
	before, after := same(a.before), same(now)
	if len(before) != len(after) {
		return nil
	}
	for i, at := range after {
		if now[at].Key == h.Key {
			return &a.before[before[i]]
		}
	}
	return nil
}

// empty gives the places that had a state and have no hook any more.
func (a *Approvals) empty(now []codexHook) (edits []codexEdit) {
	for _, b := range a.before {
		if b.stored() && !slices.ContainsFunc(now, func(h codexHook) bool { return h.Key == b.Key }) {
			edits = append(edits, forget(b.Key))
		}
	}
	return edits
}

func forget(key string) codexEdit {
	return codexEdit{"hooks.state." + strconv.Quote(key), nil, "replace"}
}

// list gives the hooks in our file, as Codex sees them.
func (a *Approvals) list(s *codexServer) (list []codexHook, err error) {
	var got struct {
		Data []struct {
			Hooks  []codexHook
			Errors []struct{ Message string }
		}
	}
	if err := s.call("hooks/list", map[string]any{"cwds": []string{a.home}}, &got); err != nil {
		return nil, err
	}
	if len(got.Data) != 1 {
		return nil, errors.New("Codex gave no list of hooks")
	}
	if errs := got.Data[0].Errors; len(errs) > 0 {
		return nil, errors.New(errs[0].Message)
	}
	for _, h := range got.Data[0].Hooks {
		if sameFile(h.SourcePath, a.target) { // Codex names it by a link, if it is one
			list = append(list, h)
		}
	}
	for command := range a.exact() {
		if !slices.ContainsFunc(list, func(h codexHook) bool { return h.Command == command }) {
			return nil, errors.New("Codex does not see them. Hooks can be off in its config.toml")
		}
	}
	return list, nil
}

func sameFile(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

// codexServer is Codex's app server, which speaks JSON, one message on a line.
type codexServer struct {
	in  io.Writer
	out *json.Decoder
	id  int
}

// ask starts the app server for one conversation.
func (a *Approvals) ask(talk func(*codexServer) error) error {
	program, err := exec.LookPath(codex().program)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), codexLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "app-server")
	cmd.Dir, cmd.Env = a.home, append(os.Environ(), "HOME="+a.home)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Codex can be a script that starts the real program, which then keeps the pipes open.
	stop := context.AfterFunc(ctx, func() { in.Close(); out.Close() })
	s := &codexServer{in: in, out: json.NewDecoder(out)}
	var about struct{ CodexHome string }
	err = s.call("initialize", map[string]any{"clientInfo": map[string]string{"name": "pf", "title": "pf", "version": "2"}}, &about)
	if err == nil && about.CodexHome != "" && !sameFile(about.CodexHome, a.folder) { // codex can be a script that picks one
		err = fmt.Errorf("your codex command uses the folder %s, not %s. To set that one up, put it in CODEX_HOME for pf", about.CodexHome, a.folder)
	}
	if err == nil {
		if err = s.send(map[string]any{"method": "initialized"}); err == nil {
			err = talk(s)
		}
	}
	if ctx.Err() != nil {
		err = fmt.Errorf("Codex did not answer in %v", codexLimit)
	}
	in.Close() // it stops at the end of its input
	if err != nil {
		cancel()
	}
	_ = cmd.Wait()
	stop()
	return err
}

func (s *codexServer) send(message map[string]any) error {
	data, err := json.Marshal(message)
	if err == nil {
		_, err = s.in.Write(append(data, '\n'))
	}
	return err
}

// call sends a request and waits for its answer. Codex sends other messages in between.
func (s *codexServer) call(method string, params, result any) error {
	s.id++
	if err := s.send(map[string]any{"id": s.id, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		var got struct {
			ID     any
			Method string
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if err := s.out.Decode(&got); err != nil {
			return fmt.Errorf("Codex gave no answer to %s: %w", method, err)
		}
		if got.Method != "" || got.ID != float64(s.id) {
			continue
		}
		if got.Error != nil {
			return errors.New(got.Error.Message)
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(got.Result, result)
	}
}
