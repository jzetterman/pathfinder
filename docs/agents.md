# What differs for each agent

`pf` adds the same hooks, instructions and skills to each agent. But the agents do not all work the same way. This page has
what to know about each one.

| Agent | Hooks | Instructions | Skills |
|---|---|---|---|
| Antigravity | The plugin `~/.gemini/config/plugins/pathfinder` | `~/.gemini/GEMINI.md` | `~/.agents/skills` |
| Claude Code | `~/.claude/settings.json` | `~/.claude/CLAUDE.md` | `~/.claude/skills` |
| Codex | `~/.codex/hooks.json` | `~/.codex/AGENTS.md` | `~/.agents/skills` |
| Grok | `~/.grok/hooks/pathfinder.json` | `~/.grok/AGENTS.md` | `~/.agents/skills` |
| Hermes | The plugin `~/.hermes/plugins/pathfinder` | `~/.hermes/SOUL.md` | `~/.hermes/skills` |
| Pi | The extension `~/.pi/agent/extensions/pathfinder` | `~/.pi/agent/AGENTS.md` | `~/.agents/skills` |

If `pf` sets up Claude Code too, Grok gets most of this from `~/.claude`. See [Grok](#grok).

`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `GROK_HOME`, `HERMES_HOME` and `PI_CODING_AGENT_DIR` count, as they do for the
harnesses. If your `codex` command is a script that picks a folder itself, `pf` says so. Give `pf` that folder in
`CODEX_HOME`. For a second account, use a [profile](profiles.md) in place of these variables.

## Claude Code

It shows a blocked call as a "hook error". Those are its own words, and nothing broke. The text after it, which starts with
"Blocked by pf", is the reason.

## Codex

Codex runs a hook only after you approve it. When you say yes to the plan, `pf` approves its own hooks for you,
through Codex, as the `/hooks` screen does. It approves nothing else: a hook of yours keeps the approval it had, also
when it moves up because one of `pf`'s goes. A hook that you turned off in Codex stays off. If Codex does not answer,
`pf` says so, and you approve them in `/hooks`.

## Grok

- Grok also reads the hooks, instructions and skills in `~/.claude`. So for what `pf` has there, it adds nothing
  to Grok, and the plan says so. If you turned a part of that off in Grok, with `[compat.claude]` in its `config.toml` or
  with a variable such as `GROK_CLAUDE_HOOKS_ENABLED`, `pf` gives Grok that part. After a change there, run `pf apply`.
  If that `config.toml` is not valid, Grok reads nothing of Claude Code's, and `pf` gives it all three.
- In a folder that is new to Grok, it asks whether you trust it. Until you say yes, Grok runs no hooks there, so nothing
  is guarded or checked. A run with `grok -p` does not wait for that.

## Pi

Pi has no settings for hooks, so `pf` adds an extension, `~/.pi/agent/extensions/pathfinder`, that calls them. It
checks what the agent does, not a command that you type yourself with `!`. A Pi that was open before needs `/reload`,
and `pi --no-extensions` runs without the hooks.

## Hermes

For Hermes, `pf` adds a plugin, `~/.hermes/plugins/pathfinder`, and its name to `plugins.enabled` in `config.yaml`.
The rest of that file stays as it is. If `pf` cannot add the name safely, it says so, and you run
`hermes plugins enable pathfinder`.

- Start Hermes once before `pf apply`, so it can write its own files first.
- Hermes works in the background. After `pf` changes the plugin, run `hermes gateway restart`.
- Hermes stops a hook after 30 seconds. If `bin/check` takes longer than 25, `pf` asks the agent to run it itself.
  If Hermes gives up on the guard, it blocks the call. The guard gets 10 seconds, so keep `plugins.hook_callback_timeout`
  above that.
- Hermes asks for a check only after the agent changed a file with its file tools, not with a command.
- Only the guard runs when Hermes works on another machine or in a container: with a `terminal.backend` that is not
  `local`, or through **Execution on this computer** in Hermes Desktop. The checks would look at the wrong files.
- The guard sees the tools that an `execute_code` script calls, and nothing else that the script does.
- A plugin cannot show you a message. The agent gets it with your next prompt, and is told to pass it on.
- `hermes --safe-mode` and `--ignore-user-config` run without the hooks. So does another profile, until you run
  `HERMES_HOME=~/.hermes/profiles/NAME pf apply`. Leave `plugins.isolation` at `in_process`: in another process, the
  guard does not know the folder of your session.

## Antigravity

For Antigravity, `pf` adds a plugin, `~/.gemini/config/plugins/pathfinder`, that calls the hooks. Your own
`hooks.json` stays as it is.

- It is tested with the command line, `agy` 1.6.3 and 1.6.5. The app and the IDE read the same folder, and are not tested.
- Start a new session after `pf` adds the plugin.
- If you turn it off with `agy plugin disable pathfinder`, it stays off, and `pf` says so.
- While a subagent or a command in the background still works, `bin/check` waits for it. A server that the agent does not
  start as a daemon can hold the check back for as long as it runs.
- Antigravity shows no messages of a hook. The agent gets them when your next turn starts, and is told to pass them on.
- The guard does not check what a `run_workflow` script does.
- In [T3 Code](t3-code.md) it needs one more yes.
