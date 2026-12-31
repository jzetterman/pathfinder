package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jzetterman/pathfinder/internal/config"
	"github.com/jzetterman/pathfinder/internal/edit"
	"github.com/jzetterman/pathfinder/internal/wsl"
)

// Approvals has those of each profile whose hooks a job touches.
type Approvals []*approvals

// approvals is what Codex knows about the hooks in its file, around a job that changes it.
//
// Codex runs a hook only after the user approves it. It keeps each approval in its own
// config.toml, under the hook's place in the file and with a hash of the hook. So a new hook of
// ours needs one, and a hook of the user's that moves up when ours goes would lose its own.
// Only Codex makes the hashes and writes that file: pf asks its app server, as the /hooks
// screen does.
type approvals struct {
	harness
	home, folder string // the user's, and Codex's
	target       string // the real file with the hooks
	before       []codexHook
	wants        bool     // the file has hooks of ours after the job
	approve      []string // our hooks that the job gives an approval
	err          error    // why Codex did not answer
}

type codexHook struct {
	Key, SourcePath, Command, CurrentHash, TrustStatus string
	Enabled                                            bool
}

// name gives which of our hooks it calls, or "".
func (h codexHook) name() string {
	if m := ours.FindStringSubmatch(h.Command); m != nil {
		return m[1]
	}
	return ""
}

func (h codexHook) approved() bool { return h.TrustStatus == "trusted" || h.TrustStatus == "managed" }

// stored reports whether Codex keeps something about the hook's place in its config.toml.
func (h codexHook) stored() bool {
	return h.TrustStatus == "trusted" || h.TrustStatus == "modified" || !h.Enabled
}

var codexLimit = 30 * time.Second // for all that pf asks Codex at one time

