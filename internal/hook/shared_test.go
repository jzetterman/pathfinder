package hook_test

// The tests in this file hold for the hooks of the Python prototype of pf too. Run them on that script with
//
//	PF_TEST_HOOK=/path/to/agent-hooks go test ./internal/hook -run Shared
//
// Rules that pf changes on purpose have their tests in hook_test.go.

import (
	_ "embed"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// hookCommand is the program under test: pf, built once, or the prototype's script.
var hookCommand []string

// drives is the folder that the pf under test takes for the one with Windows' drives in WSL.
var drives string

func TestMain(m *testing.M) {
	os.Exit(func() int {
		if script := os.Getenv("PF_TEST_HOOK"); script != "" {
			hookCommand = []string{script}
			// A version manager's python3 needs the real home folder, so find the program itself.
			out, err := exec.Command("python3", "-c", "import sys; print(sys.executable)").Output()
			if err != nil {
				panic(err)
			}
			os.Setenv("PATH", filepath.Dir(strings.TrimSpace(string(out)))+":"+os.Getenv("PATH"))
			return m.Run()
		}
		dir, err := os.MkdirTemp("", "pf-test")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(dir)
		if dir, err = filepath.EvalSymlinks(dir); err != nil {
			panic(err)
		}
		pf := filepath.Join(dir, "pf")
		drives = dir + "/mnt"
		if out, err := exec.Command("go", "build", "-ldflags", "-X github.com/jzetterman/pathfinder/internal/wsl.Drives="+drives, "-o", pf, "../../cmd/pf").CombinedOutput(); err != nil {
			panic(string(out))
		}
		hookCommand = []string{pf, "hook"}
		return m.Run()
	}())
}

// strict turns on every rule that the prototype always has. The prototype does not read it.
const strict = `
[guard]
root = "pkexec"
signing = true
checkouts = true
commit-text = true
banned-models = ["haiku", "sonnet"]
paths = ["~/.config/op-dev"]
[[guard.deny]]
program = "op"
[hooks]
sync-main = true
`

const privateKey = "-----BEGIN OPENSSH PRIVATE KEY-----\nx\n"

// machine is a temporary home folder with a repo on main, which is the session's
// checkout. key and store are a private key and a listed folder; their names are the
// ones that the prototype has built in.
type machine struct {
	t                      *testing.T
	home, repo, key, store string
	env                    map[string]string
}

type obj = map[string]any

func newMachine(t *testing.T, config string) *machine {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &machine{t: t, home: home, repo: home + "/repo", key: home + "/.ssh/git-signing", store: home + "/.config/op-dev",
		env: map[string]string{"HOME": home, "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
			"PATH": home + "/fake-bin:" + os.Getenv("PATH"), "FAKE_PR_STATE": "MERGED", "PYTHONDONTWRITEBYTECODE": "1"}}
	m.write(home+"/.config/pathfinder/config.toml", config)
	m.write(m.key, privateKey)
	m.write(m.key+".pub", "ssh-ed25519 AAAA x\n")
	m.write(m.store+"/a", "x")
	// `gh pr view` prints FAKE_PR_STATE, or fails when it is empty.
	m.script(home+"/fake-bin/gh", "[ -n \"$FAKE_PR_STATE\" ] || exit 1\necho \"$FAKE_PR_STATE\"")
	m.git(home, "init", "-q", "-b", "main", m.repo)
	m.identity(m.repo)
	m.write(m.repo+"/a.txt", "one\n")
	m.commit(m.repo, "init")
	return m
}

func (m *machine) write(path, text string) {
	m.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) script(path, body string) {
	m.t.Helper()
	m.write(path, "#!/bin/sh\n"+body+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) environ() (out []string) {
	for k, v := range m.env {
		out = append(out, k+"="+v)
	}
	return out
}

func (m *machine) git(dir string, args ...string) string {
	m.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, m.environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		m.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (m *machine) identity(repo string) {
	m.git(repo, "config", "user.email", "t@example.com")
	m.git(repo, "config", "user.name", "T")
}

func (m *machine) commit(repo, message string) {
	m.t.Helper()
	m.git(repo, "add", ".")
	m.git(repo, "commit", "-qm", message)
}

type answer struct {
	code        int
	stdout, err string
}

// hook sends one event. The session's checkout is the repo unless the event says else.
func (m *machine) hook(name string, event obj, args ...string) answer {
	m.t.Helper()
	full := obj{"cwd": m.repo, "session_id": "s1"}
	for k, v := range event {
		full[k] = v
	}
	data, err := json.Marshal(full)
	if err != nil {
		m.t.Fatal(err)
	}
	return m.raw(string(data), append([]string{name}, args...)...)
}

func (m *machine) raw(stdin string, args ...string) answer {
	m.t.Helper()
	argv := append(append([]string{}, hookCommand...), args...)
	cmd := exec.Command(argv[0], argv[1:]...)
	var stdout, stderr strings.Builder
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = m.environ(), strings.NewReader(stdin), &stdout, &stderr
	if err := cmd.Run(); cmd.ProcessState == nil {
		m.t.Fatal(err)
	}
	return answer{cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()}
}

func (m *machine) guard(command string, args ...string) answer {
	m.t.Helper()
	return m.hook("guard", obj{"tool_name": "Bash", "tool_input": obj{"command": command}}, args...)
}

var exits = map[string]int{"allow": 0, "deny": 2}

func (m *machine) expect(want string, commands ...string) {
	m.t.Helper()
	for _, c := range commands {
		if got := m.guard(c); got.code != exits[want] {
			m.t.Errorf("want %s, got exit %d for %q\n%s", want, got.code, c, got.err)
		}
	}
}

func (m *machine) contains(text, part string) {
	m.t.Helper()
	if !strings.Contains(strings.ToLower(text), strings.ToLower(part)) {
		m.t.Errorf("%q is not in %q", part, text)
	}
}

// otherSession adds a second repo, which another session has on branch feat, with a
// linked worktree and links into it.
func (m *machine) otherSession() (other, linked string) {
	other, linked = m.home+"/other", m.home+"/linked"
	m.git(m.home, "clone", "-q", m.repo, other)
	m.git(other, "switch", "-qc", "feat")
	m.git(other, "worktree", "add", "-q", linked, "main")
	for _, dir := range []string{other + "/sub", m.home + "/deep/x", m.home + "/locked/sub"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			m.t.Fatal(err)
		}
	}
	for link, to := range map[string]string{m.repo + "/link": other + "/sub", m.home + "/jump": m.home + "/deep/x",
		m.home + "/gitlink": other + "/.git"} {
		if err := os.Symlink(to, link); err != nil {
			m.t.Fatal(err)
		}
	}
	os.Chmod(m.home+"/locked", 0)
	m.t.Cleanup(func() { os.Chmod(m.home+"/locked", 0o755) })
	return other, linked
}

//go:embed testdata/shared.json
var sharedCases []byte

func TestSharedCommands(t *testing.T) {
	var groups map[string]map[string][]string
	if err := json.Unmarshal(sharedCases, &groups); err != nil {
		t.Fatal(err)
	}
	for name, group := range groups {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t, strict)
			other, linked := m.otherSession()
			m.git(m.repo, "branch", "feat")
			// A remote branch that git checkout would make a local branch from.
			m.git(m.repo, "update-ref", "refs/remotes/origin/remote-only", "HEAD")
			m.write(m.repo+"/msg.txt", "Body with \u2014 dash\n")
			fill := strings.NewReplacer("${HOME}", "${HOME}", "{HOME}", m.home, "{REPO}", m.repo, "{OTHER}", other, "{LINKED}", linked,
				"{KEY}", ".ssh/git-signing", "{STORE}", ".config/op-dev")
			for want, commands := range group {
				for _, c := range commands {
					m.expect(want, fill.Replace(c))
				}
			}
		})
	}
}

