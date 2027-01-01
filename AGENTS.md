# pathfinder

A Go program, `pf`, that sets up coding agents. This repo is public: keep names, hosts,
paths and accounts of real people and companies out of it.

| Path | What it is |
|---|---|
| `cmd/pf` | The command. `install.go` has the options of `pf install` and `pf configure`, `wizard.go` the questions, `profile.go` the profiles, and `launch.go` starts an agent in one |
| `install.sh` | What people run to install a release. `TestInstallScript` runs it |
| `bin/release` | Builds the files of a release |
| `docs` | What users read after `README.md`, one file for each subject |
| `internal/shell` | Lists the commands that a shell line can run, behind wrappers and quotes |
| `internal/hook` | The hooks. `guard.go`, `paths.go`, `checkouts.go` and `text.go` hold the guard's rules. `profiles.go` keeps an agent in its profile, and `t3.go` does so for the tools of T3 Code. `antigravity.go` translates the events and answers of Antigravity |
| `internal/config` | The settings file, its defaults, and `pf config`. `profiles.go` lays the file of a profile over it |
| `internal/release` | Finds and downloads a release, for `pf upgrade` |
| `internal/setup` | What `pf` adds to each harness. `instructions.md` is the text that agents read; `run.go` plans, records, finishes and undoes a run; `profiles.go` goes through the profiles; `notes.go` knows what each file would be without `pf`; `codex.go` keeps the approvals in Codex right; `grok.go` knows what Grok already reads of Claude Code's; `apart.go` and `launch.go` keep that out of an added profile; `pi.ts` is the extension that calls the hooks in Pi; `hermes.py` is the plugin that does so in Hermes, and `hermes.go` puts its name in `config.yaml`; `antigravity.json` is the plugin for Antigravity, and `t3.go` adds it to the folders in which T3 Code runs that; `entries.go` gives each added profile its entries in T3 Code; `skills.go` adds the folders in `skills/`, and `own.go` links the user's own skills; `program.go` replaces `pf` itself in an upgrade |
| `internal/models` | Picks the model for each job of delegated work. `list.go` reads the list that each harness keeps on disk |
| `internal/edit` | Changes one part of a user's file |
| `internal/wsl` | Finds programs in WSL without those for Windows, and knows where Windows keeps its keys |

Rules:

- **Never rename or remove a hook name.** Sessions that are open keep calling it. An
  unknown name allows the call.
- **A crash must not block work.** Exit 2 means "deny" to a harness, and Go exits 2 on a
  panic. Go through `hook.Run`, and never add a goroutine to a hook without its own recover.
- **A user's file is theirs.** Add to it, and leave every other byte alone. Never read a file into
  a map and write that back.
- **A run can stop after any write.** Save what it takes to finish or undo it first, make each step
  safe to repeat, and call `step` after each one, so `TestStopAnywhere` stops there.
- **Every older `pf` calls `pf apply --program`** of the version that it downloaded, with `--yes` or `--dry-run`. It runs
  `pf version` first, and checks what that prints. Keep both. An upgrade that was cut off goes on with the copy of the new `pf` that `run.json`
  names under `program`, so keep that part of the file as it is.
- After a rollback, an older `pf` reads the files that a newer one left in `~/.local/state/pathfinder`. Do not change
  their form without a way back.
- **`~/.local/bin/pf` can be another program.** Check it with `setup.Ready` before anything makes a
  harness call it.
- A guard rule returns the reason to block, or "". The reason tells the agent what to do instead.
- Hooks start no program that a repo configures, other than `bin/check` and `bin/check-file`. A fetch is the exception: Git
  then follows the repo's `.git/config`, where `core.sshCommand` and others name a program.
- `shared_test.go` and `testdata/shared.json` also hold for the Python prototype of `pf`. Its script can run
  them; see the top of that file. Behavior that the prototype does not have goes in `hook_test.go`.
- **A skill of one profile never goes in `~/.agents/skills`.** Codex and Grok read that folder in every profile. `common` decides.
- `instructions.md` goes to every user. Keep it short and general, and let each line about a rule follow its
  setting.
- A skill goes to every user too: no names, paths or habits of one person, and no command that they may not have
  without saying so. A new one needs a field in `config.Skills` and a row in `docs/skills.md`. One that is adapted from
  other work keeps its license next to it.
- The wizard only fills in settings that an option can set too. `TestEveryAnswerHasAnOption` and
  `TestSameChangeWithOptions` check it. A new skill needs a line in `SkillLines`, for the wizard and the plan.
- A change to a setting, a skill or a hook changes its file in `docs/` in the same pull request. `README.md` is the first page
  for a new person. Keep it short, and its demo the same as what `pf` prints.

Run `bin/check` before you finish.

The Mac check on GitHub runs on an Intel Mac for now.

## Release

1. Run `bin/check` and `go test -race -short ./...` on a Mac with Apple silicon.
2. When the checks on `main` are green: `gh workflow run release.yml -f version=0.1.0`. This makes a draft.
   If the step "Make the draft" fails, it can leave a draft without all files. Look at it, delete it, and run again.
3. See that the draft has seven files: four programs, `checksums.txt`, `licenses.txt` and `install.sh`. Read its notes,
   and try the files.
4. Publish it only when the maintainer says so: `gh release edit v0.1.0 --draft=false --latest`. GitHub then makes the tag, and
   locks the tag and the files. A number can never be used again, so a mistake needs a new one.

Do not mark a release as a pre-release before 1.0.0 is out: the address in `README.md` skips those.
