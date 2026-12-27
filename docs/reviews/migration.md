+++
paths = ["**/migrations/**", "**/db/migrate/**"]
# Uncomment to let only a person approve a migration.
# verdicts = "request-changes-only"
+++

## Migration review

This change edits only database migrations. A mistake here can lose data or
take the service down, and a revert does not undo it. Read each migration
against the schema it runs on.

- **Data loss.** A dropped or renamed column or table, a narrower type, or a
  new constraint that existing rows break. Say which rows.
- **Locks.** A change that rewrites or locks a large table while the service
  runs: an index built without `CONCURRENTLY` (or the database's equal), a new
  column with a volatile default, a type change.
- **Deploy order.** The code that runs before and after this migration works
  with both the old and the new schema. A column the old code still writes is
  not dropped in the same deploy.
- **Backfill.** A data change runs in batches, can stop and start again, and
  does not hold one transaction over the whole table.
- **Down.** The down migration, when the project keeps them, puts the schema
  back. Say when it cannot put the data back.
- **Order.** The migration's number or timestamp sorts after every migration
  on the default branch.

A blocking finding is any of the above that would lose data or block writes in
production.