func TestSharedCheckoutState(t *testing.T) {
	t.Parallel()
	m := newMachine(t, strict)
	other, linked := m.otherSession()
	m.contains(m.guard("git -C "+other+" switch main").stdout, "worktree add "+other+"-<branch>")
	m.contains(m.guard("git switch -c mine").stdout, "worktree add "+m.repo+"-<branch>")
	m.contains(m.guard("cd "+linked+" && git checkout -b z").stdout, "run that `cd` on its own")

	// A deleted file comes back from the index; that is not a switch.
	os.Remove(m.repo + "/a.txt")
	m.expect("allow", "git checkout a.txt", "git switch main")
	m.git(m.repo, "switch", "-q", "--detach")
	m.expect("deny", "git switch main")

	// The session's own submodule is free. A clone inside the checkout is another repo.
	m.git(m.repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", other, "vendor/sub")
	m.git(m.repo, "clone", "-q", other, "cloned")
	m.expect("allow", "git -C vendor/sub switch -c sub-feat")
	m.expect("deny", "git -C cloned switch -c nested", "cd vendor/sub && git checkout -b sub-two")
}

func TestSharedSessionCheckout(t *testing.T) {
	t.Parallel()
	m := newMachine(t, strict)
	other, _ := m.otherSession()
	bash := func(want, cwd, workdir, command string, args ...string) {
		t.Helper()
		input := obj{"command": command}
		if workdir != "" {
			input["workdir"] = workdir
		}
		if got := m.hook("guard", obj{"tool_name": "Bash", "cwd": cwd, "tool_input": input}, args...); got.code != exits[want] {
			t.Errorf("want %s, got %d for %q in %s %s\n%s", want, got.code, command, cwd, workdir, got.err)
		}
	}
	// Codex names a call's folder in workdir. The session's own worktree is free.
	tree := m.home + "/repo-wt"
	m.git(m.repo, "worktree", "add", "-q", tree, "-b", "wt")
	bash("allow", m.repo, tree, "git switch -c y", "--agent", "codex")
	bash("deny", m.repo, m.repo, "git switch -c y", "--agent", "codex")
	bash("deny", m.repo, other, "git switch -c y", "--agent", "codex")
	bash("deny", m.repo, m.repo+"/link", "cd .. && git switch main", "--agent", "codex")

	// Claude's shell moved into the other repo. The project is still the first one.
	m.env["CLAUDE_PROJECT_DIR"] = m.repo
	bash("deny", other, "", "git commit -m x")
	bash("allow", other, "", "git -C "+m.repo+" commit -m x")
	bash("deny", other, "", "cd "+m.repo+" && git commit -m x")
	bash("allow", other, "", "git commit -m x", "--agent", "codex") // a stray variable
}

func TestSharedFileTools(t *testing.T) {
	t.Parallel()
	m := newMachine(t, strict)
	patch := func(line string) obj { return obj{"command": "*** Begin Patch\n" + line + "\n+x\n*** End Patch"} }
	for _, c := range []struct {
		want  string
		input obj
	}{
		{"deny", obj{"file_path": m.key}},
		{"deny", obj{"path": "~/.ssh/git-signing"}},
		{"deny", obj{"file_path": m.store + "/new"}},
		{"deny", obj{"paths": []string{"/tmp/x", m.key}}},
		{"deny", patch("*** Add File: " + m.store + "/x")},
		{"deny", patch("*** Update File:\n*** Add File: " + m.store + "/x")},
		{"deny", obj{"patch": "*** Move File: a.txt -> " + m.store + "/x"}},
		{"deny", obj{"patch": "***Delete  File:" + m.store + "/a"}},
		{"allow", obj{"file_path": m.key + ".pub"}},
		{"allow", obj{"file_path": m.repo + "/a.txt", "content": m.key}},
		{"allow", patch("*** Add File: notes.txt")},
	} {
		if got := m.hook("guard", obj{"tool_name": "Read", "tool_input": c.input}); got.code != exits[c.want] {
			t.Errorf("want %s, got %d for %v", c.want, got.code, c.input)
		}
	}
}

func TestSharedModels(t *testing.T) {
	t.Parallel()
	m := newMachine(t, strict)
	for model, want := range map[string]string{"sonnet": "deny", "claude-haiku-5-5": "deny", "opus": "allow"} {
		if got := m.hook("guard", obj{"tool_name": "Agent", "tool_input": obj{"model": model, "prompt": "sonnet"}}); got.code != exits[want] {
			t.Errorf("%s: got %d", model, got.code)
		}
	}
	start := "env -u OP_SERVICE_ACCOUNT_TOKEN "
	m.expect("deny", start+"claude --model sonnet -p x", start+"codex exec -m claude-sonnet-5-5 x",
		start+"hermes -mhaiku -z x", start+"hermes chat -Qm=haiku -q x", start+"pi --mod haiku -p x")
	m.expect("allow", start+"codex exec 'Explain the flag -mhaiku and --model sonnet'", start+"claude --model opus -p haiku")
}

func TestSharedBadEventAllows(t *testing.T) {
	t.Parallel()
	m := newMachine(t, strict)
	if got := m.raw("not json", "guard"); got.code != 1 || got.stdout != "" {
		t.Errorf("got %+v", got)
	}
}

func TestSharedStop(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T, check string) *machine {
		m := newMachine(t, strict)
		if check != "" {
			m.script(m.repo+"/bin/check", check)
			m.commit(m.repo, "check")
		}
		return m
	}
	stop := func(m *machine, want int) answer {
		m.t.Helper()
		got := m.hook("stop", obj{})
		if got.code != want {
			m.t.Fatalf("want exit %d, got %+v", want, got)
		}
		return got
	}
	t.Run("an unchanged turn runs no check", func(t *testing.T) {
		m := setup(t, `echo ran >> "$HOME/runs"; exit 1`)
		m.hook("turn-start", obj{})
		stop(m, 0)
		if _, err := os.Stat(m.home + "/runs"); err == nil {
			t.Error("the check ran")
		}
	})
	t.Run("a failure blocks twice, then lets go", func(t *testing.T) {
		m := setup(t, `echo "lint: bad thing"; exit 3`)
		m.hook("turn-start", obj{})
		m.write(m.repo+"/a.txt", "two\n")
		first := stop(m, 2)
		m.contains(first.err, "lint: bad thing")
		m.hook("turn-start", obj{"prompt": first.err}) // Codex sends the block back as a prompt
		m.contains(stop(m, 2).err, "last automatic retry")
		m.contains(stop(m, 0).stdout, "still fails")
	})
	t.Run("a new prompt starts fresh", func(t *testing.T) {
		m := setup(t, "exit 1")
		m.hook("turn-start", obj{"prompt": "fix it"})
		m.write(m.repo+"/a.txt", "two\n")
		stop(m, 2)
		stop(m, 2)
		m.hook("turn-start", obj{"prompt": "now another thing"})
		m.write(m.repo+"/a.txt", "three\n")
		if got := stop(m, 2); strings.Contains(got.err, "last automatic retry") {
			t.Error("the count did not start again")
		}
	})
	t.Run("a pass runs once and sees no secrets", func(t *testing.T) {
		m := setup(t, `env > "$HOME/check-env"; echo x >> "$HOME/runs"`)
		m.hook("turn-start", obj{})
		m.write(m.repo+"/new.txt", "untracked\n")
		for _, name := range []string{"OP_SERVICE_ACCOUNT_TOKEN", "GH_TOKEN", "AWS_SECRET_ACCESS_KEY", "SSH_AUTH_SOCK",
			"RAILS_MASTER_KEY", "DB_PASS", "GITHUB_PAT", "STRIPE_KEY", "CODEX_API_KEY"} {
			m.env[name] = "hunter2"
		}
		m.env["KEEP_ME"] = "yes"
		stop(m, 0)
		stop(m, 0)
		runs, _ := os.ReadFile(m.home + "/runs")
		seen, _ := os.ReadFile(m.home + "/check-env")
		if string(runs) != "x\n" || strings.Contains(string(seen), "hunter2") || strings.Contains(string(seen), "GIT_CONFIG") {
			t.Errorf("runs %q, environment:\n%s", runs, seen)
		}
		m.contains(string(seen), "KEEP_ME=yes")
	})
	t.Run("git settings cannot hide a change", func(t *testing.T) {
		m := setup(t, "exit 1")
		m.write(m.repo+"/.gitattributes", "a.txt filter=hide\n")
		m.commit(m.repo, "attributes")
		m.git(m.repo, "config", "filter.hide.clean", "git show HEAD:a.txt")
		m.git(m.repo, "config", "diff.external", "true")
		m.hook("turn-start", obj{})
		m.write(m.repo+"/a.txt", "a real edit\n")
		stop(m, 2)
	})
	t.Run("outside git nothing happens", func(t *testing.T) {
		m := setup(t, "")
		for _, name := range []string{"turn-start", "stop"} {
			if got := m.hook(name, obj{"cwd": m.home}); got != (answer{}) {
				t.Errorf("%s: %+v", name, got)
			}
		}
	})
}

