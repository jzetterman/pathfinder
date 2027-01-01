# Skills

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
| `peer-review` | Gets a review from an agent that did not write the work, with each model for [`review`](models.md) | On |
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
  that last folder too. With more than one [profile](profiles.md), some go in the own folder of each agent.
- If you have a skill with the same name, yours stays and `pf` does not add its own. For Codex, `pf` also looks in the
  older `~/.codex/skills`, for Grok in `~/.grok/skills` and `~/.claude/skills`, for Pi in
  `~/.pi/agent/skills`, and for Antigravity in `~/.gemini/config/skills`. To take `pf`'s, rename or delete yours, and run `pf apply`.
- Antigravity, Codex, Grok and Pi share `~/.agents/skills`. So if `pf` sets up one of the others, Grok uses `pf`'s skill there, and not one
  of yours with the same name in `~/.claude/skills`.
- A skill that you changed is yours: `pf` does not update it any more. `pf apply --overwrite claude/unslop` puts
  `pf`'s back, and `pf rollback` undoes that. If you changed `pf`'s version by then, the
  rollback waits: move that one away, and run it again to get your older one.
- A review uses the quota of the account that runs it. Agents offer one, and start it when you say yes, when you ask for
  `full-stop`, or each time if you [set that](models.md#when-a-review-starts).
- Several are adapted from the work of others. Each of those has its license in its folder.

## Your own skills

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
- With `--t3`, the plugin for [T3 Code](t3-code.md) has a copy, so there a change needs `pf apply`. The plugin can
  hold 100 files, all of them text, and the plan names a skill that does not go in. A script in it does not run by its name alone.
- `pf uninstall` takes out the links that `pf` made, and leaves your folder alone.
