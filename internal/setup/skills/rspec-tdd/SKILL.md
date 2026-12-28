---
name: rspec-tdd
description: >
  RSpec and factory_bot workflow for Ruby and Rails. Use when writing or fixing specs,
  choosing between request, system, model and job specs, running specs in parallel, stubbing
  HTTP, or finding a flaky test. Triggers: spec/, *_spec.rb, RSpec.describe, factory_bot,
  shoulda-matchers, capybara, webmock, vcr, parallel_tests, --only-failures. Not for
  Minitest. For framework choices use rails-patterns, and for models active-record-patterns.
---

# RSpec and TDD

The project's own test conventions win over these. Read a few of its specs first.

## The loop

1. **Red.** Write one spec that states the behavior: `it "locks the account after five failed
   attempts"`. Run it, and check that it fails for the reason you expect.
2. **Green.** Write the least code that makes it pass.
3. **Refactor.** Clean up the code and the spec while everything passes.

For a bug, first write the spec that fails because of it.

## Which kind of spec

| Kind | For |
|---|---|
| Model or plain object | Rules and calculations. Fast, so most specs belong here |
| Request | A route, its status, who may use it, and what it changes. Use it in place of a controller spec |
| System | A few journeys through the browser that matter most |
| Job, mailer | What the job does, and what the mail says |

## Factories

- Keep a factory to the least that is valid. Put variations in traits:
  `create(:user, :admin)`.
- Use a sequence for a value that must be unique.
- `build_stubbed` and `build` do not write the record itself. Use `create` only when the test
  reads it from the database.

## Good specs

- Test what a caller can see, not how the code does it. A refactor should not break a spec.
- Stub at your own wrapper around a service, not inside its library. `WebMock` blocks real
  requests: `WebMock.disable_net_connect!(allow_localhost: true)`.
- Prefer `let` to `let!`, and plain setup in the example to a long chain of `let`s.
- Name the subject: `subject(:result) { described_class.new.call(order) }`.
- More than three levels of `context` means that the code under test does too much.

## Useful options

- `--only-failures` and `--next-failure` run what failed last. They need
  `config.example_status_persistence_file_path`.
- `--seed 1234` repeats an order that failed, and `--bisect` finds the specs that cause it.
- `--profile 10` lists the slowest ones.
- For parallel runs, the `parallel_tests` gem: `rake parallel:create`, `rake
  parallel:prepare`, then `parallel_rspec`.

## A flaky spec

Find the cause before you add a retry or a sleep. The usual ones are the order of the specs
(try `--bisect`), time (`travel_to` fixes the clock), records in an unsorted query, and a
system spec that reads the page before it is ready. Capybara's `have_text` waits; `text` does
not.
