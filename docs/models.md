# Models for delegated work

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

If an agent has no list of models yet, as right after you installed it, its jobs have no model. Use the agent once. `pf` finds
the list when the next session starts.

To stop the check at the start: `pf config set hooks.models off`. `pf` still checks on `pf apply` and `pf models`,
and when you change one of these settings.
