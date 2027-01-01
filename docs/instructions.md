# Instructions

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
- The text follows your [settings](settings.md). With `guard.root = "pkexec"`, it tells agents to use `pkexec`. With
  `guard.force-push` off, it does not mention a force-push. When a setting changes the text, `pf` tells you to
  run `pf apply`.
- If two harnesses read one file through links, it gets one block. If your `CLAUDE.md` imports Codex's file
  with `@`, Claude Code reads the block twice. Then link one file to the other.
  The same goes for Grok if its `AGENTS.md` is a link to Codex's: link `~/.claude/CLAUDE.md` to that file too.
- Codex and Pi ignore `AGENTS.md` when they find an `AGENTS.override.md` next to it. The plan says so.
- Pi reads one file of its own: `CLAUDE.md` if there is no `AGENTS.md`. If you have only that one, the block goes in there.
- Hermes gives its subagents no `SOUL.md`, so the plugin gives them the block.
- The Gemini CLI also reads `~/.gemini/GEMINI.md`, so it gets the block too.
