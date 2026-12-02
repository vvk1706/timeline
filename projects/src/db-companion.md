title: Container: db-companion
group: container
order: 61
status: planned Not built. A read-only window on the database for the operator (D23). Technology is decided later (Q22).
summary: The operator's read-only view of the database, the counterpart of the Kafka companion. Browse tables, follow relations, run read-only queries. It cannot change anything.
---
## Role {#role}

db-companion lets the operator look inside the database: dictionaries, cohorts, connections, sources, job projections, the outbox. It answers "what is actually stored" without writing a query tool each time. Like the [Kafka UI](kafka-ui) it is **an operator tool, not part of the product**: no other container depends on it, and it can be stopped at any time.

> **Implementation status.** Not built; neither is the [database](db) it would read.

## Read-only guarantee {#readonly}

D23. The companion must be unable to change data, even if the operator or a bug tries to:

| Layer | Rule |
|---|---|
| Database role | A dedicated role (for example `companion_ro`) with `SELECT` only on the schema. No `INSERT`, `UPDATE`, `DELETE`, no DDL, no `COPY ... TO` of files, no function creation. |
| Session | `default_transaction_read_only = on`, a statement timeout, a row limit per result, a small connection pool. |
| Network | Only `dbnet` (internal) and `uinet` for the published port. It has no route to Kafka or the internet. |
| Secrets | A password of its own, mounted as a file; not the store's password. |
| Replica (later) | It may read from a read-only replica so heavy queries never slow the store (Q22). |

This is the single, deliberate exception to P2 for **reading**: `store` is still the only container that writes and the only one the application uses. web and agents still have no database access ([db access](db#access)).

## Functions {#functions}

| Function | Description |
|---|---|
| Browse | Tables and views with paging, sorting, filters; foreign keys are links to the referenced row. |
| Entity views | A cohort with its entities, locations, sources and **connections**; a connection with both endpoints; a dictionary row with its names and relations. |
| Query | Read-only SQL with a timeout and row limit; saved queries. |
| Schema | Tables, columns, indexes, and the schema version ([migrate](migrate)). |
| Export | Result sets as CSV or JSON, size-limited. |
| Health | Sizes, row counts, bloat, slow statements, replication lag if a replica exists. |

Large text (raw documents, descriptions) is shown in full on request and folded by default, because description fields have no length limit (D22).

## Deployment (proposed) {#deployment}

- Image: decided with the technology (an off-the-shelf database web client or our own server-rendered pages).
- Networks: `dbnet` and `uinet`. It is **not** on `busnet`.
- Host port 8082, loopback only (D11, D20 pattern); Kubernetes NodePort 31082, with a NetworkPolicy that admits only this pod to the database next to store and migrate. Proposed, not reserved.
- Environment: database host, database name, role, password file.
- Same hardening as the other containers ([building blocks](building-blocks#hardening)).

## Risks {#risks}

- It exposes everything stored. Loopback only and no login are acceptable on one machine (D11); before any non-local use it needs authentication.
- Long-running queries can hurt the store. Mitigation: timeouts, pool limit, replica.
- A tool with its own SQL editor tempts people to fix data by hand. Fixes go through the [command-center](command-center#functions) or the review, never around the store.

## Open decisions {#open}

Q22 in [quality and roadmap](quality-roadmap#questions): off-the-shelf or own tool, one role or per-schema roles, replica or direct reads, whether the `setting` and `outbox` tables are visible, and whether the connection and cohort views are custom pages.
