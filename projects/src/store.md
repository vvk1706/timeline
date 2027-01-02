title: Container: store
group: container
order: 30
status: partial Built: command consumer, processed_message, outbox relay, handlers for dictionaries, cohorts, connections, review and categories, and the first query kinds. Not built: job projections, lookup service, AST query compiler, migrate and topics subcommands.
summary: The only container with a database connection. It consumes commands, keeps the projections, answers query and lookup requests by running compiled SQL, and publishes change events from a transactional outbox.
---
## Role {#role}

store is the **only** component with database credentials and the only one on the database network ([db](db#access)). It is stateless apart from the database and can be scaled by partition. web and agents see data only as Kafka messages ([APIs](apis#bus-api)).

> **Implementation status.** Built in `cmd/store` and `internal/store` on top of `internal/bus`; it runs as the `store` compose service against the built [db](db). Web uses it when `KAFKA_BROKERS` is set and falls back to the mock otherwise ([web](web#backend)). Since 0.5 it also handles manual edits and the four delete commands ([manual edit](store#manual-edit)). Not yet built: job projections, `lookup.requests`, the AST compiler (queries are fixed kinds for now), `setting.set`, `entity.merge`, and the `migrate` and `topics` subcommands. Migrations and topics are still applied by the db image and `kafka/create-topics.sh`. There is no Kubernetes manifest for the store yet. Tests: unit tests run by default; the 8 database tests need `TEST_DB_URL`.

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
| Conversation writer (0.6) | Consume `chat.messages` and `agent.log` and write `conversation`, `conversation_message` and `agent_log` ([below](store#conversations)). |
| Outbox relay | Publish rows of the `outbox` table as `cohort.published` and `dictionary.changed`, then mark them sent. |
| Migrations and topics | The same image later runs the one-shot commands `store migrate` and `store topics` ([migrate](migrate), [topics](topics)). |

## Command handlers {#commands}

Commands on `store.commands` (type names follow the envelope convention `name.vN`, see [event-driven design](event-driven-design#envelope)):

| Command | Effect |
|---|---|
| `raw_document.save` (built) | Insert a cleaned document keyed by its sha256 id; no effect if it exists. |
| `entity.upsert`, `location.upsert` (built) | Create or update a dictionary row with names, life span, external ids, status and `created_by_job`. Emits `dictionary.changed`. With `edited_by` it is a manual edit ([below](store#manual-edit)). |
| `cohort.upsert` (built) | Create or merge a cohort with its sources; applies the publish policy of the sender's status ([agents](agents#publishing)). Emits `cohort.published`. A proposal that matches a candidate is merged into it. Since 0.7 a proposal that matches a **published** cohort is not merged into it: the published cohort stays as it is, and the proposal becomes a candidate of its own with `duplicate_of` set (migration `0005`, [db](db#migration-0005)); the answer carries `duplicate_of`. |
| `review.decide` (built) | Approve or reject a cohort or a connection, or approve every pending generated cohort above a confidence (`cohorts_above`). Approved cohorts become `published`. Since 0.7 the decisions `replace` and `merge` settle a candidate that repeats a published cohort: `replace` copies the candidate's text, dates and links onto that cohort, `merge` only adds its links and sources; either way the cohort keeps its id, status and connections and the candidate is removed. A candidate that repeats a cohort cannot be approved (`conflict`), and the batch skips it. Pick is planned. |
| `category.edit` (built) | Create, update (rename, recolour, reorder), archive, restore or merge a category. `other` cannot be archived or merged away. |
| `connection.upsert` (built), `connection.category.edit` (planned) | Create or merge a connection between two cohorts and edit the connection categories ([connections](data-model#connections)). Applies rules 1 to 4 of the connection rules and starts as `needs_review` when proposed by an agent. |
| `snapshot.save` (built, 0.7) | Insert one row of `snapshot`: the filters of the Map tab under a name ([snapshots](store#snapshots)). |
| `setting.set` (built, 0.7) | Validate and upsert one row of `setting` (`key`, JSON `value`, `updated_at`, `updated_by`) on the request of the [command-center](command-center#settings). Today only `web.edit_enabled` with a boolean value is accepted; anything else is `invalid`. Emits no event: web and the Command Centre read the value with the query `settings`. The audit row and `settings.changed` are planned. |
| `entity.merge` and relation edits | Admin merge with redirects; state relations (D8). Not built. |
| `conversation.complete` (built, 0.7) | Marks a conversation completed by a person (D30): sets `completed_at` and `completed_by` once, creates the `conversation` row if it does not exist yet, deletes nothing and emits no event. Needs `conversation_id` (at most 100 characters) and `completed_by`. |
| `entity.delete`, `location.delete`, `cohort.delete`, `connection.delete` (built, 0.5) | Remove one row by id on the request of a person (G3, D7): payload `{id, edited_by, with_connections?}`; `edited_by` is required. Refused with `conflict` while something points at the row ([rules](data-model#manual-edit)); `cohort.delete` with `with_connections` removes the cohort's connections in the same transaction, and when deleting an unpublished generated candidate cohort it also deletes any newly auto-created (`status = 'auto'`, unedited) entity or location rows that are no longer used by any other cohort, keeping existing ones. Emits `dictionary.changed` or `cohort.published` (and `connection.changed` for each removed connection) with change `deleted`. |

### Manual edits {#manual-edit}

A command with `edited_by` set is a manual edit (0.5). It goes through the same handlers as an agent's, with these differences ([rules](data-model#manual-edit)):

- the row gets `edited_by` and `edited_at = now()` in the same transaction; the emitted event carries `edited_by`;
- a create that matches an existing row (same wikidata id, kind and name, title and year within one, the same pair and category) answers `conflict` and names the existing row; it does not merge;
- a new cohort or connection is `published` unless the command says otherwise, and a connection is `needs_review` while an end is not published; a connection never points at a rejected cohort;
- an update by id writes the form fields (an empty optional field becomes null, a cleared year range is cleared) and keeps `tags`, `generated`, `confidence` and a connection's stored status;
- a delete needs `edited_by`, locks the row, checks the usage counts and refuses with `conflict` and a message that says how many cohorts, connections or other rows still use it.

The query kind `usage` returns the same counts, so web can show them before the person asks. The checks run in the store (G12); web never decides them.

The store stores descriptions as they arrive and applies no length limit (D22); it rejects only an empty required description. Handling rule: for every command, in **one transaction**: check `processed_message (message_id, consumer)`, apply the change, insert the outbox rows, record the message id. A redelivered command has no second effect. Offsets are committed after the transaction.

Reply: a command that sets `reply_to` gets a `command.result.v1` with the same `correlation_id`: `ok`, a `code` (`invalid`, `not_found`, `conflict`, `duplicate`, `internal`), the created `id` or a batch count. A duplicate delivery is answered `ok` with `duplicate=true`. A command without `reply_to` is fire and forget. Field definitions: `internal/bus/messages.go` and [APIs](apis#bus-api).

## Conversations and agent log {#conversations}

Since 0.6 the store persists the dialog and the agents' log (D28). It is the only writer; web and the agents never touch these tables.

- **`HandleChat`** (`internal/store/conversation.go`) consumes `chat.message.v1`. It checks the message (`conversation_id` at most 100 characters, `sender_kind` user or agent, a sender, a `kind` of message, handoff, llm_call or error, non-empty content; there is **no length limit** on the content, D22), creates the `conversation` row on the first message (`started_by` is the first user), and inserts the message with `ON CONFLICT (message_id) DO NOTHING`, so a redelivered message adds no row. A message that is wrong on its merits is logged and dropped, because a retry cannot fix it; only a database failure returns an error and sends the message through the retry topics.
- **`conversation.complete`** (a store command, D30, `conversationComplete`) marks the conversation completed. `HandleChat` never clears the mark, so a late message of the agents is still stored under the completed conversation.
- **`HandleAgentLog`** does the same for `agent.log.v1` into `agent_log` (level one of debug, info, warn, error; an agent, an event and a message are required).
- **Query `conversation`** (params `{id, limit}`) returns the last `limit` messages (default 200, at most 1000) of a conversation, oldest first, with the model, tokens and latency of model calls. Unknown conversations return an empty list.
- **Query `settings`** (0.7) returns every row of the `setting` table, ordered by key. Web reads `web.edit_enabled` from it (cached 3 s); no row means editing is on.
- **Query `dialogs`** (0.7) lists the completed conversations that have at least one message, newest completion first, each with the count of its messages and the first 200 characters of the first message of the person. The Command Centre reads it; the messages of one dialog are read with the query `conversation`.
- **Queries for the Command Centre tables** (0.7): `conversations`, `conversation_messages` and `agent_logs` return the newest 200 rows of the tables `conversation`, `conversation_message` and `agent_log` with every column (text cut at 500 characters); `agent_usage` returns, per agent, the sum of the prompt and completion tokens of its `llm_call` messages, all time and since 00:00 UTC.
- The store does not decide who may read a conversation: any holder of the id can (the id is a random uuid in the browser's cookie; D11 has no login). The tables hold what people typed, so a backup and the read-only role `companion_ro` see it too.

## Snapshots {#snapshots}

(0.7.) **Command `snapshot.save`** (`snapshotSave`, `internal/store/snapshot.go`): payload `{name, description, filters, created_by}`. The name and the description are trimmed; an empty name becomes the time of the save (UTC, `2006-01-02 15:04:05`); a name over 200 or a description over 2000 characters is `invalid`, and so is a filter key outside `f`, `cat`, `ent`, `loc`, `from`, `to`, `q`, `hall`, `hc`. The row is inserted and its id returned in the command result. It emits no event: web and the Command Centre read the list with a short cache. **Query `snapshots`** returns every row of `snapshot`, newest first, with the filters as an object; web caches it for 10 s (a save clears it at once), the Command Centre for 5 s ([data model](data-model#snapshots)).

## Projections {#projections}

The job queue is Kafka, not the database. The store builds read-only tables from event topics so the console can list, filter and review jobs through query requests. `job_event.message_id` is unique, which makes the projection idempotent. Details of the tables: [data model](data-model#jobs).

## Query executor {#queries}

- Input: the query AST sent by web (never SQL), plus paging. Output: a reply with `correlation_id`, page number, total and items.
- Kinds built (`query.run.v1`): `ping`, `categories`, `cohorts` (published, with a place), `candidates` (agent proposals of every review state), `cohort` (one, any status), `connections` (of a cohort). Paging with `offset`, `limit` (cap 5000) and `next`; a page is cut at 900 KB.
- Kinds planned: map markers for a time bucket and filter, facet counts, entity or location trace, dictionary pick, job pages.
- The compiler turns the AST into SQL with bound parameters only; limits per filter and a guard on result size apply ([quality](quality-roadmap#performance), [APIs](apis#query-params)).
- Reads use a read-only role where possible; the database keeps the indexes of [data model](data-model#indexes).
- Replies live on short-retention topics (1 day).

## Outbox relay {#outbox}

The change and its outbox row commit together. A relay polls `outbox` where `sent_at IS NULL` every `OUTBOX_POLL_INTERVAL` (200 ms), publishes with an idempotent producer and `acks=all`, then sets `sent_at`. A crash can duplicate an event but never lose one. Old `processed_message` rows are pruned after `PROCESSED_RETENTION` (168 h).

## Bus use {#bus}

| Produces | `query.replies` (queries and command results), `lookup.replies` (planned), `cohort.published` (also carries `connection.changed.v1`), `dictionary.changed`, `settings.changed` (planned) (outbox) |
|---|---|
| Consumes | `store.commands`, `query.requests`, `chat.messages`, `agent.log` (built; the last two since 0.6); `lookup.requests`, `job.events`, `agent.heartbeat`, `jobs.manual`, `jobs.scheduled` (planned) |

Failed commands go through `store.commands.retry.1m|10m|1h` and finally `store.commands.dlq`; the same holds for `chat.messages` and `agent.log`, which the store reads in the groups `store-chat` and `store-agent-log` ([failure handling](event-driven-design#topics-failure)).

## Process and image {#image}

- Binary `cmd/store` runs the service. The subcommands `migrate` and `topics` are planned. One Dockerfile `cmd/store/Dockerfile`, same pattern as web ([images](building-blocks#images)).
- Networks: `busnet` and `dbnet`. No published port.
- Environment: `KAFKA_BROKERS` (default `kafka:9092`), `DB_URL` (without password), `DB_PASSWORD_FILE` (path of the mounted secret `db_store_password`), `HEALTH_ADDR` (default `:8081`), `OUTBOX_POLL_INTERVAL`, `PROCESSED_RETENTION`. Only store (and migrate) see the database password. The role is `store_rw`.
- Health: `/healthz` on `HEALTH_ADDR` and the `-healthcheck` flag used by the compose healthcheck: process alive, database reachable, Kafka reachable. The console shows "data service unavailable" when store is down; commands wait in Kafka.
- Compose service: `store` in `deployments/docker/docker-compose.yml` (read-only root, `cap_drop: ALL`, `no-new-privileges`, secret `db_store_password`). Kubernetes: no manifest yet.

## Testing {#testing}

Built: unit tests of validation and publish policy (`internal/store/store_test.go`); database tests (`store_db_test.go`) that run against a prepared database given by `TEST_DB_URL` and skip without it; bus tests (`internal/bus`). Planned: integration tests with testcontainers (PostGIS and Kafka): migrations, request/reply, idempotency (same `message_id` twice changes data once), outbox (kill the store between commit and publish), retry and dead letter, ordering per key ([strategy](quality-roadmap#test-strategy)).

## Roadmap {#roadmap}

1. M0: skeleton, command consumer, `processed_message`, outbox relay, hello round trip with web.
2. M1: job projections, lookup service, command handlers for dictionaries and cohorts, review.
3. M2: query executor for map, coverage and list; web drops the mock.
4. M3: full query compiler (AST), facets, categories admin, saved views.
