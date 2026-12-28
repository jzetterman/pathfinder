---
name: blast-radius
description: "Find what a change could break somewhere else before it ships, beyond the diff, and prove the one fact it is safe because of by running real code instead of writing it up. Use for 'blast radius of X', 'what could this break', reviewing a small diff you don't trust, or a brief that asserts something about existing code ('make X public', 'X already handles Y') before you design against that assertion."
---

# Blast radius

Adapted from Lauren Tan's pstack, via Michael Denyer's pstack-claude (MIT, see LICENSE).

Find what a change breaks somewhere else, before it ships. Run it before design too,
when a brief asserts something about existing code ("make endpoint X public"). The
assertion is a hypothesis, and the census of who consumes X decides the design.

Listing the callers is not the job. Grep does that in a second. The job is the breakage
grep will not show you.

## Don't trust your own writeup

A blast-radius writeup that sounds right is worthless. It reads as convincing whether
or not it is true. Find the one or two facts the whole thing depends on and prove them
by running code.

### How sure are you

For each fact the change's safety depends on, get it as far down this list as is cheap,
and say where it stopped.

1. You said so. Worthless on its own.
2. You pointed at the line. A real `file:line`, or the library's own source.
3. You showed the bad case cannot happen. You walked the failure step by step and it
   does not reach.
4. You ran it. A script or test that calls the real code and fails loud if you are
   wrong.
5. You reproduced it in the running app. Use the repo's `verify` skill when it has one.

Level 4 is usually one small script that loads the same library the app ships and calls
the exact function you worry about. In a Rails app, a `bin/rails runner` script against
the development database often does it.

## Steps

1. **Read the change.** The diff, the symbols it adds, changes and deletes, and what it
   now does differently, including the part the diff does not spell out. Pull the PR
   and commits with `gh pr view` and `git log`.
2. **Find the one fact it is safe because of.** Most changes that look risky are safe
   because of a single fact, like "this call only drops cache entries that are already
   dead". Find that fact. If it holds, most risky cases clear at once. Spend your time
   here, not on a long list of maybes.
3. **Look where grep stops.** Read the source of the library you call, at its pinned
   version, with any local patch. Work out when things run: callbacks, background jobs,
   transaction commits, teardown. Follow what a symbol search misses: JSON an API
   returns, a database column, a wire format, another service reading the same bytes,
   a feature flag, code three hops downstream.
4. **Be honest about each risk.** Give it a real chance of happening and a real cost if
   it does. Keep the risks you confirmed. List the ones you checked and cleared
   separately. Cite a real `file:line`. A search that finds nothing is still an answer.
   Never make up a caller or an API.
5. **Prove the one fact.** Write a script or test that runs the real code, run it, and
   paste what happened.
6. **For a big or wide change**, offer the user a review by an agent that did not write
   it. Different models catch different real bugs.

## What to hand back

- **What it does.** What changed, including the part that is not obvious.
- **The one fact it is safe because of.** State it, say which step you got it to, and
  show the proof. If you could not prove it, write "unproven".
- **Risks.** For each: how it breaks, the `file:line`, how likely and how bad, and how
  to check. Paste the proof for the ones that matter.
- **Cleared.** What you checked and why it is fine.
- **Before you merge.** The cheapest test or repro that catches the real bug, including
  the script you wrote.

Use plain words, cite real code, and strip anything private before it goes anywhere
public.