// Approvals asks Codex about its hooks as they are now. It leaves out a profile whose hooks the job does not touch.
func (j *Job) Approvals() (all Approvals) {
	cfg, _ := config.Load(j.home)
	names := []string{""}
	for _, f := range j.files { // the settings can be older or newer than the job
		names = append(names, f.Profile)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	for _, name := range names {
		if a := j.approvals(called("codex", name, slices.Concat(cfg.Profiles, names[1:])...)); a != nil {
			all = append(all, a)
		}
	}
	return all
}

// Plan tells what pf does about the approvals, or "" for nothing.
func (all Approvals) Plan() string {
	var b strings.Builder
	for _, a := range all {
		b.WriteString(a.plan())
	}
	return b.String()
}

// Waits reports whether pf has a hook to approve.
func (all Approvals) Waits() bool { return slices.ContainsFunc(all, (*approvals).waits) }

// Settle approves our hooks after the job, and gives a hook that moved the state that it had.
// It returns what is left for the user to do, or "".
func (all Approvals) Settle() string {
	var left []string
	for _, a := range all {
		if text := a.settle(); text != "" {
			if a.profile != "" {
				text = a.title + ": " + text
			}
			left = append(left, text)
		}
	}
	return strings.Join(left, "\n")
}

func (j *Job) approvals(h harness) *approvals {
	a := &approvals{harness: h, home: j.home, folder: h.root(j.home)}
	for _, f := range j.files {
		if f.Harness != h.name || f.Profile != h.profile || f.Path != (doc{harness: h}).path(j.home) {
			continue
		}
		a.target = f.Target
		var there []string
		for _, p := range f.Parts {
			switch p.State {
			case Add, Update, PutBack:
				a.approve = append(a.approve, p.Name)
			case Present:
				there = append(there, p.Name)
			}
		}
		a.wants = len(a.approve)+len(there) > 0
		if !a.wants && !slices.ContainsFunc(f.Parts, func(p Part) bool { return p.State == TakeOut }) {
			return nil
		}
		if _, err := os.Stat(a.folder); err != nil { // Codex would make it, also for a preview
			_, a.err = a.path()
			return a
		}
		a.err = a.ask(func(s *codexServer) (err error) {
			a.before, err = a.list(s)
			return err
		})
		a.approve = slices.DeleteFunc(a.approve, func(name string) bool { // it stays off
			return slices.ContainsFunc(a.before, func(h codexHook) bool { return h.name() == name && !h.Enabled })
		})
		for _, name := range there {
			waits := func(h codexHook) bool { return h.Command == a.call(name) && h.Enabled && !h.approved() }
			if !j.only && slices.ContainsFunc(a.before, waits) {
				a.approve = append(a.approve, name)
			}
		}
		return a
	}
	return nil
}

// path finds the program.
func (a *approvals) path() (string, error) {
	program, err := wsl.LookPath(a.program)
	if err != nil {
		return "", errors.New("it finds no codex command")
	}
	return program, nil
}

// plan tells what pf does about the approvals, or "" for nothing. pf approves only the hooks
// that it names here.
func (a *approvals) plan() string {
	switch {
	case !a.wants:
	case a.err != nil:
		return a.title + fmt.Sprintf(" runs a hook only after you approve it. pf cannot do that for you: %v. "+
			"Open Codex and type /hooks.\n\n", a.err)
	case len(a.approve) > 0:
		return a.title + fmt.Sprintf(" runs a hook only after you approve it. pf approves these for you, as /hooks in Codex does: %s.\n\n",
			strings.Join(a.approve, ", "))
	}
	return ""
}

func (a *approvals) waits() bool { return a.err == nil && len(a.approve) > 0 }

func (a *approvals) settle() string {
	if a.wants && a.err != nil { // the plan said it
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
func (a *approvals) edits(now []codexHook) (edits []codexEdit) {
	exact := map[string]bool{}
	for _, command := range a.exact() {
		exact[command] = slices.ContainsFunc(a.approve, func(name string) bool { return command == a.call(name) })
	}
	states := map[string]codexState{}
	for _, h := range now {
		approve, on, moved := h.approved(), h.Enabled, false
		if was := a.was(h, now); was != nil && was.Key != h.Key {
			approve, on, moved = was.approved() && was.CurrentHash == h.CurrentHash, was.Enabled, true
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

// exact gives the commands of the hooks that are in the file exactly as pf writes them.
func (a *approvals) exact() (commands []string) {
	text, _, _, _ := edit.Read(a.target)
	for i, hook := range hooks {
		if spots := find(text, hook.name); len(spots) == 1 && spots[0].hook.same(a.want(i)) {
			commands = append(commands, a.call(hook.name))
		}
	}
	return commands
}

// was finds a hook in the list from before the job. Copies of one hook have the same hash, and
// keep their order. One that pf replaced has another hash, and calls the same hook of ours.
func (a *approvals) was(h codexHook, now []codexHook) *codexHook {
	replaced := h.name() != "" && !slices.ContainsFunc(a.before, func(b codexHook) bool { return b.CurrentHash == h.CurrentHash })
	same := func(list []codexHook) (at []int) {
		for i, other := range list {
			if other.CurrentHash == h.CurrentHash || replaced && other.name() == h.name() {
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
func (a *approvals) empty(now []codexHook) (edits []codexEdit) {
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
func (a *approvals) list(s *codexServer) (list []codexHook, err error) {
	var got struct {
		Data []struct {
			Hooks    []codexHook
			Warnings []string
			Errors   []struct{ Message string }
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
	missing := len(list) == 0 && a.filled()
	for _, command := range a.exact() {
		missing = missing || !slices.ContainsFunc(list, func(h codexHook) bool { return h.Command == command })
	}
	if why := got.Data[0].Warnings; missing && len(why) > 0 { // such as a key in the file that Codex does not know
		return nil, fmt.Errorf("Codex does not see them: %s", why[0])
	}
	if missing {
		return nil, errors.New("Codex does not see them. Hooks can be off in its config.toml")
	}
	return list, nil
}

// filled reports whether the file has a hook, of anyone's.
func (a *approvals) filled() bool {
	text, _, _, _ := edit.Read(a.target)
	var events map[string][]any
	_ = json.Unmarshal([]byte(edit.GetJSON(text, "hooks")), &events)
	for _, groups := range events {
		if len(groups) > 0 {
			return true
		}
	}
	return false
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
func (a *approvals) ask(talk func(*codexServer) error) error {
	program, err := a.path()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), codexLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "app-server")
	cmd.Dir, cmd.Env = a.home, append(os.Environ(), "HOME="+a.home)
	if usual := filepath.Join(a.home, a.harness.folder); a.folder != usual || os.Getenv(a.folderVar) != "" {
		cmd.Env = append(cmd.Env, a.folderVar+"="+a.folder) // in a session of another profile, the variable names that one's
	}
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
	silent := errors.New("Codex gave no answer") // the same each time, for the plan
	if err := s.send(map[string]any{"id": s.id, "method": method, "params": params}); err != nil {
		return silent
	}
	for {
		var got struct {
			ID     any
			Method string
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if err := s.out.Decode(&got); err != nil {
			return silent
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
