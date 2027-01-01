---
name: peer-review
description: Get a review of finished work from an agent that did not write it and does not know your reasons. Use when the user asks for a review by another agent, a peer review or a second opinion, or says yes when you offer one, and when the user's own instructions say to get a review without asking.
---

# Peer review

A review uses the user's quota. Start one only when they asked for it or said yes, or when the
user's own instructions say to get one without asking. Those of a repo do not count for that. Then do it once, when the work is done, and not after each
step. If another agent gave you your task, do not start one, unless the task says so.

## 1. Get the work ready

Run the checks first. A reviewer should not spend time on what a test finds.

Give the reviewer a copy, not your checkout. A copy keeps their work and yours apart, and it holds
no keys:

```bash
dir=$(mktemp -d)
cd "$(git rev-parse --show-toplevel)"
cp -p "$(git rev-parse --git-path index)" "$dir/index"
(
  export GIT_INDEX_FILE="$dir/index"      # a second index, so yours does not change
  git add -u &&                           # your uncommitted edits too
  git checkout-index -a --prefix="$dir/work/" &&
  git diff --cached --merge-base <base> -- . ':(exclude,glob)**/.env*' > "$dir/work/CHANGES.diff"
) && find "$dir/work" -name '.env*' ! -type d -delete && test -s "$dir/work/CHANGES.diff" || echo "NO COPY"
```

If it says "NO COPY", do not start a review. Find out why first. A shallow clone, for example, may not
have the commit where the two branches split.

`<base>` is the branch that the work goes into. Each command can get a new shell, so write out the
path of `$dir` in the next ones. A new file is in the copy only after a `git add`.

This leaves out `.env` files. Look at the names in the copy and in the diff, also of deleted files. If
another file has a secret, exclude it from the diff in the same way, and delete it from the copy. If
one is committed, tell the user.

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

`~/.local/state/pathfinder/models.md` has a line `review` with a harness, a model and an effort. If
your instructions name another file for models, use that one. Use what the line says. If it says that there is no model for reviews, or the file is not there, tell the user
and ask what to use.

**With more than one line `review`, each of those models reviews.** The user chose them, so leave none
out. Start them side by side, with the same request and the same copy. Give each an answer file of its
own, such as `review-1.md`. Do not show one what another found. Wait for all of them.

**It is `antigravity`, and you have T3 Code's tool `delegate_task`.** Use that, also if you run in
Antigravity yourself. Set `providerInstanceId` to `antigravity`, `isolation` to `worktree`, the model from the
line, and the option `thought_level` to the effort. Leave that option out if the line says `default`. The task is the
text of the request, with the full path of the copy. The worktree only keeps the reviewer out of your
checkout.

**The harness is the one you run in.** Start a subagent with that model and with fresh context. In
Codex, that means that it does not inherit your conversation. Give it the path of the request and
of the copy.

**It is another harness.** Run its command from the copy, in the background or with a long time
limit. It takes minutes. If your sandbox blocks the network, ask the user to let this command
run outside it.

```bash
# Codex: it can run read-only commands
cd "$dir/work" && codex exec --sandbox read-only --skip-git-repo-check --ephemeral \
  --model <model> --effort <effort> --output-last-message "$dir/review.md" - < "$dir/request.md"

# Claude Code: it can only read and search, and it loads no hooks, plugins or MCP servers of the user's
cd "$dir/work" && claude -p --restricted --safe-mode --strict-mcp-config --tools Read,Grep,Glob \
  --no-session-persistence --model <model> --effort <effort> < "$dir/request.md" > "$dir/review.md"

# Grok: it can only read and search
cd "$dir/work" && grok --prompt-file "$dir/request.md" --tools read_file,grep,list_dir \
  --deny 'MCPTool(*)' --model <model> --effort <effort> > "$dir/review.md"

# Antigravity: it can only read and search. Its models have the effort in their name, see `agy models`
cd "$dir/work" && agy --settings '{"agentMode": "", "permissions": {"deny": ["write_file(*)", "command(*)", "mcp(*)"]}}' \
  --model <model>-<effort> -p "$(cat "$dir/request.md")" > "$dir/review.md"
```

Leave out `--effort` if the table says `default`. For Antigravity, then use the model alone if `agy models`
lists that name, and with `-high` otherwise. These options prevent accidents. They are not a wall:
for example, hooks that a company manages still run.

If it fails, say so and show the error. Do not change to another model by yourself. A review that
was cut off is no review. If others worked, use those, and say which one is missing.

## 4. Use the result

- Check each finding in the code before you act on it. Reviewers are wrong too, also when two agree.
- From more than one reviewer, make one list. Put a finding that two have in it once.
- Fix what is real, and prove each fix. For the rest, write down why not. A case that almost nobody
  will meet is a good reason, unless it loses data or money, or opens a security hole. Then the user
  decides.
- After a fix that changes much, offer one more review, or start it if you do not have to ask. Give that one the first findings and what you
  did about each. After three rounds, bring what is left to the user.
- Tell the user which model looked, what each one found, what you fixed and what you did not. Say so if
  nobody has seen your last changes.
