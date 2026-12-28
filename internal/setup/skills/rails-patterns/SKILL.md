---
name: rails-patterns
description: >
  Rails 8 idioms and framework defaults. Use when editing Rails app code (.rb, .erb,
  config/, app/, db/migrate/), generating a Rails app, or choosing between gems and
  defaults (Solid Queue or Sidekiq, import maps or esbuild, Devise or the built-in
  authentication). Triggers: Rails 8, Hotwire, Turbo, Stimulus, Propshaft, Solid Queue,
  Solid Cache, Solid Cable, Thruster, bin/dev, Gemfile changes, rails generate. For
  models and queries use active-record-patterns, and for tests rspec-tdd.
---

# Rails patterns

Rails 8 needs no Node and no Redis by default. Many older guides lead away from that. The
project's own choices win over this list: if it has Sidekiq, use Sidekiq.

## Defaults for new code

| Concern | Rails 8 default | Needs a reason |
|---|---|---|
| Background jobs | Solid Queue, in the database | Redis and Sidekiq |
| Cache | Solid Cache, in the database | Redis |
| Action Cable | Solid Cable, in the database | Redis |
| Assets | Propshaft | Sprockets |
| JavaScript | Import maps, Turbo and Stimulus | esbuild, Vite, React |
| CSS | Plain CSS, or `rails new --css tailwind`, which needs no Node | A Node build for CSS |
| Sign-in | `bin/rails generate authentication` | Devise |
| Web server in production | `bin/thrust ./bin/rails server` | Bare Puma |
| Health check | The built-in `/up` | A controller of your own |

Each extra service is one more thing to run and to pay for. Name the need before you add it.

## Conventions

- Use the project's `bin/` scripts: `bin/setup`, `bin/dev`, `bin/rails`. They run the
  versions that the project pins.
- Set `config.force_ssl = true` in production.
- Set `config.hosts` where a proxy or another host name is in front of the app, or Rails
  answers "Blocked hosts".

## Controllers

- Use `params.expect(user: [:name, :email])` (Rails 8). It answers a malformed request with
  a 400. In older apps, use `params.require(:user).permit(...)`. Never `permit!`.
- Use Turbo Streams for a partial update, and `turbo_frame_tag` for a part of the page that
  navigates by itself.
- Use `respond_to` only when one action really serves two formats. Give an API its own
  namespace, such as `Api::V1`.
- Set `Current` (`ActiveSupport::CurrentAttributes`) in one place, in a `before_action`. Read
  it everywhere else.

## Jobs and mail

- A job that starts inside a transaction can run before the commit. Set
  `self.enqueue_after_transaction_commit = true` in `ApplicationJob`, or enqueue in
  `after_create_commit`.
- A job can run twice. Make a second run harmless.
- Read `config/queue.yml` before you rely on Solid Queue under load: threads, processes and
  the order of queues are set there.
- Preview mail at `/rails/mailers`.

## Upgrades

`config.load_defaults 8.1` changes many behaviors at once. Read the upgrade guide, and turn
on the new defaults one at a time in a real app.
