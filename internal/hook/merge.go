package hook

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jzetterman/pathfinder/internal/shell"
)

// mergeValueFlags are the flags of `gh pr merge` that take a value, so the pull request
// is the first other word.
var mergeValueFlags = []string{"--author-email", "--body", "--body-file", "--match-head-commit", "--repo", "--subject",
	"-A", "-F", "-R", "-b", "-t"}

// postMerge fast-forwards the session repo's local main after `gh pr merge`. It writes
// only when GitHub says the pull request merged. Anything else gets a note at most.
func (h *Hook) postMerge(e Event) Result {
	command, ok := e.command()
	if !h.cfg.Hooks.SyncMain || !ok || !strings.Contains(command, "merge") {
		return Result{}
	}
	script := shell.Parse(command)
	at := slices.IndexFunc(script.Commands, func(c shell.Command) bool {
		return c.Program == "gh" && len(c.Args) > 1 && c.Args[0] == "pr" && c.Args[1] == "merge"
	})
	root := repoRoot(e.workdir())
	if at < 0 || root == "" {
		return Result{}
	}
	selector, repo, help := mergeArguments(script.Commands[at].Args[2:])
	if help {
		return Result{}
	}
	if merge := script.Commands[at]; repo == "" {
		if !merge.Cleared && !slices.Contains(merge.Unset, "GH_REPO") {
			repo = os.Getenv("GH_REPO")
		}
		for _, v := range merge.Vars {
			if v.Name == "GH_REPO" {
				repo = v.Value
			}
		}
	}
	if strings.Contains(selector, "/pull/") {
		repo, _, _ = strings.Cut(selector, "/pull/")
	}
	if len(script.Commands) > 1 {
		return note("You ran gh pr merge inside a compound command, so nothing was synced. Confirm the merge, then sync " +
			"that repo's local main yourself.")
	}
	if repo != "" && !sameRepo(repo, root) {
		return note("The merge was in " + repo + ", not in this session's repo, so nothing was synced. If you keep a " +
			"clone of it, sync its local main yourself.")
	}
	switch state := pullState(root, selector); state {
	case "MERGED":
		text, err := syncMain(root, true)
		if err != nil {
			text = "Could not sync the default branch after the merge: " + err.Error() + ". Sync it yourself."
		}
		return note(text)
	case "OPEN":
		return note("The pull request is still open, so local main was not synced. Sync it after the merge lands.")
	case "":
		// Without a number, `gh pr merge --delete-branch` has already moved to main and
		// pulled it, so gh finds no pull request. Say so when main matches.
		if selector == "" {
			if text, err := syncMain(root, false); err == nil && text != "" {
				return note(text)
			}
		}
		return note("Could not confirm the merge with gh, so local main was not synced. Check the pull request, then " +
			"sync local main yourself.")
	default:
		return note("GitHub reports the pull request as " + state + ", so local main was not synced.")
	}
}

func note(text string) Result {
	if text == "" {
		return Result{}
	}
	return Result{Stdout: encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PostToolUse", "additionalContext": text}})}
}

// mergeArguments gives the pull request and the repo that `gh pr merge` names.
func mergeArguments(args []string) (selector, repo string, help bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			return "", "", true
		case (arg == "-R" || arg == "--repo") && i+1 < len(args):
			repo = args[i+1]
		case strings.HasPrefix(arg, "--repo="):
			repo = strings.TrimPrefix(arg, "--repo=")
		case strings.HasPrefix(arg, "-R"):
			repo = strings.TrimPrefix(arg[2:], "=")
		}
		if slices.Contains(mergeValueFlags, arg) {
			i++
		} else if !strings.HasPrefix(arg, "-") && selector == "" {
			selector = arg
		}
	}
	return selector, repo, false
}

var (
	scheme    = regexp.MustCompile(`(?i)^(?:[a-z]+://)?(?:[^@/]+@)?`)
	gitSuffix = regexp.MustCompile(`(?i)(?:\.git)?/?$`)
)

// sameRepo reports whether repo, as [HOST/]OWNER/REPO or a URL, is root's origin.
// GitHub ignores case.
func sameRepo(repo, root string) bool {
	origin, err := gitLine(root, "config", "--get", "remote.origin.url")
	if err != nil {
		return false
	}
	clean := func(s string) string {
		s = gitSuffix.ReplaceAllString(scheme.ReplaceAllString(s, ""), "")
		return strings.ToLower(strings.Replace(s, ":", "/", 1))
	}
	want := clean(repo)
	if strings.Count(want, "/") == 1 {
		want = "github.com/" + want
	}
	return clean(origin) == want
}

