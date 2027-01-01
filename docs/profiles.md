# Profiles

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

- The `config.toml` of a profile has only what differs. A list in it takes the place of the shared one, and `pf config add`
  starts from the shared one. `t3` and `profiles` go
  in the shared file.
- The rules in the `AGENTS.md` of a profile come after the shared ones.
- A skill of a profile comes before a shared one with the same name.
- Codex and Grok read `~/.agents/skills` in every profile. So `pf` puts a skill there only when all profiles have the same one.
  The others go in the own folder of each agent, such as `~/.codex-work/skills`. What you put in `~/.agents/skills` yourself is
  there for all of them.
- Each profile has its own [models](models.md), since two accounts can offer different ones.

Two profiles can share a file or a folder through a link. With one `CLAUDE.md` for both, `work` gets the rules and models of
`default`, and with one skills folder, `pf` leaves out the skills that only `work` has. The plan says so.

## What keeps them apart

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
