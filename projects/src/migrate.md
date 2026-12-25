title: Job: migrate
group: container
order: 80
status: planned Not built. The schema is applied today by the db init scripts; `store migrate` is the target.
summary: The one-shot job that creates and upgrades the database schema and inserts the starter categories, then exits.
---
## Role {#role}

migrate brings the database to the schema version the current store expects, inserts the starter categories (D12) on first run, and exits. The store starts only after it completed successfully. It is the only container besides store that holds the database password, and it is the only one that runs DDL.

> **Implementation status.** Not built as a job. `migrations/0001_init.sql` exists and `cmd/store` exists, but `cmd/store` only runs the service; it has no `migrate` subcommand, no `schema_migration` table and no advisory lock. Today the `db` container applies the schema, the roles, the grants and the mock data from its init scripts on the first start of an empty volume ([db](db#role)); the starter categories are part of the schema file. A later migration needs a volume reset.

## What it does {#steps}

1. Wait for the database (health check).
2. Take an advisory lock so two runs cannot overlap.
3. Apply the numbered SQL files in `migrations/` that are not yet recorded in a `schema_migration` table, each in a transaction. The first migration is the schema in [data model](data-model#sql).
4. On an empty database insert the starter categories ([categories](data-model#categories)). The dictionaries stay empty (D7).
5. Release the lock and exit with 0, or non-zero on any error.

Migrations move forward only and are additive where possible. A column is removed only after a release in which nothing reads it.

## Image and deployment {#image}

- Same image as store: `chronomap-store`, command `/app/store migrate` ([store](store#image)).
- Compose service `migrate`: `depends_on: db: service_healthy`, network `dbnet`, secret `db_password`, environment `DB_URL=postgres://chronomap@db:5432/chronomap` ([target additions](building-blocks#compose-target)).
- Kubernetes: a Job (or an init step) with the same pattern as [topics](topics#deployment); `kubectl` waits for completion before the store Deployment rolls out.
- Network access: [db access rules](db#access).

## Safety {#safety}

- It runs with the owner role, the store with `store_rw`; a bug in the running store cannot change the schema.
- A failed migration leaves the transaction rolled back and the store does not start.
- Before a destructive migration take a `pg_dump` ([backup](db#backup)).

## Tests {#testing}

Migrations are applied from scratch to a PostGIS test container on every integration run, and the result is compared with the schema file ([strategy](quality-roadmap#test-strategy)).