func TestSharedCheckFile(t *testing.T) {
	t.Parallel()
	m := newMachine(t, strict)
	m.script(m.repo+"/bin/check-file", `echo "bad: $*"; exit 1`)
	got := m.hook("post-edit", obj{"tool_name": "Edit", "tool_input": obj{"file_path": m.repo + "/a.txt"}})
	if got.code != 2 {
		t.Fatalf("got %+v", got)
	}
	m.contains(got.err, "bad: a.txt")
	if got := m.hook("post-edit", obj{"tool_name": "Edit", "tool_input": obj{"file_path": "/tmp/x"}}); got.code != 0 {
		t.Errorf("a file outside the repo: %+v", got)
	}
}

// merged makes a clone on a branch, whose origin/main then gets a commit. With tree,
// main is checked out in a linked worktree.
func (m *machine) merged(tree bool) (clone, head string) {
	origin := m.home + "/origin.git"
	clone = m.home + "/clone"
	m.git(m.home, "clone", "-q", "--bare", m.repo, origin)
	m.git(m.home, "clone", "-q", origin, clone)
	m.identity(clone)
	m.git(clone, "checkout", "-qb", "feature")
	if tree {
		m.git(clone, "worktree", "add", "-q", m.home+"/main-wt", "main")
	}
	m.write(m.repo+"/merged.txt", "merged\n")
	m.commit(m.repo, "merge")
	m.git(m.repo, "push", "-q", origin, "HEAD:main")
	return clone, m.git(m.repo, "rev-parse", "HEAD")
}

