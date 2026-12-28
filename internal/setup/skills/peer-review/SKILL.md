---
name: peer-review
description: Get a review of finished work from an agent that did not write it and does not know your reasons. Use when the user asks for a review by another agent, a peer review or a second opinion, or says yes when you offer one.
---

# Peer review

A review uses the user's quota, so start one only when they asked for it or said yes. If another
agent gave you your task, do not start one, unless the task says so.

## 1. Get the work ready

Run the checks first. A reviewer should not spend time on what a test finds.

Give the reviewer a copy, not your checkout. A copy keeps their work and yours apart, and it holds
no keys:

```bash
dir=$(mktemp -d)
mkdir "$dir/work"
rev=$(git stash create)                 # your uncommitted changes, without a change to your checkout
rev=${rev:-$(git rev-parse HEAD)}       # or the last commit, if there are none
git archive "$rev" | tar -x -C "$dir/work"
git diff <base>..."$rev" > "$dir/work/CHANGES.diff"
```

Each command can get a new shell, so write out the path of `$dir` in the next ones. New files are in
the copy only after a `git add`.

Look for files with secrets, such as `.env`, before anyone reads the copy. If there is one, delete
it from the copy, and make the diff again without it: add `-- . ':(exclude).env'`. If it is
committed, tell the user.

## 2. Write the request

Put it in `$dir/request.md`:

- Start with: "You work for another agent. Review this yourself. Start no other agent, and change
  no file."
- What the change must do, and the rules of the project that matter for it.
- Where to look: `CHANGES.diff`, and the full source next to it.
- What matters most here: correctness, lost data, security, or how it feels to use.
- The answer you want: a numbered list. For each finding, how bad it is, the file and line, the
  steps that cause it, and how likely it is. Then a verdict. "No findings" is a good answer, and
  nobody should invent one.

Do not explain why you wrote it this way, and do not name the weak spots you know. The reviewer
should look without your view of it.

## 3. Pick the reviewer

`~/.local/state/pathfinder/models.md` has a line `review` with a harness, a model and an effort.
Use these. If it says that there is no model for reviews, or the file is not there, tell the user
and ask what to use.

**The harness is the one you run in.** Start a subagent with that model and with fresh context. In
Codex, that means that it does not inherit your conversation. Give it the path of the request and
of the copy.

**It is the other harness.** Run its command from the copy, in the background or with a long time
limit. It takes minutes. If your sandbox blocks the network, ask the user to let this command
run outside it.

```bash
# Codex: it can run read-only commands
cd "$dir/work" && codex exec --sandbox read-only --skip-git-repo-check --ephemeral \
  --model <model> --effort <effort> --output-last-message "$dir/review.md" - < "$dir/request.md"

# Claude Code: it can only read and search, and it loads no hooks, plugins or MCP servers of the user's
cd "$dir/work" && claude -p --restricted --safe-mode --strict-mcp-config --tools Read,Grep,Glob \
  --no-session-persistence --model <model> --effort <effort> < "$dir/request.md" > "$dir/review.md"
```

Leave out `--effort` if the table says `default`. These options prevent accidents. They are not a wall:
for example, hooks that a company manages still run.

If it fails, say so and show the error. Do not change to another model by yourself. A review that
was cut off is no review.

## 4. Use the result

- Check each finding in the code before you act on it. Reviewers are wrong too.
- Fix what is real, and prove each fix. For the rest, write down why not. A case that almost nobody
  will meet is a good reason, unless it loses data or money, or opens a security hole. Then the user
  decides.
- After a fix that changes much, offer one more review. Give that one the first findings and what you
  did about each. After three rounds, bring what is left to the user.
- Tell the user which model looked, what it found, what you fixed and what you did not. Say so if
  nobody has seen your last changes.
