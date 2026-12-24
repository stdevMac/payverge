# Versioned migrations

Numbered, paired SQL migrations (`NNNNNN_name.up.sql` / `NNNNNN_name.down.sql`)
applied by golang-migrate after the genesis baseline
(`backend/schema/genesis/current_schema.sql`). The runner reads only
`*.up.sql` / `*.down.sql`; this README is ignored by it.

The open-source release squashed every earlier migration into the genesis
baseline (version 0, releases 1.0.0 to 1.0.3), so the numbering here starts at
`000001`. The baseline is regenerated with each migration: an empty database
bootstraps straight at the newest version, and an existing one runs only the
files it is missing. `TestRollbackRehearsal_EachMigration` walks every
`.down.sql` here and rolls them forward again.

Rules:

- Every schema change is a new numbered migration. Never edit an applied
  migration and **never renumber** existing files: deployed databases record
  the applied version in `schema_migrations`, so a renumber would skip or
  re-run real migrations.
- Numbers only increase. A gap in the sequence is permanent and harmless:
  golang-migrate moves from one existing version to the next.
- After adding a migration, regenerate the baseline with
  `bash backend/scripts/generate-genesis-schema.sh` and commit the migration
  pair and the regenerated `backend/schema/genesis/` files together.
