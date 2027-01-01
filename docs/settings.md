# Settings

They are in `~/.config/pathfinder/config.toml`. Edit the file, or let `pf` do it. Your comments stay, and
`pf` refuses a change that would lose one:

```sh
pf config get                      # every setting
pf config get guard.root           # one, for a script
pf config set guard.root pkexec
pf config set guard.paths '~/work/secrets,/etc/app'
pf config add guard.paths '~/keys'        # one more in a list
pf config remove guard.paths /etc/app     # one out of it
```

`guard.deny` is the one setting that only the file can change. These are the defaults:

```toml
harnesses = ["auto"]   # each one that pf finds; or name them: "antigravity", "claude", "codex", "grok", "hermes", "pi"
profiles = []          # the names of added profiles, such as "work"
t3 = false             # also set up T3 Code: the plugin for Antigravity, and an entry for each profile

[instructions]
enabled = true         # add the text that agents read
name = ""              # yours; an empty line is left out
timezone = ""
style = ""             # how agents should write, in one line

[skills]
enabled = true         # off means none of pf's; your own in ~/.config/pathfinder/skills stay on
babysit-pr = true
blast-radius = true
catch-up = true
correct = true
create-verification-skill = true
full-stop = true
peer-review = true
unslop = true
context7 = false       # sends questions to a service
rails-patterns = false
active-record-patterns = false
rspec-tdd = false

[guard]
force-push = true      # block pushes that replace commits on the server
profiles = true        # keep an agent in the profile of its session; only with more than one
private-keys = true    # block programs that show or copy a private key in ~/.ssh, or in /mnt/c/Users/NAME/.ssh
paths = []             # more files and folders that agents may not open
root = "allow"         # sudo and its kind: "allow", "pkexec" (asks you in a dialog) or "block"
signing = false        # block commands that change how commits are signed
checkouts = false      # block branch switches in the main checkout, and changes to other repos' checkouts
banned-models = []     # a part of a model's name is enough: "mini" bans gpt-5-mini, not gemini
commit-text = false    # block em dashes and stock AI words in commits and pull requests

[hooks]
check = true           # bin/check and bin/check-file
sync-main = false      # update local main after a merge
sync-on-start = false  # update local main when a session starts
models = true          # look for newer models when a session starts

[models]
hard = "auto"          # difficult work, and a second opinion
review = "auto"        # a review by an agent that did not write the work; several with commas all review
quick = "auto"         # clear, mechanical work

[reviews]
start = "ask"          # after a substantial change: "ask" you first, or "always" get a review
ask-in = []            # repos, or folders with projects, where it is "ask"
always-in = []         # and where it is "always"

# Your own rules, as many as you like
# [[guard.deny]]
# program = "terraform"
# reason = "Give me the command to run."
# except = ["codex"]   # the agents that may run it; without this line, none may
```

Each call that goes through shows you a mistake in the file. A setting that `pf` does not know changes nothing,
and the rest of the file applies. If the file is not valid TOML, or a value has the wrong
type, the defaults apply.
