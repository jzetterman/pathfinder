---
name: unslop
description: >
  Cut AI tells from prose and add a human voice. Applies to all prose you
  write for the user: chat answers, specs, plans, PR bodies, commit
  messages, docs, emails, marketing copy, comments. Run the self-audit before handing prose over. Also use on request: "unslop this",
  "de-AI this", "this reads like a bot", "make this sound human", "cut the
  slop". Does not govern code, identifiers, or app UI strings; repo rules
  win there.
---

# Unslop

Edit text to remove AI patterns and add human voice. Adapted from
[backnotprop/pstack](https://github.com/backnotprop/pstack/blob/main/skills/unslop/SKILL.md)
(MIT, see LICENSE).

The user's own rules on writing win over this skill.

## Scope

- Applies to prose you write or edit. That includes chat replies longer
  than a line or two, specs, plans, review findings, PR bodies, commit
  messages, docs, emails, and copy drafts.
- Does not apply to code, identifiers, config, or app UI strings. Repo rules
  govern those.
- Do not rewrite the user's own existing text to match this skill unless they
  ask.
- Existing project vocabulary stays. If a repo already calls something an
  "API surface" or a "harness", keep the term. The jargon rule below is for
  new prose.

## Process

1. Scan for the patterns below.
2. Rewrite. Preserve meaning, match intended tone.
3. Add voice (next section).
4. Self-audit: "What makes this obviously AI generated?" Fix remaining tells.

## Adding voice

Removing patterns is half the job. Sterile, voiceless writing is just as
obvious.

- Have opinions. React to facts instead of neutrally listing pros and cons.
- Vary rhythm. Short sentences. Then longer ones that take their time.
- Acknowledge complexity. "Impressive but also kind of unsettling" beats
  "impressive."
- Use "I" when it fits. First person isn't unprofessional.
- Don't force symmetry. Perfectly parallel structure feels algorithmic.
  (Keep one meaning per word and one idea per sentence.)
- Be specific. Not "this is concerning" but "there's something unsettling
  about agents churning away at 3am."

## Patterns to detect and fix

### Content

1. Significance inflation. "pivotal moment", "testament to", "evolving
   landscape", "setting the stage for", "indelible mark", "deeply rooted".
   Cut puffery, state what happened.
2. Notability name-dropping. Listing outlets or sources without context. Pick
   one, say what it said.
3. Superficial -ing phrases. "highlighting...", "ensuring...",
   "reflecting...", "showcasing...", "fostering...". Delete or expand with
   real detail.
4. Promotional language. "nestled", "vibrant", "breathtaking",
   "groundbreaking", "renowned", "stunning", "must-visit". Use neutral
   descriptions.
5. Vague attributions. "Experts believe", "Industry reports suggest", "Some
   critics argue". Name the source or delete.
6. Formulaic challenges. "Despite challenges... continues to thrive."
   Replace with specific facts.

### Language

7. AI vocabulary. Additionally, crucial, delve, enduring, enhance, fostering,
   garner, interplay, intricate, landscape (abstract), pivotal, showcase,
   tapestry (abstract), testament, underscore, vibrant. Replace with plain
   words.
8. Copula avoidance. "serves as", "stands as", "boasts", "features". Just say
   "is" or "has".
9. Negative parallelisms. "It's not just X, it's Y." State the point
   directly.
10. Rule of three. Forcing ideas into groups of three. Use the natural
    number.
11. Synonym cycling. Protagonist, main character, central figure, hero all
    in one paragraph. Pick one, repeat it.
12. False ranges. "from X to Y" where X and Y aren't on a meaningful scale.
    List the items directly.

### Style

13. Em dashes. Avoid them entirely. Use periods or commas. Do not swap in
    parentheses, en dashes, or a spaced hyphen; that trades one tell for
    another. The dash is always doing grammatical work, so reword rather
    than bare-delete: greeting dash becomes a comma, two clauses become two
    sentences, a parenthetical pair gets recast.
14. Colon overuse. Colons are fine before a list or example. Not as
    mid-sentence connectors. "If you're coming from traditional automation:
    instead of registering event handlers, you describe conditions" adds
    nothing with the colon. Let the point stand on its own.
15. Boldface overuse. Don't bold every proper noun or acronym.
16. Inline-header lists. The tell is a bold label and colon that restates the
    line: "**Performance:** Performance improved...". Convert those to prose.
    A bold lead-in that ends in a period, names the item, and is followed by
    new detail ("**Schema in TypeScript.** Tables live in one file.") is
    fine.
17. Title case headings in prose docs. Use sentence case. (App UI labels,
    buttons, and nav follow the repo's casing rule instead.)
18. Decorative emojis in prose. Remove from headings and bullets. (App UI
    emoji follow the repo's rule.)
19. Curly quotes. Replace with straight quotes.

### Communication artifacts

20. Chatbot phrases. "I hope this helps!", "Let me know if...", "Of
    course!", "Certainly!", "Found the smoking gun!" Remove.
21. Cutoff disclaimers. "While specific details are limited..." Find the
    facts or remove.
22. Sycophantic tone. "Great question! You're absolutely right!" Respond
    directly.

### Filler

23. Filler phrases. "In order to" becomes "To". "Due to the fact that"
    becomes "Because". "It is important to note that" gets deleted.
24. Excessive hedging. "could potentially possibly be argued that it might"
    becomes "may".
25. Generic conclusions. "The future looks bright." State specific plans or
    facts.

### Jargon

26. Abstract metaphor nouns. Substrate, wedge, vector, locus, vantage, nexus,
    primitive (as noun), harness (as metaphor), surface (as in "attack
    surface" used loosely), bedrock, scaffolding (as metaphor), modality,
    paradigm. These read as technical but usually have a plainer concrete
    word. "Substrate" becomes "base". "Wedge in" becomes "add". "Vector"
    becomes "way" or "method". Pick the concrete word. Established project
    terms are exempt (see Scope).

### Plain speech

27. Say the concrete thing. Don't wrap a simple point in abstract framing,
    and don't describe how something feels instead of what it does. "the
    database stays close at hand", "SQL you can read", "types that follow
    your schema" name a feeling. The fix names the mechanism or a number:
    "`.toSQL()` returns the exact string sent to the database", "a column
    rename fails the build". Ask what the sentence tells the reader to do or
    know, then write that. If you can't restate it as a concrete
    instruction, fact, or number, cut it.
28. Shorten or split dense sentences. If the reader has to backtrack to parse
    a sentence, break it in two or drop clauses. One idea per sentence.
29. Active voice. Prefer it. Catch "is/are/was/were + past participle" and
    name the actor: "queries are validated" becomes "the compiler validates
    queries". Passive is fine only when the actor is unknown or genuinely
    doesn't matter.
30. Cut adverbs, or use a stronger verb. "runs quickly" becomes "is fast" or
    the number. "significantly improves" becomes the measured delta. An
    adverb propping up a weak verb means the verb is wrong.
31. Prefer the plain word. "utilize" becomes "use", "leverage" becomes
    "use", "facilitate" becomes "help", "numerous" becomes "many", "in the
    event that" becomes "if". The fancier synonym is rarely clearer.
