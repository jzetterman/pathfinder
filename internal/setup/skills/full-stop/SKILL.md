---
name: full-stop
description: Take a change from its current state to an open pull request that is ready to merge, without asking on the way, and then stop without merging. Use only when the user asks for "full stop" as a request, not when they end a sentence with it for emphasis.
---

# Full stop

Adapted from Theo Browne's tstack `full-send` and `full-stop` (MIT, see LICENSE).

The user is not watching. They read what you wrote only after you stop. Own the work until there is
an open PR that passes the merge gate below. Then hand it over. Never merge.

## What the request allows

- Commit and push this task's branch, and open its PR.
- One review of the work, by each model that the user has for reviews, with its follow-ups. That uses the user's quota.
- The ways to test that a proof needs: run the app or a dev server, drive a browser or a simulator,
  take screenshots. The project's rules on how to test still apply.

It does not allow a merge, auto-merge, a push to the default branch, a force-push, a deploy, a change
to a live system, deleting data, changes outside the repo, or closing a PR. It does not answer an
approval question of the harness either.

## Steps

1. **Finish the change.** Make the smallest one that meets the goal. On the default branch, make a
   branch first. If there is a PR already, look at `gh pr view --json autoMergeRequest` before each
   push. If auto-merge is on, stop and ask: your push could make GitHub merge.
2. **Prove it.** See the next part. Run the repo's own checks.
3. **Get it reviewed** with the `peer-review` skill. Fix what is real, and prove each fix.
4. **Open the PR.** Follow the repo's way with titles. Start with the problem in plain words, then
   the fix, then how you proved it. Make it a real PR, not a draft.
5. **Watch it** with the `babysit-pr` skill until the checks are done and the comments are handled.
6. **Hand it over** when the merge gate passes.

If one of these skills is not there, do that step in your own way, and say so in the report. Do not end
your turn while a check runs, unless something will wake you when it ends.

## Proof

Proof is what you saw in this session: output, a reproduction, a screenshot. Take the most direct one:

- Reproduce the failure, make the fix, and see the same steps pass.
- Add one test that fails without the fix, if the repo has tests and none covers it.
- For something that a user sees, run the app and look. Tests with mocks do not prove it.

If you find no way to prove a change, ask the user.

## Merge gate

All of these are true for the latest commit:

- Your proof covers every change in the diff.
- The checks are green. If the repo has none, say so.
- Each finding is fixed, or declined with a reason.
- No person still asks for changes, and you read every comment, also those on lines.
- No required review is missing: `gh pr view --json reviewDecision` does not say `REVIEW_REQUIRED`.
- What the repo's `AGENTS.md` or `CLAUDE.md` asks before a merge is done, such as docs.
- The branch has the latest commits of the PR's base branch in it, and GitHub says that it can merge.
  Merge the base branch into yours. Often that is the default branch, but not for a release PR. Do
  not rebase a pushed branch.

## Hand over

Look at the PR itself once more: open, no draft, no auto-merge, the commit, the checks and the comments.
Start your report with one of these:

- **Ready to merge.** The gate passes.
- **Waits for an approval.** Only that is left.
- **Blocked.** What stops it, what you tried, and what you need.

Then the link, the commit, the proof, what the review found and what you did with it, each choice that
you made for the user, and what can still go wrong. Say that it is not merged.

## Asking

The user does not see a question in the middle of your text. Use the harness's question tool, such as
`AskUserQuestion` in Claude Code or `request_user_input` in Codex. Put everything in it: the link, what
blocks you, and the options with your choice first.

Ask only if you cannot go on: there is no proof, the gate cannot pass, the next step is not allowed
above, the goal is unclear in a way that changes the result, or another PR makes this one needless.
Decide the rest yourself, and list it in the report. Without a question tool, leave the PR open and
start your last message with the question.
