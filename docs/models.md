# Models for delegated work

Agents hand work to other agents: a review, a hard problem, or something simple. `pf` picks the model
for each of these jobs, and moves to a new version by itself when your harness offers one.

```sh
pf models                                      # check for newer models, and show them
pf config set models.review "codex/sol high"   # the newest Sol that Codex has, with high effort
pf config set models.review codex/gpt-6.1-sol  # stay on this one
pf config set models.quick none                # no model: agents do that work themselves
```

## More than one reviewer

`review` can have several models. Then each of them does every review, side by side, and none sees what another found. Your
agent checks the findings and makes one list of them.

```sh
pf config set models.review "codex/sol high, claude/opus high"  # these two
pf config add models.review "grok/grok high"                    # one more; with one that is there, only its effort changes
pf config remove models.review grok/grok                        # take one out
```

- Each reviewer uses your quota, so two cost about twice as much as one.
- `auto` can be one of them: `auto, claude/opus high` is the one that `pf` picks, and Opus. If `pf` would pick Opus too, it
  reviews once, and `pf models` says so.
- A family moves to its new versions by itself. Only a model with a version, such as `codex/gpt-6.1-sol`, stays until you
  take it out.
- If one cannot review, for example because its quota is gone, your agent tells you, and uses the others.
- `pf` before 0.4.0 knows only one reviewer. If you go back to it with `pf rollback`, the plan tells you, and its `pf apply` and
  `pf models` stop with a message until you set one. The guard goes on with your other settings. If you edit the file by hand,
  write the reviewers as one text with commas, as `pf` does. A list with `[` and `]` works now, but an older `pf` cannot read a
  file with one, and then uses the defaults for all settings, also for the guard rules.

## When a review starts

After a substantial change, your agent asks if you want a review. To get one each time without the question:

```sh
pf config set reviews.start always              # in every project
pf config set --project reviews.start always    # only in the repo of this folder; ask turns it around
pf config get --project reviews.start           # what counts here
```

- The first change for a project also changes the text that your agents read, so run `pf apply` after it. `pf` tells you when.
- A project is a repo with all its worktrees. A submodule, or another repo inside it, is a project of its own.
- In the settings, `reviews.always-in` and `reviews.ask-in` hold the folders. One that is no repo counts for all projects in it,
  such as after `pf config add reviews.always-in ~/work`. The one closest to the main checkout decides. If you move a project, set
  it again.
- It counts in every [profile](profiles.md), also in one with its own `reviews.start`. Only a profile with its own lists needs its own
  choice, and `pf` says so.
- The choice is in your own settings. `pf` reads none from a repo, and the `peer-review` skill tells agents not to take one from
  there. That is an instruction, and no wall.
- With `models.review none`, no agent starts one.
- `pf` before 0.4.0 does not know these settings. If you go back to it with `pf rollback`, the plan tells you, and its `pf apply`
  and `pf models` stop with a message until you take the `[reviews]` part out of the file.
- The agent decides what is substantial. An agent that works for another agent starts no review.

## How pf picks

- The jobs are `hard`, `review` and `quick`. With `auto`, `pf` prefers Opus for hard work, Sol for reviews
  and Luna for quick work. It takes another one if you do not have that harness, and `pf models` says why. Grok
  comes last. Hermes and Pi get no jobs, since they can reach one model through several accounts. Antigravity gets one only
  if you [name it](#antigravity).
- A name without a version is a family, such as `opus` or `sol`. A job that names one
  stays in that family and that harness. `pf models` lists the families you have.
- The harness decides which account pays. A new version can cost more than the old one. `pf models` shows what a job
  used before, so you can go back to it.
- `pf` never goes back to an older version by itself, unless the harness retires the
  new one or cannot run it, or you ban it or ask for an effort that it does not have.
- It never changes the model of your own session, and it never picks one in `guard.banned-models`.
- `pf` reads the lists that Claude Code, Codex, Grok and T3 Code keep on your disk, and does not use the network. These
  files are not a public format. If one changes, the jobs keep the models that they have.
- Agents read the result in `~/.local/state/pathfinder/models.md`. Those of an added profile read it in
  `~/.local/state/pathfinder/models/NAME.md`, and `pf models --profile NAME` shows it.

### Antigravity

```sh
pf config add models.review "antigravity/neon high"
```

- Antigravity keeps no list of its models. `pf` reads the one that [T3 Code](t3-code.md) has, and follows new versions with it. Without
  T3 Code, name one model with its version, such as `antigravity/gemini-4-neon high`. `pf` cannot check that one.
- In T3 Code, your agent starts the review there, so turn Antigravity on under Providers. Elsewhere, it runs the command `agy`.
- Only the default profile has Antigravity. An added profile leaves that reviewer out, and uses the others.

`pf` checks when a session starts, and tells you there, once, when a job moved or a harness has a new family. A
run without a screen, such as `codex exec`, can be the one that gets the message. `pf models` always shows the
last move of each job and every family.

If an agent has no list of models yet, as right after you installed it, its jobs have no model. Use the agent once. `pf` finds
the list when the next session starts.

To stop the check at the start: `pf config set hooks.models off`. `pf` still checks on `pf apply` and `pf models`,
and when you change one of these settings.
