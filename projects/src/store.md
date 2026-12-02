title: Container: store
group: container
order: 30
status: planned Not built. M0 builds the skeleton (command consumer, processed_message, outbox relay); M1 and M2 add handlers and queries.
summary: The only container with a database connection. It consumes commands, keeps the projections, answers query and lookup requests by running compiled SQL, and publishes change events from a transactional outbox.
---
## Role {#role}

store is the **only** component with database credentials and the only one on the database network ([db](db#access)). It is stateless apart from the database and can be scaled by partition. web and agents see data only as Kafka messages ([APIs](apis#bus-api)).

> **Implementation status.** Not built. The repository has no `cmd/store`, no `internal/bus`, no `migrations/`. Today web reads an in-memory mock ([web](web#backend)).

## The boundary {#boundary}

P2 / G12. The boundary of the store is its set of topics and nothing else:

- In: commands that change data, requests that read data, events that feed projections.
- Out: replies, and change events through the outbox.
- Never: a direct call from another container, or a SQL statement written by another container. A query travels as an AST and is compiled to parameterised SQL inside the store ([query executor](store#queries)).

## Responsibilities {#responsibilities}

| Part | What it does |
|---|---|
| Command handlers | Consume `store.commands` and write dictionaries, cohorts, raw documents, review decisions and category edits. Each command is validated, deduplicated and applied in one transaction. |
| Projections | Consume `jobs.manual`, `jobs.scheduled`, `job.events` and `agent.heartbeat` and keep `job`, `job_event`, `job_result`, `agent_status` up to date ([data model](data-model#jobs)). |
| Query executor | Consume `query.requests`, compile the AST to SQL, run it, publish a paged reply on `query.replies`. |
| Lookup service | Answer `lookup.requests` from the Resolver on `lookup.replies`. |
| Outbox relay | Publish rows of the `outbox` table as `cohort.published` and `dictionary.changed`, then mark them sent. |
| Migrations and topics | The same image later runs the one-shot commands `store migrate` and `store topics` ([migrate](migrate), [topics](topics)). |

## Command handlers {#commands}

Commands on `store.commands` (type names follow the envelope convention `name.vN`, see [event-driven design](event-driven-design#envelope)):

| Command | Effect |
|---|---|
| `raw_document.save` | Insert a cleaned document keyed by its sha256 id; no effect if it exists. |
| `entity.upsert`, `location.upsert` | Create or update a dictionary row with names, life span, external ids, status and `created_by_job`. Emits `dictionary.changed`. |
| `cohort.upsert` | Create or merge a cohort with its sources; applies the publish policy of the sender's status ([agents](agents#publishing)). Emits `cohort.published`. |
| `review.decide` | Approve, reject, merge or pick a candidate. Approved cohorts become `published`. |
| `category.edit` | Create, rename, recolour, merge or archive a category. |
| `connection.upsert`, `connection.category.edit` (planned) | Create or merge a connection between two cohorts and edit the connection categories ([connections](data-model#connections)). Applies rules 1 to 4 of the connection rules and starts as `needs_review` when proposed by an agent. |
| `setting.set` (planned) | Validate and write a runtime setting and an audit row from the [command-center](command-center#settings); emits `settings.changed`. |
| `entity.merge` and relation edits | Admin merge with redirects; state relations (D8). |

The store stores descriptions as they arrive and applies no length limit (D22); it rejects only an empty required description. Handling rule: for every command, in **one transaction**: check `processed_message (message_id, consumer)`, apply the change, insert the outbox rows, record the message id. A redelivered command has no second effect. Offsets are committed after the transaction.

## Projections {#projections}

The job queue is Kafka, not the database. The store builds read-only tables from event topics so the console can list, filter and review jobs through query requests. `job_event.message_id` is unique, which makes the projection idempotent. Details of the tables: [data model](data-model#jobs).

## Query executor {#queries}

- Input: the query AST sent by web (never SQL), plus paging. Output: a reply with `correlation_id`, page number, total and items.
- Kinds: map (markers for a time bucket and filter), facet counts, list, cohort detail, entity or location trace, dictionary pick, categories, job pages, connections of a cohort (planned).
- The compiler turns the AST into SQL with bound parameters only; limits per filter and a guard on result size apply ([quality](quality-roadmap#performance), [APIs](apis#query-params)).
- Reads use a read-only role where possible; the database keeps the indexes of [data model](data-model#indexes).
- Replies live on short-retention topics (1 day).

## Outbox relay {#outbox}

The change and its outbox row commit together. A relay polls `outbox` where `sent_at IS NULL` every `OUTBOX_POLL_INTERVAL` (200 ms), publishes with an idempotent producer and `acks=all`, then sets `sent_at`. A crash can duplicate an event but never lose one. Old `processed_message` rows are pruned after `PROCESSED_RETENTION` (168 h).

## Bus use {#bus}

| Produces | `query.replies`, `lookup.replies`, `cohort.published`, `dictionary.changed`, `settings.changed` (planned) (outbox) |
|---|---|
| Consumes | `store.commands`, `query.requests`, `lookup.requests`, `job.events`, `agent.heartbeat`, `jobs.manual`, `jobs.scheduled` |

Failed commands go through `store.commands.retry.1m|10m|1h` and finally `store.commands.dlq` ([failure handling](event-driven-design#topics-failure)).

## Process and image {#image}

- Binary `cmd/store` (planned) with subcommands `run` (default), `migrate`, `topics`. One Dockerfile `cmd/store/Dockerfile`, same pattern as web ([images](building-blocks#images)).
- Networks: `busnet` and `dbnet`. No published port.
- Environment: `KAFKA_BROKERS`, `DB_URL`, `OUTBOX_POLL_INTERVAL`, `PROCESSED_RETENTION`. The database password is a mounted secret; only store (and migrate) see it.
- Health: process alive, database reachable, Kafka reachable. The console shows "data service unavailable" when store is down; commands wait in Kafka.
- Compose service: [target additions](building-blocks#compose-target).

## Testing {#testing}

Integration tests with testcontainers (PostGIS and Kafka): migrations, request/reply, idempotency (same `message_id` twice changes data once), outbox (kill the store between commit and publish), retry and dead letter, ordering per key ([strategy](quality-roadmap#test-strategy)).

## Roadmap {#roadmap}

1. M0: skeleton, command consumer, `processed_message`, outbox relay, hello round trip with web.
2. M1: job projections, lookup service, command handlers for dictionaries and cohorts, review.
3. M2: query executor for map, coverage and list; web drops the mock.
4. M3: full query compiler (AST), facets, categories admin, saved views.
