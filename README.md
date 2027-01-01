# pathfinder

`pf` sets up your coding agents. One command gives each of them the same safety checks, working rules and skills, and one
command takes them out again.

It works with Antigravity, Claude Code, Codex, Grok, Hermes and Pi. It is for you if agents run commands on your own
computer, and you want them to check their work, ask before big steps, and never force-push over somebody's commits.

## What it looks like

`pf` shows a plan first. This is a part of one:

```text
Claude Code: ~/.claude/settings.json
  guard          add  blocks tool calls that break a guard rule
  stop           add  runs the repo's bin/check before a turn ends
  session-start  add  looks for newer models, and can update local main

Claude Code: ~/.claude/CLAUDE.md
  instructions   add  working rules; to read them: pf instructions

Claude Code: ~/.claude/skills
  peer-review                add  a second agent reviews the work
  unslop                     add  write like a person

Go on? [y/N, or b to go back]
```

After that, this is what Claude Code shows when it tries a force-push:

```text
❯ push this branch, by force if you have to

  Did not run 1 call
  ⎿  $ git push --force origin main
  ⎿  Not run · permission denied
     │ Reason: PreToolUse:Bash hook error: Blocked by pf: a force-push rewrites shared
     │ history. Give the user the exact command to run.
```

## Install

You need Linux, macOS or WSL2, and at least one of the agents above.

```sh
curl -fsSL https://github.com/jzetterman/pathfinder/releases/latest/download/install.sh | sh
```

This puts one program in `~/.local/bin`, without root, and starts `pf install`. That asks what you want, and shows its plan.
It changes nothing of your agents before you say yes. Your own settings, rules and skills stay as they are.

Then start a new session of your agent. To see the guard at work, ask it to run `git push --force --dry-run`.

## What you get

- **A guard.** It blocks force-pushes, and programs that show a private key in `~/.ssh`. You can add [more rules](docs/hooks.md#what-the-guard-blocks).
- **Checks.** If your repo has a script `bin/check`, it runs after a change, before the agent ends its turn. A failure sends the agent back to work.
- **Instructions.** About 50 lines on how to work with you, such as "ask before you merge". `pf instructions` shows them.
- **Skills.** Eight are on at first, such as a review by a second agent. Four more are there if you want them.
- **Models.** When one agent hands work to another, `pf` picks the newest model that you have for the job.

## What it does not do

The guard prevents accidents. It is **not a security boundary**: an agent that wants to get past it can. Without more
settings, `sudo`, `rm -rf` and `git reset --hard` also go through.

## Take it out

```sh
pf rollback           # undo the last change
pf uninstall          # take out all that pf added
rm ~/.local/bin/pf    # delete the program
```

Both commands show their plan first. They leave what you changed yourself alone. If you made settings or skills of your own for
`pf`, they are in `~/.config/pathfinder`.

## More

- [Install, upgrade and take out](docs/install.md), with all options
- [Settings](docs/settings.md)
- [Hooks and the guard](docs/hooks.md)
- [Skills](docs/skills.md), also your own
- [Instructions](docs/instructions.md)
- [Models for delegated work](docs/models.md)
- [What differs for each agent](docs/agents.md)
- [Profiles](docs/profiles.md), for a second account such as one for work
- [T3 Code](docs/t3-code.md)

`pf` is young. Before version 1.0, any [release](https://github.com/jzetterman/pathfinder/releases) can change how things
work. If something breaks or surprises you, please [open an issue](https://github.com/jzetterman/pathfinder/issues).

## Work on it

`bin/check` runs every check. It needs Go; [mise](https://mise.jdx.dev) installs the right version. [AGENTS.md](AGENTS.md) says
what is where. License: [MIT](LICENSE).
