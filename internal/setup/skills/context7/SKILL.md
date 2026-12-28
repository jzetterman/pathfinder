---
name: context7
description: Fetch current documentation with the Context7 `ctx7` CLI. Use whenever the user asks about a library, framework, SDK, API, CLI tool, or cloud service, even a well-known one (React, Rails, Tailwind, Stripe): API syntax, configuration, version migration, library-specific debugging, setup, CLI usage. Prefer it over web search for library docs. Not for refactoring, scripts from scratch, business-logic debugging, code review, or general programming concepts.
---

# Context7

Adapted from the text that Upstash's `ctx7 setup` writes (MIT, see LICENSE).

Use it even when you think you know the answer: your training data may not reflect
recent changes.

## Steps

1. Resolve the library: `npx ctx7@latest library <name> "<user's question>"`. Use the
   official name with its punctuation ("Next.js", not "nextjs").
2. Pick the best match (ID format `/org/project`) by exact name, description, code
   snippet count, source reputation (High or Medium) and benchmark score. If the results
   look wrong, try another name or rephrase.
3. Fetch the docs: `npx ctx7@latest docs <libraryId> "<user's question>"`.
4. Answer from the fetched docs.

Call `library` first unless the user gives an ID in `/org/project` form. Use the user's
full question as the query. Run at most 3 commands per question. Never put secrets in a
query. For one version, use `/org/project/version` from the `library` output.

On a quota error, tell the user and suggest `npx ctx7@latest login` or a
`CONTEXT7_API_KEY`. Do not fall back to training data silently.

In Codex, run these commands outside the default sandbox. On DNS or network errors such
as `ENOTFOUND` or `fetch failed`, rerun outside the sandbox instead of retrying inside.
