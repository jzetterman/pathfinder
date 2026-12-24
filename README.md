# pathfinder

One setup for your coding agents: hooks, skills and rules for Claude Code, Codex and
other harnesses, in one program called `pf`.

**Not ready to install.** So far this repo has the hooks. The installer comes next.

## Hooks

A harness calls `pf hook NAME` and sends the event as JSON on standard input.

| Name | When | What it does |
|---|---|---|
| `guard` | Before a tool call | Blocks a call that breaks a rule below |
| `post-edit` | After an edit | Runs the repo's `bin/check-file` on the changed files |
| `turn-start` | When you send a prompt | Records the state of the files |
| `stop` | Before the agent ends its turn | Runs the repo's `bin/check` if files changed. A failure sends the agent back, twice at most |
| `post-merge` | After `gh pr merge` | Updates your local main |

A repo without `bin/check` or `bin/check-file` gets no checks.

The guard prevents accidents. It is **not a security boundary**: an agent that wants to
get past it can. If a hook itself fails, the call goes through.

## Settings

`~/.config/pathfinder/config.toml`. These are the defaults:

```toml
[guard]
force-push = true      # block pushes that replace commits on the server
private-keys = true    # block opening or copying private keys in ~/.ssh
paths = []             # more files and folders that agents may not open
root = "allow"         # sudo and its kind: "allow", "pkexec" (asks you in a dialog) or "block"
signing = false        # block commands that change how commits are signed
checkouts = false      # block branch switches in the main checkout, and changes to other repos' checkouts
banned-models = []     # part of a model's name is enough, such as "mini"
commit-text = false    # block em dashes and stock AI words in commits and pull requests

[hooks]
check = true           # bin/check and bin/check-file
sync-main = false      # update local main after a merge

# Your own rules, as many as you like
# [[guard.deny]]
# program = "terraform"
# reason = "Give me the command to run."
```

If the file has a mistake, the defaults apply and each call shows you the error.

## Work on it

`bin/check` runs every check. It needs Go; [mise](https://mise.jdx.dev) installs the
right version. License: [MIT](LICENSE).
