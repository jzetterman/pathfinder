# Hooks

A hook is a command that an agent's program, the harness, runs at a fixed moment. A harness calls `pf hook NAME` and sends
the event as JSON on standard input.

| Name | When | What it does |
|---|---|---|
| `guard` | Before a tool call | Blocks a call that breaks a rule below |
| `post-edit` | After an edit | Runs the repo's `bin/check-file` on the changed files |
| `turn-start` | When you send a prompt | Records the state of the files, in a repo with `bin/check` |
| `stop` | Before the agent ends its turn | Runs the repo's `bin/check` if files changed in the checkout where the turn started. A failure sends the agent back, twice at most |
| `session-start` | When a session starts | Looks for newer [models](models.md), and tells you what changed. Can also update your local main |
| `post-merge` | After `gh pr merge` | Updates your local main. Leaves it alone if that could lose or half-update a file |

A repo without `bin/check` or `bin/check-file` gets no checks. The checks run without
variables whose names look like credentials, such as `GH_TOKEN`. They do get the others, so
a password in `DATABASE_URL` stays visible to them.

## Keep local main up to date

Two [settings](settings.md) do this, and both are off at first. `hooks.sync-main` updates your local main after an agent runs
`gh pr merge`. `hooks.sync-on-start` does so when a session starts, so it also gets what was merged on the website or on
another computer. It updates only the repo in which the session starts, also if that is in a worktree.

Both only move main forward to what is on `origin`. They leave it alone if it has commits of its own, or if its checkout has
changes, files that the update would replace, or a Git filter such as Git LFS. They also leave it alone if it is checked out
in a partial clone. Main is the default branch here, whatever its name is.

At the start of a session:

- You hear about it only when main moved or could not be updated.
- The session waits for it. `pf` gives up if the download takes longer than 5 seconds. An update of many files that takes
  longer than 15 seconds goes on in the background.
- Git and ssh cannot ask for a password. An SSH agent that asks you to approve each use, such as 1Password's, still does.
- Nothing happens if the harness says that it compacts, forks or reloads a session, since the agent is then in the middle of
  its work.
- Git uses the settings in the repo's `.git/config`, and some of those name a program to run. `git clone` never copies that
  file, but an archive can have one. Do not start an agent in a folder that you do not trust.

## What the guard blocks

Without any settings, it blocks two things: a force-push, and a program that shows or copies a private key in `~/.ssh`. A
blocked call gives the agent a reason that starts with "Blocked by pf", and the agent goes on without it. To see it, ask your
agent to run `git push --force --dry-run`.

If you have more than one [profile](profiles.md), it also keeps an agent in its own.

All other calls go through, also `sudo`, `rm -rf` and `git reset --hard`. There are more rules, which you turn on in the
[settings](settings.md):

- `guard.root` blocks `sudo` and its kind, or lets only `pkexec` through, which asks you in a dialog.
- `guard.paths` names more files and folders that agents may not open.
- `[[guard.deny]]` blocks a program by its name. It cannot block only some uses of a program, such as `git reset --hard`.
- `guard.signing`, `guard.checkouts`, `guard.banned-models` and `guard.commit-text` are for how you work with Git and models.

The guard also checks a command that another one starts, such as `sudo`, `env`, `sh -c`, `mise exec` or
1Password's `op run`. A program with a name such as `op-work` counts as a wrapper of `op`. It does not look inside the
tasks of `mise run`, `npm run` or `make`.

The guard prevents accidents. It is **not a security boundary**: an agent that wants to
get past it can. If a hook itself fails, the call goes through.
