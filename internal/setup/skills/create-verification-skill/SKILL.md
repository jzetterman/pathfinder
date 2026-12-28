---
name: create-verification-skill
description: "Generate a project-local verification skill that drives the app the way a user does, for any language, framework, or platform. Use for /create-verification-skill, \"make a control skill for this repo\", \"make a driver skill for this repo\", or when a project has no scripted way to prove UI, CLI, or service behavior."
---

# Create a verification skill

Adapted from Lauren Tan's pstack, via Michael Denyer's pstack-claude (MIT, see LICENSE).

Every serious project needs a scripted way to drive the real app and prove behavior:
launch it, use a feature the way a user would, and capture evidence. This skill writes
that as a project skill at `.claude/skills/verify/`, tailored to the repo. Name it
`verify`. At the repo root, a project skill by that name replaces Claude Code's bundled
`/verify`, which only the user can invoke, so every workflow that names the driver skill
can call the project one. In a monorepo, write it in the touched package directory
instead. You write it for the next agent, not for a human: an agent that has never seen
the app will read it cold, mid-task.

## 1. Interview the repo, not the user

Answer these from the codebase. Ask the user only what you cannot observe:

- **Surface:** what does a user touch? A web UI, a CLI or TUI, a desktop app, an API, a
  mobile app, a library? Pick the primary one and note the rest.
- **Run:** how does the app start locally? Prefer the repo's own dev command
  (`bin/dev`, package scripts, Makefile, README). Note ports, env vars, seed data, auth.
- **Drive:** how can an agent use it programmatically? Existing harnesses first: system
  specs, Playwright or Cypress, expect scripts, curl-able endpoints, a debug port. Only
  then pick a generic recipe: a browser for web, a tmux or PTY harness for CLI and TUI,
  plain HTTP for services.
- **Observe:** what evidence can you capture? Screenshots, terminal transcripts,
  response bodies, logs, exit codes, database state.
- **Isolate:** can two instances run side by side (ports, data dirs, databases)? If not,
  say so in the generated skill. Refusing to drive a shared instance beats corrupting
  the user's session.

If the checkout does not build or start as is, fix that first or report it precisely.
A skill written against a broken base teaches wrong steps. When an unrelated missing
asset blocks startup, the generated skill may create it, marked as verification
scaffolding, and remove it in cleanup.

## 2. Generate the skill

Write `.claude/skills/verify/SKILL.md` with YAML frontmatter: `name: verify` and a
`description` that names the app, the surface, and when to use it. Without frontmatter
the skill never registers. With `disable-model-invocation` the model cannot call it.
Ground each section in what the interview found. Leave no placeholders.

- **Launch:** the exact command that starts the app for verification, and how to tell
  it is ready (a log line, a prompt). Launch must reach a usable state from an empty
  data dir, with migrations and seed data. Ready means usable, not just that a process
  answers. Include teardown. For a short-lived CLI, launch means build once, then start
  each drive in its own PTY or tmux session.
- **Doctor:** one read-only check that answers "is this instance worth driving?":
  process up, right build, port owned by us, auth valid. Run it first whenever anything
  looks off.
- **Drive:** the harness recipe with real selectors and commands from this repo, not
  examples. Prefer stable handles (ARIA labels, data attributes, prompt strings, route
  paths) over coordinates and tab order.
- **Evidence:** what to capture for a proof and where it goes. Exercise the real user
  path, not internal setters or test-only endpoints. Capture the action and the
  resulting state, not just the final screen. Check side effects (files written, rows
  inserted, messages sent) as well as what is visible. Mock only where a production
  boundary already isolates the external system. When the safe path is a dry run or
  test mode, check what it really skips by watching files, network and git refs. Some
  dry runs still touch the network.
- **Cleanup:** how to tear down what the run created. Never kill by process name; kill
  what you started. Cleanup removes instances and scratch state, never the evidence.
  Proof artifacts survive teardown, in a location the skill names.
- **Helpers:** any script the skill ships is executable, and the skill body shows how
  to call it.

## 3. Seed the feature map

Create `.claude/skills/verify/features/README.md` plus one file per user-facing feature
you can find. Start with the top 3 to 5, from routes, commands, menus or docs. Follow
the shape in [`references/feature-map-example/`](references/feature-map-example/): a
README index and one file per feature. Each file says, from the user's point of view,
what the feature is, how to reach it, how to drive it, and what end state proves it
works. The four H2s are `Sub-features`, `How to get to it (user POV)`,
`Driving it with <harness>`, and `Gotchas`. If the seed data lacks something a journey
needs, the journey reports a failure and the reason goes in that feature's `Gotchas`.
Never weaken a journey to make it pass. A proof that drives one convenient entry point
is incomplete when the map lists others.

## 4. Prove the generated skill before you hand it over

Run its instructions end to end once: launch, doctor, drive one mapped feature, capture
evidence, clean up. After cleanup, confirm the evidence still exists at the named
location. Fix what fails, and run the cleanup after every failed attempt so broken runs
do not strand processes and ports. A generated skill that never ran is a draft. If you
proved it in a stand-in for the real target (a container instead of a VM, a local stack
instead of a remote one), list every setup step the stand-in did that the target will
not. Those steps stay unverified.

## 5. Wire it in

Claude Code finds the skill by itself. For the other harnesses, add one line to the repo's
`AGENTS.md` that points at `.claude/skills/verify/SKILL.md`. When features change, update the map in
the same PR as the feature, or run this skill's step 3 again.
