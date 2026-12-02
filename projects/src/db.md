title: Container: db
group: container
order: 60
status: planned Not built. Target image postgis/postgis:16-3.4, volume pgdata, internal network dbnet.
summary: PostgreSQL with PostGIS, the single source of truth for history data. Reachable only from store and the migrate job on an internal network.
---
## Role {#role}

db holds dictionaries, cohorts, sources, raw documents, the job projections and the messaging bookkeeping ([data model](data-model#overview)). It is a plain database with no logic of its own. Every application read and write comes from [store](store); the [db-companion](db-companion) only observes.

> **Implementation status.** Not built. No `db` service exists in `deployments/docker` or `deployments/k8s`, and `migrations/` does not exist. The compose fragment is in [target additions](building-blocks#compose-target).

## Image and storage {#image}

- Image `postgis/postgis:16-3.4` (upstream, not rebuilt). If a thin image of our own becomes useful, it follows D14.
- Volume `pgdata` mounted at `/var/lib/postgresql/data` (Kubernetes: a StatefulSet with a volumeClaimTemplate, like [kafka](kafka#config)).
- Database `chronomap`, owner role `chronomap` (used by migrate only). The password comes from a secret file (`POSTGRES_PASSWORD_FILE`), never from the environment.
- Extensions needed by the schema: `postgis` and `pg_trgm` (name search), created by the first migration ([SQL schema](data-model#sql)).

## Access {#access}

P2. Only `store` and `migrate` can reach the database for **writing**. The [db-companion](db-companion) reads it for the operator, through a role that cannot write (D23).

| Rule | How |
|---|---|
| Separate network | `dbnet`, Docker `internal: true`, members: db, store, migrate and (planned) the db-companion. web, agents, kafka and the other companions are not on it. |
| Kubernetes | A NetworkPolicy that admits only pods labelled for the store and the migrate Job (planned, same pattern as `networkpolicy.yaml` for kafka). |
| No published port | Nothing is mapped to the host. For a manual look use `docker compose exec db psql` or `kubectl exec`. |
| Roles | `chronomap` (owner, migrations), `store_rw` (the running store: DML on the schema, no DDL), `companion_ro` (the db-companion: `SELECT` only, read-only sessions, timeouts). A read-only role for the query executor is optional. |
| Secrets | Only store and migrate mount the `db_password` secret; the db-companion has a password of its own for its read-only role. |

## Health {#health}

`pg_isready -U chronomap` every 5 s, 10 retries. Store and migrate start only after the database is healthy ([start order](building-blocks#compose)).

## Backup {#backup}

Planned: a nightly `pg_dump` to a mounted volume with a documented restore. The Kafka log is not a backup of record, but it can rebuild the projections ([deployment rules](building-blocks#deployment)); do not rely on it for dictionaries or cohorts that were edited by hand.

## Sizing {#sizing}

Design target: up to 1 million cohorts with the indexes in [data model](data-model#indexes). Time-bucket page under 200 ms at the store ([performance](quality-roadmap#performance)). Nothing is measured yet.
