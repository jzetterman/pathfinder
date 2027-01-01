# pathfinder

One setup for your coding agents: hooks, skills and rules for Antigravity, Claude Code, Codex, Grok, Hermes
and Pi, in one program called `pf`.

**Early.** Before version 1.0, any [release](https://github.com/jzetterman/pathfinder/releases) can
change how things work. So far `pf` adds its hooks, instructions and skills to Antigravity, Claude
Code, Codex, Grok, Hermes and Pi, takes them out again, runs the hooks, picks the models for delegated work, and changes its own
settings.

## Install

It needs Linux or macOS, on Intel or ARM. On Windows, use WSL2, and install the agents there too: `pf` does not count
one that is only in Windows.

```sh
curl -fsSL https://github.com/jzetterman/pathfinder/releases/latest/download/install.sh | sh
```

- The script puts one program in `~/.local/bin`, without root, and starts [`pf install`](#set-up). That shows its plan and
  waits for your yes. If you say no, only the program is there.
- Options go to `pf install`: `curl ... | sh -s -- --yes --harness claude`.
- If another program called `pf` is in that place, the script stops. The hooks of your agents need the place, so move
  the other one away first.
- The script checks the download against the checksums of the release. That finds a damaged file, not a bad release.
  GitHub also signs a record of the commit that built each file. To check it, download the file and
  run `gh attestation verify FILE --repo jzetterman/pathfinder`.
- Each release has its own copy of the script. For an older one, take the script from that release.
- `pf version` shows which one you have. `licenses.txt` in the release has the licenses of the libraries in it.
- To get a newer version, use [`pf upgrade`](#upgrade). The script can replace an older `pf` too, but `pf rollback` does
  not take that back.
- To take it all out: `pf uninstall`, then delete `~/.local/bin/pf` and `~/.config/pathfinder`, which has your settings and your own skills.

## Upgrade

```sh
pf upgrade            # get the newest release, show its plan, and do it after your yes
pf upgrade --check    # only say whether there is one
pf rollback           # bring the old one back
```

- `pf` downloads the new version and checks it against the checksums of the release. The new version then shows what
  it changes: hooks, instructions, skills, and the program itself, which goes last.
- `pf rollback` brings back the old program and all that the upgrade changed. It undoes the last run, so do it before
  another `pf apply` that changes something.
- If an upgrade is cut off, `pf apply` finishes it and `pf rollback` undoes it. Until then, your agents keep a `pf` that
  works.
- If you did not set up `pf`, an upgrade changes only the program.
- It also takes `--dry-run`, which downloads the new version to show the plan, and `--yes`.
- `pf` looks for a new version only when you run `pf upgrade`.

## Set up

```sh
pf install            # ask, show the plan, and do it after your yes
pf configure          # later: change one part of it
```

The first question is whether you want the recommended setup or to choose each part: harnesses, skills, guard rules
and models. Nothing is written before you say yes to the plan. From the plan you can still go back to the questions.

Options answer the questions for you. With any of these, `pf` asks only about the plan, and with `--yes` not even that:

```sh
pf install --yes                                       # the recommended setup
pf install --harness claude --no-skill full-stop
pf install --no-skill all --skill unslop,peer-review   # only these two; the order counts
pf install --guard root=pkexec,signing=on --model review="codex/sol high"
pf install --name Ada --timezone Europe/Paris          # for agents to read; also --style
pf install --t3                                        # also in T3 Code: Antigravity, and your profiles
pf install --set hooks.sync-main=on                    # any other setting
```

- `pf install` keeps what you do not mention. So you can run it again to change something. The
  wizard then starts from your settings.
- It saves only the choices that differ from what you have. If you take the recommended setup, there is
  no settings file, and you get the defaults of the version that you run.
- If you leave the harnesses as `pf` found them, it also sets up one that you install later, at the next `pf apply`.
- After the wizard, `pf` shows the command that makes the same choices on another machine. It leaves out
  what only the file can hold: `guard.deny`, and a list with a comma in one of its items.
- `pf configure` shows a menu: harnesses, skills, guard rules, agent instructions, models, T3 Code and
  [profiles](#profiles). Choose one, and after its
  questions you see the plan. `pf configure models` skips the menu. To change a
  second part too, go back from the plan: that always leads to the menu.
- `pf configure` takes the same options as `pf install`. After its questions, it shows the command that makes the same
  change.
- The wizard of `pf install` does not ask for your name, timezone and writing style. They are in `pf configure`, under
  agent instructions.
- `pf rollback` takes back what it did to the harnesses. Your settings stay.
- Set `ACCESSIBLE=1` for plain questions that a screen reader can read. There is no way back to an earlier question
  in that mode, other than from the plan. An empty answer keeps your name as it is; to take it out, use `--name=`.

## Add the hooks, instructions and skills

`pf install` and `pf configure` do this for you. After a change in the file, or with `pf config set`, use `pf apply`:

```sh
pf apply --dry-run    # show the plan
pf apply              # show it, ask, and do it
pf rollback           # undo the last apply
pf uninstall          # take out all that pf added
```

Each of them needs `--yes` when there is no terminal to ask in.

- Your own hooks and settings stay as they are, and yours come first.
- The plan names what changes, and what `pf` leaves because you changed it. It only counts the parts that are up to date
  already, and lists the files without a change at the end.
- If you changed or removed a hook of `pf`'s, its instructions or a skill, that stays the way you made it.
  `pf apply --overwrite claude/stop` puts that one back, and `claude-work/stop` does so in the profile `work`.
- `pf rollback` and `pf uninstall` leave your later changes to the file alone. If there are none, the
  file is the same as before, byte for byte. A file that `pf` made goes, unless you moved it since.
- `pf uninstall` also removes what `pf` keeps in `~/.local/state/pathfinder`, so there is no rollback
  of it. It keeps its notes on a file that it had to skip. Your settings and the program stay. A hook
  of `pf`'s that you changed stays too, and still calls the program.
- If you take a harness out of the settings, the next `pf apply` takes `pf`'s parts out of it,
  in each folder where it added them.
- If a run is cut off, the next command says so. The same command finishes it. `pf rollback` can also
  undo an apply or an uninstall that was cut off.
- `pf` keeps a copy of each file it changed in `~/.local/state/pathfinder`, to put it back. Only you
  can read it. It can hold keys, if your settings do.
- Harnesses can stay open. If an app saves one of these files in the same instant as `pf`, that save
  can be lost.
- A link stays a link. The plan names the real file behind it.
- A file that is not valid JSON is skipped, and the plan says why. A rollback also skips a link that
  moved since the last run. It then stays open: fix the file and run `pf rollback` again, or
  give up on that file with `pf rollback --forget`.
- If you point a link at another file, `pf uninstall` cleans up both.
- The hooks call `~/.local/bin/pf`. `pf apply` stops if that is a different program, because
  that could block every command of your agents.
- Codex runs a hook only after you approve it. When you say yes to the plan, `pf` approves its own hooks
  for you, through Codex, as the `/hooks` screen does. It approves nothing else: a hook of yours keeps
  the approval it had, also when it moves up because one of `pf`'s goes. A hook that you turned off in
  Codex stays off. If Codex does not answer, `pf` says so, and you approve them in `/hooks`.
- Grok also reads the hooks, instructions and skills in `~/.claude`. So for what `pf` has there, it adds nothing
  to Grok, and the plan says so. If you turned a part of that off in Grok, with `[compat.claude]` in its `config.toml` or
  with a variable such as `GROK_CLAUDE_HOOKS_ENABLED`, `pf` gives Grok that part. After a change there, run `pf apply`.
  If that `config.toml` is not valid, Grok reads nothing of Claude Code's, and `pf` gives it all three.
- In a folder that is new to Grok, it asks whether you trust it. Until you say yes, Grok runs no hooks there, so nothing
  is guarded or checked. A run with `grok -p` does not wait for that.
- Pi has no settings for hooks, so `pf` adds an extension, `~/.pi/agent/extensions/pathfinder`, that calls them. It
  checks what the agent does, not a command that you type yourself with `!`. A Pi that was open before needs `/reload`, and
  `pi --no-extensions` runs without the hooks.
- For Hermes, `pf` adds a plugin, `~/.hermes/plugins/pathfinder`, and its name to `plugins.enabled` in `config.yaml`. The
  rest of that file stays as it is. If `pf` cannot add the name safely, it says so, and you run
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
- For Antigravity, `pf` adds a plugin, `~/.gemini/config/plugins/pathfinder`, that calls the hooks. Your own `hooks.json` stays
  as it is.
  - It is tested with the command line, `agy` 1.6.3 and 1.6.5. The app and the IDE read the same folder, and are not tested.
  - Start a new session after `pf` adds the plugin.
  - If you turn it off with `agy plugin disable pathfinder`, it stays off, and `pf` says so.
  - While a subagent or a command in the background still works, `bin/check` waits for it. A server that the agent does not
    start as a daemon can hold the check back for as long as it runs.
  - Antigravity shows no messages of a hook. The agent gets them when your next turn starts, and is told to pass them on.
  - The guard does not check what a `run_workflow` script does.
  - In [T3 Code](#t3-code) it needs one more yes.
- `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `GROK_HOME`, `HERMES_HOME` and `PI_CODING_AGENT_DIR` count, as they do for the harnesses. If your `codex` command is
  a script that picks a folder itself, `pf` says so. Give `pf` that folder in `CODEX_HOME`. For a second account, use a
  [profile](#profiles) in place of these variables.

### T3 Code

[T3 Code](https://github.com/pingdotgg/t3code) starts Claude Code, Codex and Pi with your own folders, so what `pf` adds
works in its threads too. Only Antigravity gets a folder of its own there: with your instructions, and without your hooks
and most skills. `pf install --t3` adds the plugin to that folder too, with your chosen skills in it.

With `--t3`, the Claude Code and the Codex of each [profile](#profiles) that you added also get an entry in T3 Code, such as
`Claude Code (work)`. You choose one like any other agent there, and it uses the account of that profile. The wizard asks
about T3 Code when it is here, and you have Antigravity or a profile. Later, use `pf configure --t3`.

- `pf` changes only its own entries in T3 Code's settings. Name, color and the switch that turns one off are yours. If you
  delete one, `pf apply` puts it back. If you have an entry for that account already, `pf` adds none. If you copy
  one of `pf`'s, the copy starts through `pf` too, so both go when you remove the profile.
- The entries follow your settings, and not the last run. So `pf rollback` does not undo `--t3` for them. Use `--no-t3`.
- An entry starts the agent as `pf claude work` does, see [what keeps them apart](#what-keeps-them-apart). T3 Code's own
  variables for the agent stay. A variable that you add to the entry and that is about the account does not reach the agent.
  Put it in the agent's own settings.
- Grok gets no entry, since T3 Code 0.1.16 has it turned off for everybody.
- Antigravity and Pi start out turned off there. The plan says so, and you turn them on in T3 Code, under Providers.
- If you add a second Antigravity account in T3 Code, run `pf apply` after you first use it. Each account has its own folder.
- A skill that you changed, or have your own version of, stays out of the plugin. T3 Code itself passes on those
  in `~/.gemini/config/skills`.
- An entry in T3 Code with another home folder, such as a second Claude Code account, gets `pf`'s parts if that is the
  folder of a [profile](#profiles).
- If the plugin is gone from such a folder, `pf apply` puts it back, since T3 Code can make the folder anew.
- `pf install --no-t3` takes the plugin and the entries out again. `T3CODE_HOME` counts, as it does for T3 Code.
- It is tested with T3 Code 0.1.16 on Linux.

## Profiles

A profile is a second account of Claude Code, Codex or Grok on the same machine, such as one for work. Each agent in it
has a folder of its own, with its own sign-in, sessions and settings. If you have one account of each, you do not need this.

```sh
pf profile add work                              # show the plan, and make it after your yes
pf profile add work --harness claude --name Ada  # with the options of pf install, for what differs
pf claude work                                   # start Claude Code in it; also codex and grok
pf profile list
pf profile remove work                           # take pf's parts out; your sign-in and sessions stay
```

- You choose the name: small letters, digits and single hyphens, 40 characters at most. Do not take a word that you also type
  after the agent, such as `auth` or `exec`, since the first word is always the profile. To change a name, remove the profile
  and add it with the new one. Its folders stay under the old name.
- The first profile is called `default`. It stays in the usual folders, such as `~/.claude`. The one above gets
  `~/.claude-work`, `~/.codex-work` and `~/.grok-work`.
- You sign in once for each agent. `pf claude work` asks you the first time, and `pf claude work auth login` does only that.
- All words after the profile go to the agent, as in `pf codex work exec "run the tests"`. Without a profile, you get the
  default one. `pf claude default work` starts that one with the word `work`.
- `pf apply`, `upgrade`, `rollback` and `uninstall` work on all profiles in one run.
- If a folder such as `~/.claude-work` has something in it before the profile, `pf` asks before it uses it. It then adds its
  parts as it does in `~/.claude`, and keeps what was there for a rollback. Without questions, that takes `--existing`.
- `pf rollback` after an add or a remove also puts back the list of profiles. The other settings stay.
- Antigravity, Hermes and Pi have only the default profile.

What is in `~/.config/pathfinder` counts for every profile: `config.toml`, `AGENTS.md` and `skills`. For one profile, put the
same names in `~/.config/pathfinder/profiles/NAME`. `default` can have such a folder too.

```sh
pf config set --profile work guard.root block    # only at work
pf config get --profile work                     # what counts there
pf configure --profile work                      # the questions, for one profile
```

- The `config.toml` of a profile has only what differs. A list in it takes the place of the shared one. `t3` and `profiles` go
  in the shared file.
- The rules in the `AGENTS.md` of a profile come after the shared ones.
- A skill of a profile comes before a shared one with the same name.
- Codex and Grok read `~/.agents/skills` in every profile. So `pf` puts a skill there only when all profiles have the same one.
  The others go in the own folder of each agent, such as `~/.codex-work/skills`. What you put in `~/.agents/skills` yourself is
  there for all of them.
- Each profile has its own [models](#models-for-delegated-work), since two accounts can offer different ones.

Two profiles can share a file or a folder through a link. With one `CLAUDE.md` for both, `work` gets the rules and models of
`default`, and with one skills folder, `pf` leaves out the skills that only `work` has. The plan says so.

### What keeps them apart

This prevents accidents. It is not a security boundary: all profiles run as you, and can read the same disk.

- **A clean start.** `pf claude`, `pf codex` and `pf grok` leave out the variables of your shell that start with
  `ANTHROPIC_`, `CLAUDE_`, `CODEX_`, `GROK_`, `OPENAI_` or `XAI_`, since a key there can belong to the other account. If a
  profile needs one, put it in that agent's own settings, such as `env` in `~/.claude-work/settings.json`.
- **All agents in one profile.** In a session of `work`, a `codex` or `pi` that the agent starts gets the folder of `work` too. For
  Hermes and Pi, that one has no sign-in.
- **Nothing of Claude Code's in Grok.** Grok also reads `~/.claude` and `~/.cursor`, and lists the sessions of the other
  agents. `pf grok work` turns that off. For the plugins of Claude Code, `pf` sets `claude_compat.imported = true` in
  `~/.grok-work/config.toml`, and takes it out again with the profile. If you had `false` there, `pf` leaves it. Two
  things have no switch: Grok still knows the subagents in `~/.claude/agents`, and follows the `deny` rules in
  `~/.claude/settings.json`.
- **A guard rule.** An agent cannot start one of another profile, change the variables that name the folders, or hand work to
  an entry of another profile in T3 Code. It can still write to a thread that is there already,
  and `pf` does not check the `t3` command. `pf config set guard.profiles off` turns it off.
- **A message when one is gone.** If the guard or that setting of Grok's is not in the profile's files any more, `pf claude work`
  and `pf grok work` say so, and still start.

A plain `claude` still starts the default profile, but with all variables of your shell. `CLAUDE_CONFIG_DIR=~/.claude-work claude`
works too, but that is no clean start either, and it does not stop in your home folder.

In your home folder itself, an agent takes the folder of the default profile, such as `~/.claude`, for that of the project,
with the keys in it. So `pf claude work` stops there, and in a repo that is your whole home folder. Signing in works everywhere.
In T3 Code, `Claude Code (work)` stops there too. `Codex (work)` cannot, since one Codex serves all projects, so do not
use it for a project that is your home folder.

## Instructions

`pf` adds a short text to the file that a harness reads in every session: `CLAUDE.md` for Claude Code and
`AGENTS.md` for Codex, Grok and Pi, `SOUL.md` for Hermes, and `~/.gemini/GEMINI.md` for Antigravity. It tells agents how to work with you: lead with the answer, check before they say that something
works, ask before a merge or a deploy, keep secrets out of sight.

```sh
pf instructions                         # show the text
pf configure instructions               # answer questions about it: your name, timezone and writing style
pf configure --name Ada --timezone Europe/Paris --style "Write in British English."
pf configure --set instructions.enabled=off   # do without the text
```

- The text is one block between two marked lines. Your own text around it stays as it is, and the block tells
  agents to follow yours when the two disagree.
- Put rules for every harness in `~/.config/pathfinder/AGENTS.md`. `pf apply` adds them at the end of the block.
  That has to be a file of its own, not one that your `CLAUDE.md` or Codex's `AGENTS.md` links to.
- The text follows your [settings](#settings). With `guard.root = "pkexec"`, it tells agents to use `pkexec`. With
  `guard.force-push` off, it does not mention a force-push. When a setting changes the text, `pf` tells you to
  run `pf apply`.
- If two harnesses read one file through links, it gets one block. If your `CLAUDE.md` imports Codex's file
  with `@`, Claude Code reads the block twice. Then link one file to the other.
  The same goes for Grok if its `AGENTS.md` is a link to Codex's: link `~/.claude/CLAUDE.md` to that file too.
- Codex and Pi ignore `AGENTS.md` when they find an `AGENTS.override.md` next to it. The plan says so.
- Pi reads one file of its own: `CLAUDE.md` if there is no `AGENTS.md`. If you have only that one, the block goes in there.
- Hermes gives its subagents no `SOUL.md`, so the plugin gives them the block.
- The Gemini CLI also reads `~/.gemini/GEMINI.md`, so it gets the block too.

## Skills

A skill is a folder with instructions for one kind of work. An agent sees the names of its skills, and reads one when
the work calls for it.

| Skill | What it does | At first |
|---|---|---|
| `babysit-pr` | Follows a GitHub pull request through its checks and reviews, and fixes what is really wrong. Asked only to watch, it changes nothing. Needs `gh` | On |
| `blast-radius` | Finds what a change could break somewhere else, and proves the fact that makes it safe | On |
| `catch-up` | Picks an old thread up again, or proposes to drop it | On |
| `correct` | Turns mistakes that agents repeat into checks | On |
| `create-verification-skill` | Writes a skill for your project that drives the real app | On |
| `full-stop` | Takes a change to a pull request that is ready to merge, without asking on the way, and stops there. It pushes, opens the pull request and gets one review. Only when you say "full stop" | On |
| `peer-review` | Gets a review from an agent that did not write the work, with the model for [`review`](#models-for-delegated-work) | On |
| `unslop` | Takes the habits of AI writing out of text | On |
| `context7` | Looks up current docs with [Context7](https://context7.com). Sends the question to that service, and needs `npx` | Off |
| `rails-patterns` | Rails 8 defaults and idioms | Off |
| `active-record-patterns` | Models, queries and migrations in Rails | Off |
| `rspec-tdd` | Specs with RSpec and factory_bot | Off |

```sh
pf config set skills.rails-patterns on
pf config set skills.enabled off        # none of them
pf apply                                # add them, or take them out
```

- `pf`'s skills go to `~/.claude/skills` for Claude Code, to `~/.hermes/skills` for Hermes, and to `~/.agents/skills` for Antigravity, Codex, Grok and Pi. Other agents read
  that last folder too. With more than one [profile](#profiles), some go in the own folder of each agent.
- If you have a skill with the same name, yours stays and `pf` does not add its own. For Codex, `pf` also looks in the
  older `~/.codex/skills`, for Grok in `~/.grok/skills` and `~/.claude/skills`, for Pi in
  `~/.pi/agent/skills`, and for Antigravity in `~/.gemini/config/skills`. To take `pf`'s, rename or delete yours, and run `pf apply`.
- Antigravity, Codex, Grok and Pi share `~/.agents/skills`. So if `pf` sets up one of the others, Grok uses `pf`'s skill there, and not one
  of yours with the same name in `~/.claude/skills`.
- A skill that you changed is yours: `pf` does not update it any more. `pf apply --overwrite claude/unslop` puts
  `pf`'s back, and `pf rollback` undoes that. If you changed `pf`'s version by then, the
  rollback waits: move that one away, and run it again to get your older one.
- A review uses the quota of the account that runs it. Agents offer one, and start it only when you say yes, or when
  you ask for `full-stop`.
- Several are adapted from the work of others. Each of those has its license in its folder.

### Your own skills

Put a skill of your own in `~/.config/pathfinder/skills/NAME`, with a `SKILL.md` in it, and run `pf apply`. Every harness
that `pf` sets up then has it.

- Each harness gets a link to your folder and not a copy. So a change that you make there counts at once, without `pf apply`.
- They are all on, also when `skills.enabled` is off. That setting is about `pf`'s skills. To turn one of yours off,
  move it out of the folder and run `pf apply`. Its links go, and your files stay as they are.
- One with the name of a skill of `pf`'s takes its place. When you move yours out, `pf`'s comes back.
- If a harness already has a skill of yours with the same name in its own folder, that one stays there. Move it to
  `~/.config/pathfinder/skills` to have it everywhere.
- `pf` leaves out a folder without a `SKILL.md`, one with a name that starts with a dot, and one named `pathfinder`, since that
  is the name of `pf`'s extension.
- With `--t3`, the plugin for [T3 Code](#t3-code) has a copy, so there a change needs `pf apply`. The plugin can
  hold 100 files, all of them text, and the plan names a skill that does not go in. A script in it does not run by its name alone.
- `pf uninstall` takes out the links that `pf` made, and leaves your folder alone.

## Models for delegated work

Agents hand work to other agents: a review, a hard problem, or something simple. `pf` picks the model
for each of these jobs, and moves to a new version by itself when your harness offers one.

```sh
pf models                                      # check for newer models, and show them
pf config set models.review "codex/sol high"   # the newest Sol that Codex has, with high effort
pf config set models.review codex/gpt-6.1-sol  # stay on this one
pf config set models.quick none                # no model: agents do that work themselves
```

- The jobs are `hard`, `review` and `quick`. With `auto`, `pf` prefers Opus for hard work, Sol for reviews
  and Luna for quick work. It takes another one if you do not have that harness, and `pf models` says why. Grok
  comes last. Hermes and Pi get no jobs, since they can reach one model through several accounts. Antigravity gets none
  yet.
- A name without a version is a family, such as `opus` or `sol`. A job that names one
  stays in that family and that harness. `pf models` lists the families you have.
- The harness decides which account pays. A new version can cost more than the old one. `pf models` shows what a job
  used before, so you can go back to it.
- `pf` never goes back to an older version by itself, unless the harness retires the
  new one or cannot run it, or you ban it or ask for an effort that it does not have.
- It never changes the model of your own session, and it never picks one in `guard.banned-models`.
- `pf` reads the lists that Claude Code, Codex and Grok keep on your disk, and does not use the network. These
  files are not a public format. If one changes, the jobs keep the models that they have.
- Agents read the result in `~/.local/state/pathfinder/models.md`. Those of an added profile read it in
  `~/.local/state/pathfinder/models/NAME.md`, and `pf models --profile NAME` shows it.

`pf` checks when a session starts, and tells you there, once, when a job moved or a harness has a new family. A
run without a screen, such as `codex exec`, can be the one that gets the message. `pf models` always shows the
last move of each job and every family.

To stop the check at the start: `pf config set hooks.models off`. `pf` still checks on `pf apply` and `pf models`,
and when you change one of these settings.

## Hooks

A harness calls `pf hook NAME` and sends the event as JSON on standard input.

| Name | When | What it does |
|---|---|---|
| `guard` | Before a tool call | Blocks a call that breaks a rule below |
| `post-edit` | After an edit | Runs the repo's `bin/check-file` on the changed files |
| `turn-start` | When you send a prompt | Records the state of the files, in a repo with `bin/check` |
| `stop` | Before the agent ends its turn | Runs the repo's `bin/check` if files changed in the checkout where the turn started. A failure sends the agent back, twice at most |
| `session-start` | When a session starts | Looks for newer [models](#models-for-delegated-work), and tells you what changed |
| `post-merge` | After `gh pr merge` | Updates your local main. Leaves it alone if that could lose or half-update a file |

A repo without `bin/check` or `bin/check-file` gets no checks. The checks run without
variables whose names look like credentials, such as `GH_TOKEN`. They do get the others, so
a password in `DATABASE_URL` stays visible to them.

The guard also checks a command that another one starts, such as `sudo`, `env`, `sh -c`, `mise exec` or
1Password's `op run`. A program with a name such as `op-work` counts as a wrapper of `op`. It does not look inside the
tasks of `mise run`, `npm run` or `make`.

The guard prevents accidents. It is **not a security boundary**: an agent that wants to
get past it can. If a hook itself fails, the call goes through.

## Settings

They are in `~/.config/pathfinder/config.toml`. Edit the file, or let `pf` do it. Your comments stay, and
`pf` refuses a change that would lose one:

```sh
pf config get                      # every setting
pf config get guard.root           # one, for a script
pf config set guard.root pkexec
pf config set guard.paths '~/work/secrets,/etc/app'
```

`guard.deny` is the one setting that only the file can change. These are the defaults:

```toml
harnesses = ["auto"]   # each one that pf finds; or name them: "antigravity", "claude", "codex", "grok", "hermes", "pi"
profiles = []          # the names of added profiles, such as "work"
t3 = false             # also set up T3 Code: the plugin for Antigravity, and an entry for each profile

[instructions]
enabled = true         # add the text that agents read
name = ""              # yours; an empty line is left out
timezone = ""
style = ""             # how agents should write, in one line

[skills]
enabled = true         # off means none of pf's; your own in ~/.config/pathfinder/skills stay on
babysit-pr = true
blast-radius = true
catch-up = true
correct = true
create-verification-skill = true
full-stop = true
peer-review = true
unslop = true
context7 = false       # sends questions to a service
rails-patterns = false
active-record-patterns = false
rspec-tdd = false

[guard]
force-push = true      # block pushes that replace commits on the server
profiles = true        # keep an agent in the profile of its session; only with more than one
private-keys = true    # block programs that show or copy a private key in ~/.ssh, or in /mnt/c/Users/NAME/.ssh
paths = []             # more files and folders that agents may not open
root = "allow"         # sudo and its kind: "allow", "pkexec" (asks you in a dialog) or "block"
signing = false        # block commands that change how commits are signed
checkouts = false      # block branch switches in the main checkout, and changes to other repos' checkouts
banned-models = []     # a part of a model's name is enough: "mini" bans gpt-5-mini, not gemini
commit-text = false    # block em dashes and stock AI words in commits and pull requests

[hooks]
check = true           # bin/check and bin/check-file
sync-main = false      # update local main after a merge
models = true          # look for newer models when a session starts

[models]
hard = "auto"          # difficult work, and a second opinion
review = "auto"        # a review by an agent that did not write the work
quick = "auto"         # clear, mechanical work

# Your own rules, as many as you like
# [[guard.deny]]
# program = "terraform"
# reason = "Give me the command to run."
# except = ["codex"]   # the agents that may run it; without this line, none may
```

Each call that goes through shows you a mistake in the file. A setting that `pf` does not know changes nothing,
and the rest of the file applies. If the file is not valid TOML, or a value has the wrong
type, the defaults apply.

## Work on it

`bin/check` runs every check. It needs Go; [mise](https://mise.jdx.dev) installs the
right version. License: [MIT](LICENSE).
