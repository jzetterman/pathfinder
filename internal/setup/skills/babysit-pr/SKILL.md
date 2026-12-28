---
name: babysit-pr
description: Follow a GitHub pull request through its checks and reviews, fix what is really wrong, and keep it ready to merge. Use when the user asks to watch, monitor or babysit a PR.
---

# Babysit a PR

Adapted from Theo Browne's tstack `babysit-pr` (MIT, see LICENSE).

The request lets you push fixes to the PR's branch. It does not let you merge, force-push,
or close the PR. Only the agent that owns the PR watches it. If another agent gave you
your task, hand back the PR link, the head commit and the state of the checks.

## Wait for the checks

In T3 Code, call `watch_pull_request` and end your turn. It also wakes you for comments
and conflicts. Everywhere else, run one command in the background, or with the longest
time limit that your shell allows:

```bash
gh pr checks <pr> --watch --fail-fast
```

It ends when every check has finished, or at the first failure. Never write your own loop
around `sleep`: all your agents share one GitHub rate limit.

- **Right after a push** it can say "no checks reported", or show the checks of the commit
  before. Compare `gh pr view <pr> --json headRefOid` with your own commit, and start it
  again after a short wait.
- **A repo without checks** has nothing to wait for. The output of its own check command
  is your proof.
- **It does not see comments.** Read them each time it ends, and again before you hand over.
- **A cancelled check** did not fail. Read why. When no machine was free, run it again with
  `gh run rerun <run> --failed`.

If GitHub refuses calls, look at `gh api rate_limit` and wait until the time it gives.

## Read what people wrote

```bash
gh pr view <pr> --comments                                        # the conversation
gh api 'repos/{owner}/{repo}/pulls/<pr>/comments' --paginate      # comments on lines
```

Read each one that nobody answered, whatever its age, and compare it with the code as it is
now.

## Fix what is real

- Use only results for the latest commit. For a failure, read `gh run view <run>
  --log-failed` before you change anything.
- Prove a finding in the code before you act on it. Reviewers, people and bots, can be wrong.
- Tell a broken test from a broken machine. Do not change code to get past the second one.
- Keep the PR as small as its goal. Fix bugs in the case it is meant for. Decline extra tests,
  guards for cases that do not happen, and small speed gains, each with a reason.
- Run the repo's own checks before each push, and then wait again.

Show the user the replies that you would post, unless they told you to answer reviewers.
Lead with the conclusion, and name the code or the check that shows it.

## Keep it ready to merge

`gh pr view <pr> --json mergeable,mergeStateStatus` shows whether it is behind the base
branch or has conflicts. Merge the base branch into it. Do not rebase a pushed branch, since
that needs a force-push. If only a rebase will do, give the user the command.

If another PR makes this one needless, say so and stop. Closing it is the user's choice.

## Hand over

The PR is ready when the checks of the latest commit are green, every comment is fixed or has
an answer, and there is no conflict. Say so with the link and the commit, and name what you
declined. Merge only if the user asked for it in this task. Then look at the PR once more just
before, and merge the commit that you checked:
`gh pr merge <pr> --match-head-commit <commit>`, with the merge method that the repo uses.
