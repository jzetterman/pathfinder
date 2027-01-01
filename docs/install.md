# Install, upgrade and take out

`pf` needs Linux or macOS, on Intel or ARM. On Windows, use WSL2, and install the agents there too: `pf` does not count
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
- If your shell does not find `pf` after the install, the script shows the line to run. Open a new terminal after that.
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

A harness is a program that runs a coding agent, such as Claude Code. The options and the settings of `pf` use that word.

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
- After the first install, start a new session of your agent, so that it reads all of this.
- After the wizard, `pf` shows the command that makes the same choices on another machine. It installs `pf` there too. It leaves out
  what only the file can hold: `guard.deny`, and a list with a comma in one of its items.
- `pf configure` shows a menu: harnesses, skills, guard rules, agent instructions, models, T3 Code and
  [profiles](profiles.md). Choose one, and after its
  questions you see the plan. `pf configure models` skips the menu. To change a
  second part too, go back from the plan: that always leads to the menu.
- `pf configure` takes the same options as `pf install`. After its questions, it shows the command that makes the same
  change.
- The wizard of `pf install` does not ask for your name, timezone and writing style. They are in `pf configure`, under
  agent instructions.
- `pf rollback` takes back what it did to the harnesses. Your settings stay.
- Set `ACCESSIBLE=1` for plain questions that a screen reader can read. There is no way back to an earlier question
  in that mode, other than from the plan. An empty answer keeps your name as it is; to take it out, use `--name=`.

## Apply, roll back and uninstall

`pf install` and `pf configure` do this for you. After a change in the file, or with `pf config set`, use `pf apply`:

```sh
pf apply --dry-run    # show the plan
pf apply              # show it, ask, and do it
pf rollback           # undo the last apply
pf uninstall          # take out all that pf added
```

Each of them needs `--yes` when there is no terminal to ask in.

- Your own hooks and settings stay as they are, and yours come first.
- The plan names what changes, says what each new part is for, and what `pf` leaves because you changed it. It only counts the parts that are up to date
  already, and lists the files without a change at the end.
- If you changed or removed a hook of `pf`'s, its instructions or a skill, that stays the way you made it.
  `pf apply --overwrite claude/stop` puts that one back, and `claude-work/stop` does so in the profile `work`.
- `pf rollback` and `pf uninstall` leave your later changes to the file alone. If there are none, the
  file is the same as before, byte for byte. A file that `pf` made goes, unless you moved it since. One thing can stay in
  Codex: the empty heading `[hooks.state]` in its `config.toml`, which Codex itself wrote for the [approvals](agents.md#codex).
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
