---
name: catch-up
description: Get the user back into an old thread. Check whether its work is still needed, then either propose dropping it or bring it up to date and summarize where it stands. Use when the user says "catch up" or "catch me up".
---

# Catch up

Adapted from Theo Browne's tstack `catch-up` (MIT, see LICENSE).

Get the user back into flow on an old thread with little effort on their part, or clear the
thread out if its work is no longer needed.

A "catch up" request lets you merge the base into this thread's PR branch and push it.
Closing a PR or issue, commenting on anyone's PR, and merging the PR wait for the user's
go (see 2A). Never force-push: give the user the command to run. Never merge or close a
teammate's PR.

## 1. Check if the work is still needed

Fetch `origin`. Check against live GitHub and the current default branch:

- Was our PR already merged or closed?
- Does the problem still exist on the default branch, or was it fixed, removed, or
  made obsolete by newer code?
- Is a teammate further along, with a merged fix or a further-along open PR?
- Is it still worth the user's attention?

Choose **DROP** only when the evidence is clear. Choose **CONTINUE** when the work is
still needed or the call is close.

## 2A. DROP: propose, then close and clean up

1. **Propose.** Show the user the evidence in two or three lines and list what you will do:
   which PRs and issues you will close, which comment you will post, and what you will
   clean up. Wait for their go.
2. **Close.** Close this thread's open PRs and the obsolete issues we opened, each with
   a one-line reason. If you close ours in favor of a teammate's open PR, leave the
   shared issue open for their PR to close.
3. **Notify.** If you closed ours in favor of a teammate's open PR, comment on theirs.
   Link ours, say it was closed in favor of theirs, and ask them to say so if
   theirs won't merge.
4. **Clean up.** Stop the processes and resources this task started (dev servers,
   watchers, tunnels, preview processes, temp databases or branches) by their recorded
   handle only: task ID, PID after you check its command line, database or branch
   name. Never stop one by port, process name or pattern. Leave shared data, things
   with no recorded handle, and the user's uncommitted files alone, and list them. In T3
   Code, call `unwatch_pull_request` if you watch the PR.
5. **Settle.** If every close and comment worked, call `t3_thread_organize` with
   `settle` as your last tool call when in T3 Code, then post a short receipt. If any
   step failed, report what blocked it and leave the thread unsettled.

## 2B. CONTINUE: update and explain

1. **Update the branch.**
   - Read the base-branch changes since the branch split off. Look for conflicts in
     meaning: changed APIs or rules, deleted or moved paths. A clean merge does not
     prove the change still fits.
   - If the goal still holds but the code no longer fits, stop before you push. Name
     the smallest credible rewrite in the summary.
   - With no PR yet, merge the fresh base into a clean local branch and run the checks
     below, but do not push it unless the user asks. Leave uncommitted edits alone.
   - Otherwise merge the fresh base into the PR branch. Do not rebase a pushed branch,
     since that needs a force-push. If only a rebase will do, give the user the exact
     command. If the worktree has the user's uncommitted edits, leave them alone: make
     a temporary worktree detached at the branch head, merge there, and push with
     `git push origin HEAD:<branch>`.
   - Confirm the PR's own diff (`git diff <base>...HEAD`) still makes the same change
     as before the merge. Run `bin/check` when the repo has one, plus focused checks
     for the touched area. Then push.
2. **Explain.** Leave the thread unsettled. Write a summary the user can read in 15
   seconds, in plain words, with no commit logs or diff play-by-play:
   - **What this is:** one sentence on the problem and why it still matters.
   - **Where it's at:** the PR or issue link, what is built, the update status, and
     live CI and review state.
   - **What's left:** one to three bullets on real blockers or remaining work.
   - **Next step:** one concrete action or a single decision, with your
     recommendation first.
