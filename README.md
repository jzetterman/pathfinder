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
| `stop` | Before the agent ends its turn | Runs the repo's `bin/check` if files changed in the checkout where the turn started. A failure sends the agent back, twice at most |
| `post-merge` | After `gh pr merge` | Updates your local main. Leaves it alone if that could lose or half-update a file |

A repo without `bin/check` or `bin/check-file` gets no checks. The checks run without
variables whose names look like credentials, such as `GH_TOKEN`. They do get the others, so
a password in `DATABASE_URL` stays visible to them.

The guard prevents accidents. It is **not a security boundary**: an agent that wants to
get past it can. If a hook itself fails, the call goes through.

## Settings

`~/.config/pathfinder/config.toml`. These are the defaults:

```toml
[guard]
force-push = true      # block pushes that replace commits on the server
private-keys = true    # block programs that show or copy a private key in ~/.ssh
paths = []             # more files and folders that agents may not open
root = "allow"         # sudo and its kind: "allow", "pkexec" (asks you in a dialog) or "block"
signing = false        # block commands that change how commits are signed
checkouts = false      # block branch switches in the main checkout, and changes to other repos' checkouts
banned-models = []     # a part of a model's name is enough: "mini" bans gpt-5-mini, not gemini
commit-text = false    # block em dashes and stock AI words in commits and pull requests

[hooks]
check = true           # bin/check and bin/check-file
sync-main = false      # update local main after a merge

# Your own rules, as many as you like
# [[guard.deny]]
# program = "terraform"
# reason = "Give me the command to run."
```

Each call that goes through shows you a mistake in the file. A setting that `pf` does not know changes nothing,
and the rest of the file applies. If the file is not valid TOML, or a value has the wrong
type, the defaults apply.

## Work on it

`bin/check` runs every check. It needs Go; [mise](https://mise.jdx.dev) installs the
right version. License: [MIT](LICENSE).