func (m *machine) afterMerge(clone, command string) string {
	m.t.Helper()
	got := m.hook("post-merge", obj{"cwd": clone, "tool_name": "Bash", "tool_input": obj{"command": command}})
	if got.code != 0 {
		m.t.Fatalf("got %+v", got)
	}
	return got.stdout
}

func TestSharedMerge(t *testing.T) {
	t.Parallel()
	for _, tree := range []bool{true, false} {
		m := newMachine(t, strict)
		clone, head := m.merged(tree)
		for _, name := range []string{"reference-transaction", "post-merge"} {
			m.script(clone+"/.git/hooks/"+name, `touch "$HOME/hook-ran"`)
		}
		m.contains(m.afterMerge(clone, "gh pr merge --squash 7"), "Synced local main")
		if got := m.git(clone, "rev-parse", "main"); got != head {
			t.Errorf("main is at %s, not %s", got, head)
		}
		if _, err := os.Stat(m.home + "/hook-ran"); err == nil {
			t.Error("a repo hook ran")
		}
		if _, err := os.Stat(m.home + "/main-wt/merged.txt"); tree && err != nil {
			t.Error(err)
		}
		m.env["FAKE_PR_STATE"] = "" // with no number, gh finds nothing once it is on main
		m.contains(m.afterMerge(clone, "gh pr merge --squash --delete-branch"), "already matches")
	}
}