// pullState is the pull request's state on GitHub, or "" when gh cannot tell.
func pullState(root, selector string) string {
	args := []string{"pr", "view"}
	if selector != "" {
		args = append(args, selector)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", append(args, "--json", "state", "--jq", ".state")...)
	cmd.Dir = root
	cmd.Env = slices.DeleteFunc(cleanEnv(), func(kv string) bool { return strings.HasPrefix(kv, "GH_REPO=") })
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// usesFilter reports whether a file in one of the commits can go through a Git filter:
// one that .gitattributes, the clone's own attributes or the user's attributes name.
func usesFilter(root string, commits ...string) bool {
	args := append([]string{"grep", "-qE", `(^|[[:space:]])filter=`}, commits...)
	if _, err := git(root, append(args, "--", ":(glob)**/.gitattributes")...); err == nil {
		return true
	}
	own, _ := gitLine(root, "rev-parse", "--git-path", "info/attributes")
	users, err := gitLine(root, "config", "--type=path", "--get", "core.attributesFile")
	if err != nil {
		config := os.Getenv("XDG_CONFIG_HOME")
		if config == "" {
			config = os.Getenv("HOME") + "/.config"
		}
		users = config + "/git/attributes"
	}
	return slices.ContainsFunc([]string{own, users}, func(path string) bool {
		data, err := os.ReadFile(abs(path, root))
		return err == nil && strings.Contains(string(data), "filter=")
	})
}

// syncMain fast-forwards the local default branch to origin's and says what it did. A
// checkout of that branch with uncommitted or untracked files is left alone. With
// write false it changes nothing, and only reports a branch that already matches.
func syncMain(root string, write bool) (string, error) {
	branch := "main"
	if head, err := gitLine(root, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		_, branch, _ = strings.Cut(head, "/")
	}
	if write {
		// An empty --refmap ignores remote.origin.fetch, which could name a local branch.
		if _, err := gitEnv(cleanEnv(), 60*time.Second, root, "fetch", "--quiet", "--refmap=", "origin",
			"+refs/heads/"+branch+":refs/remotes/origin/"+branch); err != nil {
			return "", err
		}
	}
	remote, err := gitLine(root, "rev-parse", "refs/remotes/origin/"+branch)
	if err != nil {
		return "", err
	}
	local, err := gitLine(root, "rev-parse", "--verify", "refs/heads/"+branch)
	if err != nil {
		return "", nil // no local copy to keep in step
	}
	at := " (" + clip(remote, 7) + ")."
	if local == remote {
		return "Local " + branch + " already matches origin/" + branch + at, nil
	}
	if !write {
		return "", nil
	}
	if _, err := git(root, "merge-base", "--is-ancestor", local, remote); err != nil {
		return "Local " + branch + " has commits that are not on origin/" + branch + ", so it was not synced. Tell the " +
			"user before you touch it.", nil
	}
	list, err := git(root, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	checkout := ""
	for block := range strings.SplitSeq(list, "\n\n") {
		if strings.Contains(block+"\n", "\nbranch refs/heads/"+branch+"\n") {
			first, _, _ := strings.Cut(block, "\n")
			checkout = strings.TrimPrefix(first, "worktree ")
		}
	}
	if checkout == "" {
		_, err = git(root, "update-ref", "refs/heads/"+branch, remote, local)
	} else {
		// A filter such as Git LFS's may need a sign-in, and one that fails leaves the
		// files half updated.
		if usesFilter(root, local, remote) {
			return "Local " + branch + " is checked out at " + checkout + ", and its files go through a Git filter, such " +
				"as Git LFS, so it was not synced. If that checkout is yours, run git pull --ff-only there.", nil
		}
		// The untracked files are asked for, so status.showUntrackedFiles=no cannot hide
		// one. status does not list ignored files; merge stops before it replaces one.
		changed, statusErr := gitEnv(scriptEnv(), 30*time.Second, checkout, "status", "--porcelain", "--untracked-files=normal")
		if statusErr != nil {
			return "", statusErr
		}
		if strings.TrimSpace(changed) != "" {
			return "Local " + branch + " is checked out at " + checkout + " with uncommitted changes, so it was not " +
				"synced. If that checkout is yours, sync it after you commit. If not, leave it alone and tell the user " +
				"that its " + branch + " is behind origin/" + branch + ".", nil
		}
		_, err = gitEnv(scriptEnv(), 60*time.Second, checkout, "merge", "--ff-only", "--no-squash", "--no-overwrite-ignore", "--quiet", remote)
	}
	if err != nil {
		return "", err
	}
	return "Synced local " + branch + " to origin/" + branch + at, nil
}
