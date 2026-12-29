# pathfinder

A Go program, `pf`, that sets up coding agents. This repo is public: keep names, hosts,
paths and accounts of real people and companies out of it.

| Path | What it is |
|---|---|
| `cmd/pf` | The command. `install.go` has the options of `pf install` and `pf configure`, `wizard.go` the questions |
| `internal/shell` | Lists the commands that a shell line can run, behind wrappers and quotes |
| `internal/hook` | The hooks. `guard.go`, `paths.go`, `checkouts.go` and `text.go` hold the guard's rules |
| `internal/config` | The settings file, its defaults, and `pf config` |
| `internal/setup` | What `pf` adds to each harness. `instructions.md` is the text that agents read; `run.go` records, finishes and undoes a run; `notes.go` knows what each file would be without `pf`; `codex.go` keeps the approvals in Codex right; `skills.go` adds the folders in `skills/` |
| `internal/models` | Picks the model for each job of delegated work. `list.go` reads the list that each harness keeps on disk |
| `internal/edit` | Changes one part of a user's file |

Rules:

- **Never rename or remove a hook name.** Sessions that are open keep calling it. An
  unknown name allows the call.
- **A crash must not block work.** Exit 2 means "deny" to a harness, and Go exits 2 on a
  panic. Go through `hook.Run`, and never add a goroutine to a hook without its own recover.
- **A user's file is theirs.** Add to it, and leave every other byte alone. Never read a file into
  a map and write that back.
- **A run can stop after any write.** Save what it takes to finish or undo it first, make each step
  safe to repeat, and call `step` after each one, so `TestStopAnywhere` stops there.
- **`~/.local/bin/pf` can be another program.** Check it with `setup.Ready` before anything makes a
  harness call it.
- A guard rule returns the reason to block, or "". The reason tells the agent what to do instead.
- Hooks start no program that a repo configures, other than `bin/check` and `bin/check-file`.
- `shared_test.go` and `testdata/shared.json` also hold for version 1. Its script can run
  them; see the top of that file. Behavior that is new in version 2 goes in `hook_test.go`.
- `instructions.md` goes to every user. Keep it short and general, and let each line about a rule follow its
  setting.
- A skill goes to every user too: no names, paths or habits of one person, and no command that they may not have
  without saying so. A new one needs a field in `config.Skills` and a row in `README.md`. One that is adapted from
  other work keeps its license next to it.
- The wizard only fills in settings that an option can set too. `TestEveryAnswerHasAnOption` and
  `TestSameChangeWithOptions` check it. A new skill needs a line in `wizard.go`.
- A change to a setting, a skill or a hook changes `README.md` in the same pull request.

Run `bin/check` before you finish.

The Mac check on GitHub runs on an Intel Mac for now. Before a release, run `bin/check` and
`go test -race ./...` on a Mac with Apple silicon too.