func TestSharedMergeLeavesMainAlone(t *testing.T) {
	t.Parallel()
	m := newMachine(t, strict)
	clone, _ := m.merged(true)
	before := m.git(clone, "rev-parse", "main")
	for command, want := range map[string]string{
		"gh pr view 7": "", "gh pr merge --help": "",
		"false && gh pr merge 7":                                    "compound",
		"gh pr merge 7 -R someone/else":                             "someone/else",
		"gh pr merge https://github.com/other/repo/pull/5 --squash": "other/repo",
	} {
		if got := m.afterMerge(clone, command); want == "" && got != "" {
			t.Errorf("%s: %s", command, got)
		} else {
			m.contains(got, want)
		}
	}
	m.env["FAKE_PR_STATE"] = "OPEN"
	m.contains(m.afterMerge(clone, "gh pr merge 7 --auto"), "still open")
	m.env["FAKE_PR_STATE"] = "CLOSED"
	m.contains(m.afterMerge(clone, "gh pr merge 7"), "as CLOSED")
	m.env["FAKE_PR_STATE"] = ""
	m.contains(m.afterMerge(clone, "gh pr merge 7"), "could not confirm")
	m.env["FAKE_PR_STATE"] = "MERGED"
	m.git(clone, "config", "status.showUntrackedFiles", "no")
	m.write(m.home+"/main-wt/new.txt", "another session's file\n")
	m.contains(m.afterMerge(clone, "gh pr merge 7"), "uncommitted changes")
	os.Remove(m.home + "/main-wt/new.txt")
	if got := m.git(clone, "rev-parse", "main"); got != before {
		t.Error("main moved")
	}
	m.git(m.home+"/main-wt", "commit", "-q", "--allow-empty", "-m", "local only")
	before = m.git(clone, "rev-parse", "main")
	m.contains(m.afterMerge(clone, "gh pr merge 7"), "not synced")
	if got := m.git(clone, "rev-parse", "main"); got != before {
		t.Error("a main with its own commits moved")
	}
}
