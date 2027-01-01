# T3 Code

[T3 Code](https://github.com/pingdotgg/t3code) starts Claude Code, Codex and Pi with your own folders, so what `pf` adds
works in its threads too. Only Antigravity gets a folder of its own there: with your instructions, and without your hooks
and most skills. `pf install --t3` adds the plugin to that folder too, with your chosen skills in it.

With `--t3`, the Claude Code and the Codex of each [profile](profiles.md) that you added also get an entry in T3 Code, such as
`Claude Code (work)`. You choose one like any other agent there, and it uses the account of that profile. The wizard asks
about T3 Code when it is here, and you have Antigravity or a profile. Later, use `pf configure --t3`.

- `pf` changes only its own entries in T3 Code's settings. Name, color and the switch that turns one off are yours. If you
  delete one, `pf apply` puts it back. If you have an entry for that account already, `pf` adds none. If you copy
  one of `pf`'s, the copy starts through `pf` too, so both go when you remove the profile.
- The entries follow your settings, and not the last run. So `pf rollback` does not undo `--t3` for them. Use `--no-t3`.
- An entry starts the agent as `pf claude work` does, see [what keeps them apart](profiles.md#what-keeps-them-apart). T3 Code's own
  variables for the agent stay. A variable that you add to the entry and that is about the account does not reach the agent.
  Put it in the agent's own settings.
- Grok gets no entry, since T3 Code has it turned off for everybody, in 0.1.16 and still in 0.1.18.
- Antigravity and Pi start out turned off there. The plan says so, and you turn them on in T3 Code, under Providers.
- If you add a second Antigravity account in T3 Code, run `pf apply` after you first use it. Each account has its own folder.
- A skill that you changed, or have your own version of, stays out of the plugin. T3 Code itself passes on those
  in `~/.gemini/config/skills`.
- An entry in T3 Code with another home folder, such as a second Claude Code account, gets `pf`'s parts if that is the
  folder of a [profile](profiles.md).
- If the plugin is gone from such a folder, `pf apply` puts it back, since T3 Code can make the folder anew.
- `pf install --no-t3` takes the plugin and the entries out again. `T3CODE_HOME` counts, as it does for T3 Code.
- It is tested on Linux: the entries of a profile with T3 Code 0.1.18, and Antigravity with 0.1.16.
