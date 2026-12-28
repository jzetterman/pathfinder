---
name: active-record-patterns
description: >
  Active Record idioms for Rails 7 and 8: models, scopes, concerns, encryption, query
  speed, migrations, validations, callbacks or service objects, and multi-tenancy. Use when
  writing or changing models, scopes, queries, migrations or callbacks. Triggers:
  app/models/, db/migrate/, ApplicationRecord, ActiveSupport::Concern, belongs_to, has_many,
  scope :, validates, encrypts, add_index, includes(, joins(. For framework choices use
  rails-patterns, and for tests rspec-tdd.
---

# Active Record patterns

The project's own patterns win over these. Read a few of its models first.

## Keep models small

A model holds associations, validations, scopes, enums and small questions about its own
data, such as `def overdue? = due_at.past?`. Work that changes several records or calls
another service belongs in a plain Ruby object, not in a callback:

```ruby
class ProcessPayment
  def call(order)
    # Outside the transaction: a rollback cannot undo a charge.
    charge = gateway.charge(order.total, idempotency_key: "order-#{order.id}")
    Payment.transaction do
      payment = order.payments.create!(charge_id: charge.id)
      Ledger.record!(payment)
    end
  end
end
```

## Scopes

- A scope always returns a relation, so scopes chain: `Payment.unpaid.recent.limit(10)`.
- Avoid `default_scope`. It also applies to associations and to new records, and people
  forget that it is there.

## Concerns

Use a concern for one named behavior that several models share, such as `Auditable`. Do not
use concerns to cut one long model into pieces.

## Encryption

| Need | Use |
|---|---|
| Encrypt a column | `encrypts :notes` |
| Also find a record by its exact value | `encrypts :email, deterministic: true, downcase: true` |
| Search without equal values giving equal ciphertext | The `lockbox` and `blind_index` gems |
| A password | `has_secure_password` |
| An API key | Show it once, and store only a digest |

Deterministic encryption shows which rows have the same value. Use it only for a column that
you must look up.

## Queries

1. `includes(:author)` when a view shows an association for each row. `strict_loading` makes
   a missed one raise.
2. `pluck(:id)` when you need only the values.
3. `find_each` to go through many records.
4. `exists?` to ask whether there is any.
5. `size` for a count: it uses the loaded records or a counter cache when it can. `count`
   always asks the database.

Add an index for each foreign key, and for the columns that you filter and sort by. Check a
slow query with `explain` before you change it.

## Validations and constraints

Use both. A validation gives the user a clear message. A constraint in the database (`NOT
NULL`, `UNIQUE`, `CHECK`, a foreign key) also holds when two requests race, and when code
skips the model.

## Migrations

- `add_reference :orders, :user, null: false, foreign_key: true` for a new, empty table.
- On a large PostgreSQL table, add an index with `algorithm: :concurrently` and
  `disable_ddl_transaction!`.
- Make a new column `NOT NULL` in steps: add it, backfill it, then add the constraint.
- Do not rename a column that running code uses. Add the new one, write to both, backfill,
  move the reads, and then drop the old one.
- The `strong_migrations` gem catches these mistakes.
- `t.datetime` makes a `timestamp without time zone` in PostgreSQL. To get `timestamptz`, set
  `datetime_type` for the adapter. That changes only new migrations.

## Callbacks

- Fine: cleaning up the record's own data before validation. From Rails 7.1, this does
  it without a callback:
  `normalizes :email, with: ->(email) { email.strip.downcase }`.
- Wrong: mail or an API call in `after_create`, which runs before the commit. Use
  `after_create_commit` to start a job, or call the job from the service object.

## Multi-tenancy

Start each query from the owner: `current_user.projects.find(params[:id])`, never
`Project.find(params[:id])`. Test that one tenant gets a 404 for another tenant's record.
