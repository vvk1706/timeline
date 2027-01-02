# Kafka messages

The Kafka contract lives in `internal/bus` (`envelope.go`, `topics.go`, `messages.go`, `kafka.go`,
`request.go`). All services share these types, so the Go structs are the schema.

## Conventions

* Every record value is one JSON **envelope**. Consumers ignore unknown fields; changes are additive only.
* Message types are named `<noun>.<verb>.v<N>`, for example `cohort.upsert.v1`.
* The record **key** decides the partition. Messages that must stay in order share a key (see the tables).
* Optional payload fields are pointers or nil slices: **absent means "leave unchanged"** on an update.
* Text descriptions have no length limit (D22).
* Year numbers are signed: `-44` is 44 BCE; there is no year 0.

## Envelope

`bus.Envelope` wraps every payload.

| Field | JSON | Type | Meaning |
|---|---|---|---|
| `MessageID` | `message_id` | string (UUID v4) | Unique id and idempotency key. Required, validated on receipt |
| `CorrelationID` | `correlation_id` | string | Ties a reply to its request. Defaults to `message_id` of the first message |
| `CausationID` | `causation_id` | string | `message_id` of the message that caused this one |
| `Type` | `type` | string | Message type, for example `cohort.upsert.v1`. Required |
| `SchemaVersion` | `schema_version` | int | Always `1` today |
| `CreatedAt` | `created_at` | RFC 3339 time (UTC) | Creation time |
| `Producer` | `producer` | string | `web`, `store`, `agents` or `command-center` (the last sends queries and, since v0.7, `setting.set.v1`) |
| `JobID` | `job_id` | string | Job a message belongs to, copied into replies |
| `ReplyTo` | `reply_to` | string | Topic for the answer. Empty means fire and forget |
| `Payload` | `payload` | JSON | The type-specific body |

Example:

```json
{
  "message_id": "5b3c0a52-3f0e-4a6e-9c1f-0d2d5f0b7a11",
  "correlation_id": "5b3c0a52-3f0e-4a6e-9c1f-0d2d5f0b7a11",
  "type": "review.decide.v1",
  "schema_version": 1,
  "created_at": "2026-12-13T05:32:23.652Z",
  "producer": "web",
  "reply_to": "query.replies",
  "payload": { "target": "cohort", "id": 18, "decision": "approve" }
}
```

Helper functions:

| Function | Purpose |
|---|---|
| `NewEnvelope(producer, type, payload)` | Marshals the payload, sets a new `message_id`, `correlation_id = message_id`, `schema_version = 1` |
| `Envelope.Reply(producer, type, payload)` | Builds the answer: same `correlation_id`, `causation_id` = request id, same `job_id` |
| `Envelope.Decode(&v)` | Unmarshals the payload |
| `ParseEnvelope(bytes)` | Parses a record value; rejects a missing `type` or a `message_id` that is not a UUID |

## Topics

Created by `kafka/create-topics.sh` (idempotent): 6 partitions, replication factor 1, broker retention 30 days,
automatic topic creation disabled.

| Topic | Kind | Config | Producer | Consumer | Carries |
|---|---|---|---|---|---|
| `store.commands` | command | default | web, agents (resolver), command-center (`setting.set.v1`) | store (group `store`); command-center (`Listener`) | The fifteen store commands |
| `query.requests` | request | retention 1 day | web, agents, command-center | store (group `store-query`); command-center (`Listener`) | `query.run.v1` |
| `query.replies` | reply | retention 1 day | store | web, agents, command-center (`Listener`, no group) | `query.reply.v1`, `command.result.v1` |
| `cohort.published` | event | default | store (outbox) | web, command-center (`Listener`) | `cohort.published.v1`, `connection.changed.v1` |
| `dictionary.changed` | event | **compacted**, key = dictionary row id | store (outbox) | web, command-center (`Listener`) | `dictionary.changed.v1` |
| `jobs.manual` | command | default | agents (concierge); web (`build_connections`, v0.7) | agents (researcher, connector); command-center (`Listener`) | `job.requested.v1` |
| `jobs.scheduled` | command | default | planned | planned; command-center (`Listener`) | job requests from a scheduler |
| `job.control` | command | default | planned | planned; command-center (`Listener`) | job control (cancel, ...) |
| `job.events` | event | default | agents (researcher, resolver) | command-center (`Listener`, display only); store projection planned | `job.progress/warning/finished.v1` |
| `agent.heartbeat` | event | default | agents | command-center (`Listener`, agent health); store projection planned | `agent.heartbeat.v1` |
| `doc.fetched` | command | default | planned | planned | fetched documents |
| `cohort.candidates` | command | default | agents (researcher) | agents (resolver) | `cohort.candidates.v1` |
| `chat.messages` | event | default, key = conversation id | web, agents | agents (concierge), store (group `store-chat`) | `chat.message.v1` (v0.6) |
| `agent.log` | event | default, key = agent name | agents | store (group `store-agent-log`) | `agent.log.v1` (v0.6) |
| `lookup.requests` / `lookup.replies` | request/reply | retention 1 day | planned | planned | authority lookups (Wikidata, GeoNames, Pleiades) |

Constants exist in Go for every topic of `topics.go` (including `chat.messages`, `agent.log` and
`cohort.candidates`); `doc.fetched`, `lookup.requests` and `lookup.replies` are created by the script but have no Go
constant yet.

### Retry and dead-letter topics

For each consumed pipeline topic (`jobs.manual`, `jobs.scheduled`, `store.commands`, `doc.fetched`,
`cohort.candidates`, `chat.messages`, `agent.log`) the script creates:

```text
<topic>.retry.1m    <topic>.retry.10m    <topic>.retry.1h    <topic>.dlq
```

Consumed with retry handling today: `store.commands`, `chat.messages` and `agent.log` (store), `jobs.manual`
(researcher) and `cohort.candidates` (resolver). Rules (`bus.Consumer`):

1. A record that cannot be parsed as an envelope (**poison**) goes straight to `<topic>.dlq`.
2. A handler that returns an error moves the record, unchanged, to the next tier; after `retry.1h` it goes to `<topic>.dlq`.
3. The mover adds two headers: `error` (the cause) and `failed_topic` (the topic it failed on).
4. A record read from a retry tier waits until `record timestamp + delay` (1 m, 10 m, 1 h) before it is handled.
5. Topics not listed as retry topics (`query.requests`) drop a failed message with a log line.
6. If the move itself fails, the record is retried in place after one second; it is never skipped.

## Request/reply mechanics

`bus.Requester` implements request/reply on two topics.

1. The caller creates an envelope with `reply_to` set to `query.replies` and registers a waiter for its `correlation_id`.
2. It publishes the envelope and waits for a reply with the same `correlation_id`.
3. The `Listener` on `query.replies` hands every parseable envelope to `Requester.Deliver`. Replies nobody waits for are dropped.
4. Timeout: 5 s per page and per command (`remote.queryTimeout`, `remote.commandTimeout`); on expiry `bus.ErrTimeout` is returned and the waiter is removed.

`Requester.Query` follows pages automatically (`rep.Next > offset` means another page) and merges all items.
`Requester.Command` returns an error when `command.result.v1` has `ok: false`.

Keys: queries use the query `kind`; commands use the message type; replies use the correlation id; events use
the row id (connections: `"c"` + id).

---

## Commands on `store.commands`

Any command may set `reply_to`. The store then answers with `command.result.v1` carrying the same
correlation id. Without `reply_to` the command is fire and forget. A redelivered command (same `message_id`)
has no second effect and is answered `ok: true, duplicate: true`.

Everything inside one command runs in **one database transaction**, including the outbox rows.

### `category.edit.v1`

Payload `CategoryEdit`. Creates or changes a category.

| Field | Type | Req. | Notes |
|---|---|---|---|
| `action` | string | yes | `create`, `update`, `archive`, `restore`, `merge` |
| `slug` | string | yes | `^[a-z0-9][a-z0-9_-]{0,63}$` |
| `name` | string? | create | Not empty when given |
| `description` | string? | | Shown to the extractor |
| `colour` | string? | | `#rrggbb`; default `#888888` |
| `glyph` | string? | | One of `circle square diamond triangle cross star swords arrow book`; default `circle` |
| `sort_order` | int? | | Default 0 |
| `merge_into` | string | merge | Slug of another **active** category |

Behaviour: `create` fails with `conflict` if the slug exists. `archive` hides the category from pickers (cohorts keep
it). `merge` moves all cohorts to `merge_into`, archives the source and records `merged_into_id` (a redirect: later
cohorts using the old slug resolve to the target, up to 10 hops). `other` can be neither archived nor merged away.
Result: `id`, plus `created` on create and `count` (cohorts moved) on merge. **No event is emitted.**

### `entity.upsert.v1`

Payload `EntityUpsert`. Creates or updates a dictionary row for *who*.

| Field | Type | Notes |
|---|---|---|
| `id` | int64 | Optional. With id the row must exist (`not_found` otherwise) |
| `kind` | string | Required. `person country empire dynasty organisation people religion work other` |
| `name` | string | Required |
| `description`, `wikipedia_url`, `image_url` | string? | |
| `wikidata_id` | string? | |
| `start_year`, `end_year` | int? | Signed, not 0, not before -300000 |
| `home_location_id` | int64? | |
| `significance` | int? | 0..100 |
| `status` | string | `verified`, `auto` (default), `disputed` |
| `names` | NameVariant[] | If present, **replaces** all alias rows; absent leaves them |
| `edited_by` | string | Optional (v0.5). Marks a manual edit: stamps `edited_by`/`edited_at` and refuses matching creates with `conflict` |

Matching order: `id`, then `wikidata_id`, then `kind` + case-insensitive `name` (and `start_year` when both rows
have one; merged rows are ignored). An agent that asks twice gets the same row. On update, absent fields keep their value.
Result: `id`, `created`. Event: `dictionary.changed.v1` on `dictionary.changed`.

### `location.upsert.v1`

Payload `LocationUpsert`. Creates or updates a dictionary row for *where*.

| Field | Type | Notes |
|---|---|---|
| `id` | int64 | Optional; must exist |
| `kind` | string | Required. `city site region country_area sea river mountain island route other` |
| `name` | string | Required |
| `lon`, `lat` | float64? | Must be given together; -180..180 and -90..90. Sets a PostGIS point (SRID 4326) |
| `precision` | string | `exact`, `approximate` (default), `area` |
| `parent_id` | int64? | |
| `geonames_id` | int64? | |
| `pleiades_id`, `wikidata_id` | string? | |
| `significance` | int? | 0..100 |
| `status` | string | `verified`, `auto`, `disputed` |
| `names` | NameVariant[] | Replaces alias rows when present |
| `edited_by` | string | Optional (v0.5). Marks a manual edit: stamps `edited_by`/`edited_at` and refuses matching creates with `conflict` |

Matching order: `id`, then any of `wikidata_id`/`geonames_id`/`pleiades_id`, then `kind` + case-insensitive `name`.
Result: `id`, `created`. Event: `dictionary.changed.v1`.

### `cohort.upsert.v1`

Payload `CohortUpsert`. Creates, merges or updates a cohort.

| Field | Type | Notes |
|---|---|---|
| `id` | int64 | With id: update that row (`not_found` if missing) |
| `title`, `summary` | string | Required, not blank |
| `category` | string | Slug. An unknown slug is stored as `other` and kept as tag `proposed-category:<slug>` |
| `tags` | string[] | |
| `year_from`, `year_to` | int | Required, signed, not 0, `from <= to`, `from >= -300000` |
| `month_from`, `day_from`, `month_to`, `day_to` | int? | 1..12 / 1..31; not allowed when `year_from < -3000` |
| `calendar` | string | `gregorian` (default) or `julian` |
| `calendar_inferred` | bool | True when the calendar was chosen by the 1582 rule, not stated |
| `precision_from`, `precision_to` | string | `day month year decade century millennium approximate`; default `year` |
| `display_date` | string | The date as written, e.g. `c. 1495-1498` |
| `significance` | int? | 0..100, default 0 |
| `confidence` | float | 0..1 |
| `status` | string | `draft published rejected needs_review`; empty applies the publish policy |
| `auto_publish` | bool | Input to the publish policy only; not stored |
| `generated` | bool | True when proposed by an agent |
| `entities` | EntityRef[] | `{id, role}`; role `actor` (default) `target ruler author participant` |
| `locations` | LocationRef[] | `{id, role}`; role `where` (default) `from to via area` |
| `sources` | SourceRef[] | Matched by `url`, created if new |
| `edited_by` | string | Optional (v0.5). Marks a manual edit: stamps `edited_by`/`edited_at`, refuses near-duplicate merges (`conflict`), publishes new cohorts by default, and leaves agent bookkeeping untouched on update |

Behaviour:

1. **Update by id**: the row is locked; `entities`/`locations` replace the links only when the slice is present.
2. **Near-duplicate** (no `id`): an existing cohort with the same title ignoring case, `year_from` within +-1,
   status not `rejected` and `duplicate_of IS NULL` is the match.
   * The match is **not published** (a candidate that waits): the higher confidence wins, sources and links are
     unioned. Result: `duplicate: true`, `id` of the existing cohort.
   * The match is **published** (v0.7): the published cohort is left as it is. The message becomes a new candidate of
     its own with `duplicate_of` = the published cohort, status `needs_review` (never `published`). Result: `created: true`,
     `id` of the new candidate, `duplicate_of` = the published cohort. A second proposal of the same fact joins that
     candidate (`duplicate: true`) instead of making a third row.
   * With `edited_by` (a person's own create) a match is always refused with `conflict`.
3. **New cohort** needs at least one entity, one location and one source (`invalid` otherwise).
4. **Publish policy** when `status` is empty: confidence `< 0.5` -> `rejected`; `auto_publish` and confidence `>= 0.8`
   and `>= 2` sources -> `published`; otherwise `needs_review`.
5. After every change the `cohort_decade` time buckets are rebuilt (see [Database](database.md#time-buckets)).

Result: `id`, `created`, `duplicate`. Event: `cohort.published.v1` with `change` = `created` or `updated`.

### `connection.upsert.v1`

Payload `ConnectionUpsert`. Creates or updates a link between two cohorts.

| Field | Type | Notes |
|---|---|---|
| `id` | int64 | Optional; must exist |
| `from_cohort_id`, `to_cohort_id` | int64 | Both must exist, must differ, neither may be `rejected` |
| `direction` | string | `forward` (default) or `both` |
| `category` | string | Slug of a `connection_category`; unknown -> `invalid` (merged categories are followed) |
| `description`, `effect` | string | Required, not blank |
| `effect_reverse` | string? | Only with `direction = both` |
| `status` | string | Default `needs_review` |
| `confidence` | float | 0..1 |
| `generated` | bool | |
| `sources` | SourceRef[] | Stored in `connection_source` |
| `edited_by` | string | Optional (v0.5). Marks a manual edit: stamps `edited_by`/`edited_at`, refuses duplicate pair/category (`conflict`), publishes by default (downgraded to `needs_review` if an end is unpublished), keeps existing status on update when empty |

Rules: a two-way link is stored once with the **lower cohort id as `from`**. The same pair and category exists once
(a repeat updates it and keeps the greater confidence). A connection requested as `published` is downgraded to
`needs_review` unless both cohorts are published.
Result: `id`, `created`. Event: `connection.changed.v1` on `cohort.published` (key `c<id>`).

### `review.decide.v1`

Payload `ReviewDecide`. Approves or rejects.

| Field | Type | Notes |
|---|---|---|
| `target` | string | `cohort`, `connection` or `cohorts_above` |
| `id` | int64 | For `cohort` and `connection` |
| `decision` | string | `approve` or `reject`; for a candidate that repeats a cohort (v0.7) `replace` or `merge` |
| `min_confidence` | float? | Required 0..1 for `cohorts_above` |
| `note` | string | Accepted, currently unused |

Behaviour:

* `cohort`: approve -> `published`, reject -> `rejected`. Rejecting also rejects every connection that touches the cohort.
  No change when the status already equals the target. Result: `id`, `count` (0 or 1).
* `cohorts_above`: batch over cohorts with `status = needs_review`, `generated = true` and `confidence >= min_confidence`,
  in id order. Result: `ids`, `count`.
* A candidate that repeats a published cohort (`duplicate_of` set, v0.7) cannot be approved, alone or in a batch
  (`conflict`); the batch `cohorts_above` skips it. It can be rejected like any candidate.
* `replace` and `merge` (v0.7, target `cohort`, `id` = the candidate): the candidate is settled into the cohort it
  repeats and then removed (its own connections go with it; `cohort.published.v1` with `status = deleted` is sent for it).
  The existing cohort keeps its id, status and connections and gets `cohort.published.v1` with `change = updated`.
  `replace` copies title, summary, category, dates, calendar, precision and display date from the candidate, replaces the
  entity, place and source links with the candidate's, and keeps the higher confidence. `merge` keeps the existing text and
  dates and only adds the candidate's entity, place and source links and the higher confidence. `conflict` when the cohort
  does not repeat another one or was already rejected; `not_found` for an unknown id. Result: `id` = the existing cohort, `count` 1.
* `connection`: approve needs both cohorts `published` (`conflict` otherwise); reject always works.
  Event: `connection.changed.v1` with `change = reviewed`.

Event for each changed cohort: `cohort.published.v1` with `change = reviewed`.

### `connection.category.new.v1` (v0.7)

Payload `ConnCategoryNew`: `slug` (lower-case letters, digits, `-`, `_`), `name`, `description` (what the connection builder reads), `colour` (`#rrggbb`, default `#888888`), `is_directed`. Adds a connection category; a slug that exists is a `conflict`. Sent by `web` from the Agents tab.

A connection proposed by the connection builder is an ordinary `connection.upsert.v1` with `generated = true`, `confidence` and `status = needs_review`: it is never published by an agent. A person accepts or rejects it with `review.decide.v1` (`target = connection`); accepting needs both cohorts published.

### `entity.delete.v1`, `location.delete.v1`, `cohort.delete.v1`, `connection.delete.v1`

Payload `RowDelete` (v0.5). Removes one row on request of a person.

| Field | Type | Notes |
|---|---|---|
| `id` | int64 | Required |
| `edited_by` | string | Required (non-blank); recorded in change events |
| `with_connections` | bool | `cohort.delete.v1` only: deletes connections touching the cohort instead of refusing |

Behaviour: refuses with `conflict` if an entity or location is used by cohorts or other rows (child places, merged rows,
entity homes), or if a cohort still has connections without `with_connections`. Emits `change: "deleted"` on
`dictionary.changed` or `cohort.published`.

### `conversation.complete.v1`

Payload `ConversationComplete` (v0.7). A person completes a dialog on the Agents tab.

| Field | Type | Notes |
|---|---|---|
| `conversation_id` | string | Required, at most 100 characters |
| `completed_by` | string | Required (non-blank) |

Behaviour: sets `conversation.completed_at` and `completed_by` once; creates the row if no message has arrived yet (so a
message still in flight is not lost); completing again changes nothing. Messages are not moved or deleted. No event.

### `setting.set.v1`

Payload `SettingSet` (v0.7). The Command Centre switches a runtime setting.

| Field | Type | Notes |
|---|---|---|
| `key` | string | Only `web.edit_enabled` is known; any other key is `invalid` |
| `value` | JSON | A boolean for `web.edit_enabled` (`true` = editing in web allowed); anything else is `invalid` |
| `edited_by` | string | `command-center`; stored as `setting.updated_by` |

Behaviour: upserts the row of table `setting` (`updated_at` = now). No event is emitted: web and the Command Centre read
the value with the query kind `settings`; web caches the answer for 3 s.

### `snapshot.save.v1`

Payload `SnapshotSave` (v0.7). `web` stores the filters of the Map tab.

| Field | Type | Notes |
|---|---|---|
| `name` | string | At most 200 characters; empty becomes the UTC time of the save (`2006-01-02 15:04:05`) |
| `description` | string | Optional, at most 2000 characters |
| `filters` | object | Filter name to list of strings. Allowed names: `bus.SnapshotKeys` (the Map query parameters without `sel`, `csel`, `cs`, `es`, `ls`); any other name is `invalid` |
| `created_by` | string | Editor id of web |

Behaviour: inserts one row into table `snapshot`. Result: `id`. No event; the list is read with the query kind `snapshots`.

### `raw_document.save.v1`

Payload `RawDocumentSave`. Stores a cleaned document under its SHA-256.

| Field | Type | Notes |
|---|---|---|
| `id` | string | Must equal the hex SHA-256 of `body` (`invalid` otherwise) |
| `url` | string | Required |
| `body` | string | The cleaned text |
| `content_type` | string | |
| `http_status` | int | 0 is stored as NULL |

`INSERT ... ON CONFLICT DO NOTHING`: saving the same document twice has no effect. Result: `created` is true only for
a new row. No event.

---

## Command result

### `command.result.v1`

Payload `CommandResult`, published by the store to the topic in `reply_to` (key = correlation id).

| Field | Type | Meaning |
|---|---|---|
| `ok` | bool | False when the command was rejected on its merits |
| `code` | string | `invalid`, `not_found`, `conflict`, `duplicate`, `internal` (constants `ResultCode*`) |
| `error` | string | Human text when `ok` is false |
| `duplicate` | bool | The command was already processed, or a cohort was merged into a near-duplicate candidate |
| `duplicate_of` | int64 | v0.7: set when a created cohort repeats a published cohort; the id of that cohort |
| `id` | int64 | Row created or changed |
| `ids` | int64[] | Batch decisions |
| `count` | int | Rows affected |
| `created` | bool | A new row was created |

Codes in use today: `invalid` (validation, SQLSTATE class 22/23), `not_found`, `conflict` (SQLSTATE 23505, rejected-cohort
link, unpublished ends). `duplicate` and `internal` are defined but the store reports duplicates with the `duplicate`
flag, not the code.

Example of a rejected command:

```json
{ "ok": false, "code": "invalid", "error": "years 5..3 are not valid (signed, no year 0, from <= to, not before -300000)" }
```

---

## Queries

### `query.run.v1`

Sent on `query.requests` (key = kind). Payload `QueryRun`. **Never SQL**: `kind` selects a compiled query.

| Field | Type | Notes |
|---|---|---|
| `kind` | string | See the table below |
| `params` | JSON | Typed arguments of the kind |
| `offset` | int | First row of the page; must not be negative |
| `limit` | int | Default and cap **5000** |

| Kind | Params | Returns (`items`) | Selects |
|---|---|---|---|
| `ping` | none | `["pong"]` | Hello round trip; `web` pings until the store answers |
| `categories` | none | `CategoryView[]` | Active categories ordered by `sort_order, id` |
| `cohorts` | none | `CohortView[]` | Cohorts with `status = published` |
| `cohorts_all` | none | `CohortView[]` | Cohorts of every status, with or without a place (v0.5) |
| `candidates` | none | `CohortView[]` | Cohorts with `generated = true`, any status; `duplicate_of` is set for a candidate that repeats a cohort (v0.7) |
| `cohort` | `IDParams {id}` | `CohortView[]` (0 or 1) | One cohort of any status, including `entities` and `locations` links with roles |
| `connections_all` | none | `ConnectionView[]` | Every connection of every status, with `confidence` and `generated` (v0.7): the map lines and the review list |
| `connections` | `ConnectionsParams {cohort_id, published_only}` | `ConnectionView[]` | Connections touching the cohort (with `from_title`, `to_title`) |
| `entities` | none | `EntityView[]` | Unmerged entity rows with cohort usage counts (v0.5) |
| `locations` | none | `LocationView[]` | Unmerged location rows with geometry flag and cohort usage counts (v0.5) |
| `connection_categories` | none | `ConnectionCategoryView[]` | Active connection categories (v0.5) |
| `usage` | `UsageParams {target, id}` | `UsageView[]` (1 row) | Counts of cohorts, connections and children still pointing at a row (v0.5) |
| `conversation` | `ConversationParams {id, limit}` | `ConversationMessageView[]` | The last `limit` messages (default 200, at most 1000) of one conversation, oldest first (v0.6) |
| `dialogs` | none | `DialogView[]` | Completed conversations that have messages, newest completion first, with message count and the start of the first message (v0.7; read by the Command Centre) |
| `conversations` | none | `ConversationRow[]` | The newest 200 rows of table `conversation`, newest activity first (v0.7; Command Centre) |
| `conversation_messages` | none | `MessageRow[]` | The newest 200 rows of table `conversation_message`, newest first; `content` and `data` cut at 500 characters (v0.7; Command Centre) |
| `agent_logs` | none | `AgentLogRow[]` | The newest 200 rows of table `agent_log`, newest first; `message` and `data` cut at 500 characters (v0.7; Command Centre) |
| `agent_usage` | none | `AgentUsageRow[]` | Per agent that made a model call: tokens, all time and since 00:00 UTC (v0.7; Command Centre) |
| `settings` | none | `SettingView[]` | Every row of table `setting`, ordered by key: `key`, `value` (JSON), `updated_at`, `updated_by` (v0.7; web and Command Centre read `web.edit_enabled`) |

Cohort rows are ordered by id. An unknown kind or missing params gives `ok: false, code: invalid`.

### `query.reply.v1`

Published to `reply_to` (key = correlation id). Payload `QueryReply`.

| Field | Type | Meaning |
|---|---|---|
| `kind` | string | Echo of the query kind |
| `ok` | bool | False with `code`/`error` for a bad query |
| `code`, `error` | string | |
| `offset` | int | First row of this page |
| `next` | int | Offset of the following page; 0 when this was the last |
| `total` | int | Rows of the whole result |
| `items` | JSON array | The rows of this page |

A page is cut when it would exceed **900 KB** (the Kafka limit is 1 MB), so it may hold fewer rows than `limit`.
A page always holds at least one row. A database failure is not answered; the query is dropped with a log line
because `query.requests` has no retry topics, and the caller times out after 5 s.

---

## Events published through the outbox

The store writes events into the `outbox` table inside the command's transaction; the relay publishes them as
envelopes (`producer: store`, `causation_id` = the command's `message_id`).

### `cohort.published.v1`

Topic `cohort.published`, key = cohort id. Payload `CohortPublished`.

| Field | Type | Values |
|---|---|---|
| `cohort_id` | int64 | |
| `status` | string | Status after the change (`deleted` for a delete) |
| `change` | string | `created`, `updated`, `reviewed`, `deleted` |
| `edited_by` | string | Present on manual edits (v0.5) |

Despite its name the event is sent for every cohort change, not only on publication. `web` listens and clears its cohort caches.

### `connection.changed.v1`

Topic `cohort.published` (shared), key = `c` + connection id. Payload `ConnectionChanged`.

| Field | Type | Values |
|---|---|---|
| `connection_id`, `from_cohort_id`, `to_cohort_id` | int64 | |
| `status` | string | |
| `change` | string | `created`, `updated`, `reviewed`, `deleted` |
| `edited_by` | string | Present on manual edits (v0.5) |

### `dictionary.changed.v1`

Topic `dictionary.changed` (compacted), key = row id. Payload `DictionaryChanged`.

| Field | Type | Values |
|---|---|---|
| `dictionary` | string | `entity` or `location` |
| `id` | int64 | |
| `change` | string | `created`, `updated`, `deleted` |
| `edited_by` | string | Present on manual edits (v0.5) |

Because the topic is compacted by key, entity 7 and location 7 share the key `7`; the latest of the two wins on
compaction. This is a property of the current key choice (key = row id without the dictionary name).

### Outbox relay behaviour

* Polls every `OUTBOX_POLL_INTERVAL` (default 200 ms), 100 rows per batch, repeats at once while batches are full.
* A row whose payload is not an envelope (hand-written rows such as mock data) is wrapped: type from the topic
  (`cohort.published` -> `cohort.published.v1`, `dictionary.changed` -> `dictionary.changed.v1`), else the topic name.
* A publish failure stops the batch to keep order; the row stays unsent.

---

## Conversation and agent messages (v0.6)

The agents container (`cmd/agents`) is the only producer of these messages besides `web`. The conversation and the
agent log are Kafka topics first; the store consumes them and keeps a queryable copy in the database
(`conversation`, `conversation_message`, `agent_log`; see [database.md](database.md)).

### `chat.message.v1`

Topic `chat.messages`, key = conversation id. Payload `ChatMessage`. The envelope `message_id` is the idempotency
key of the stored row. Produced by `web` (the person's text) and by every agent (replies, hand-offs, LLM calls,
errors). Consumed by the `concierge` and by the store.

| Field | Type | Values |
|---|---|---|
| `conversation_id` | string | UUID; `web` keeps it in the cookie `chronomap_conversation` |
| `sender_kind` | string | `user`, `agent` |
| `sender` | string | Person id, or agent name (`concierge`, `researcher`, `resolver`) |
| `recipient` | string | Optional addressed party |
| `kind` | string | `message`, `handoff`, `llm_call`, `error` |
| `content` | string | Text, no length limit (D22) |
| `job_id` | string | Optional, links the line to a research job |
| `model`, `prompt_tokens`, `completion_tokens`, `latency_ms` | | `llm_call` lines only |
| `data` | JSON | Optional extra |

`message` and `error` are shown as bubbles on the Agents tab; `handoff` and `llm_call` are shown as small lines.
The concierge skips user messages older than 15 minutes (`MaxMessageAge`) so a restart does not answer old chat.

### `agent.log.v1`

Topic `agent.log`, key = agent name. Payload `AgentLog`.

| Field | Type | Values |
|---|---|---|
| `level` | string | `debug`, `info`, `warn`, `error` |
| `agent` | string | `concierge`, `researcher`, `resolver`, `runtime` |
| `instance` | string | Container instance |
| `event` | string | Short machine name, e.g. `started`, `job.failed`, `llm.error` |
| `message` | string | Human text; never contains the API key |
| `conversation_id`, `job_id` | string | Optional correlation |
| `data` | JSON | Optional extra |

If Kafka cannot be reached the log line goes to stderr instead.

### `job.requested.v1`

Topic `jobs.manual`, key = job id, `envelope.job_id` = `message_id`. Payload `JobRequested`. Produced by the
concierge when the person asks for research (consumed by the researcher), and by `web` when the person asks for connections on the Agents tab (consumed by the connector). Each agent ignores the other type.

| Field | Type | Values |
|---|---|---|
| `type` | string | `research_topic`, `build_connections` (v0.7) |
| `params` | JSON | `ResearchParams`: `topic`, `message` (the person's own message, at most 1000 characters; proposals are written in its language), `conversation_id`, `requested_by`, `max_items`; for `build_connections` `ConnectionParams`: `cohort_ids`, `all`, `conversation_id`, `requested_by`, `max_items` (default 10, at most 30) |
| `origin` | string | `manual`, `scheduled`, `follow_up` |

### `cohort.candidates.v1`

Topic `cohort.candidates`, key = job id. Payload `CohortCandidates`: `job_id`, `conversation_id`, `topic`, `model`,
`requested_by` and a list of `CandidateCohort`. A candidate carries **names, never ids**: `title`, `summary`,
`category`, `entity {name, kind}`, `place {name, kind, lat?, lon?}`, years, optional month/day, `calendar`,
`precision`, `display_date`, `confidence` and `source_title`. The resolver turns the names into ids through the
store and sends ordinary store commands (`needs_review` unless auto-publish).

### `job.progress.v1`, `job.warning.v1`, `job.finished.v1`

Topic `job.events`, key = job id. Payload `JobEvent` (`level`, `step`, `message`, `status` on finished, `data`).
Produced by the researcher and resolver. The Command Centre shows them on its Events tab; nothing stores them yet.

### `agent.heartbeat.v1`

Topic `agent.heartbeat`, key = instance. Payload `AgentHeartbeat` (`agent_id`, `types`, `started_at`, `model`,
`tokens_today`). Produced by the runtime every 30 s. The Command Centre records the last beat per instance in memory
to show an agent as Online (a beat younger than 90 s); nothing stores it.

## Message index

| Type | Topic | Direction | Payload struct | Status |
|---|---|---|---|---|
| `category.edit.v1` | `store.commands` | to store | `CategoryEdit` | implemented |
| `entity.upsert.v1` | `store.commands` | to store | `EntityUpsert` | implemented, used by web |
| `location.upsert.v1` | `store.commands` | to store | `LocationUpsert` | implemented, used by web |
| `cohort.upsert.v1` | `store.commands` | to store | `CohortUpsert` | implemented, used by web |
| `connection.upsert.v1` | `store.commands` | to store | `ConnectionUpsert` | implemented, used by web |
| `entity.delete.v1` | `store.commands` | to store | `RowDelete` | implemented, used by web (v0.5) |
| `location.delete.v1` | `store.commands` | to store | `RowDelete` | implemented, used by web (v0.5) |
| `cohort.delete.v1` | `store.commands` | to store | `RowDelete` | implemented, used by web (v0.5) |
| `connection.delete.v1` | `store.commands` | to store | `RowDelete` | implemented, used by web (v0.5) |
| `conversation.complete.v1` | `store.commands` | to store | `ConversationComplete` | implemented, used by web (v0.7) |
| `setting.set.v1` | `store.commands` | to store | `SettingSet` | implemented, used by the Command Centre (v0.7) |
| `review.decide.v1` | `store.commands` | to store | `ReviewDecide` | implemented, used by web |
| `raw_document.save.v1` | `store.commands` | to store | `RawDocumentSave` | implemented |
| `command.result.v1` | reply topic | from store | `CommandResult` | implemented |
| `query.run.v1` | `query.requests` | to store | `QueryRun` | implemented, used by web |
| `query.reply.v1` | reply topic | from store | `QueryReply` | implemented |
| `cohort.published.v1` | `cohort.published` | from store | `CohortPublished` | implemented, consumed by web |
| `connection.changed.v1` | `cohort.published` | from store | `ConnectionChanged` | implemented |
| `dictionary.changed.v1` | `dictionary.changed` | from store | `DictionaryChanged` | implemented, consumed by web |
| `job.requested.v1` | `jobs.manual` | concierge -> researcher | `JobRequested` | implemented (v0.6) |
| `job.progress.v1`, `job.warning.v1`, `job.finished.v1` | `job.events` | researcher, resolver | `JobEvent` | produced, shown by the Command Centre (v0.7) |
| `agent.heartbeat.v1` | `agent.heartbeat` | agents | `AgentHeartbeat` | produced, used by the Command Centre for agent health (v0.7) |
| `chat.message.v1` | `chat.messages` | web, agents | `ChatMessage` | implemented (v0.6), stored by the store |
| `agent.log.v1` | `agent.log` | agents | `AgentLog` | implemented (v0.6), stored by the store |
| `cohort.candidates.v1` | `cohort.candidates` | researcher -> resolver | `CohortCandidates` | implemented (v0.6) |

## Consumer groups

| Group | Reads | Retry handling | Handler |
|---|---|---|---|
| `store` | `store.commands` | yes (moves to `retry.*`, `dlq`) | `Store.HandleCommand` |
| `store-retry-1m` | `store.commands.retry.1m` | yes | `Store.HandleCommand` |
| `store-retry-10m` | `store.commands.retry.10m` | yes | `Store.HandleCommand` |
| `store-retry-1h` | `store.commands.retry.1h` | yes | `Store.HandleCommand` |
| `store-chat` (+ `-retry-1m/10m/1h`) | `chat.messages` | yes | `Store.HandleChat` |
| `store-agent-log` (+ `-retry-1m/10m/1h`) | `agent.log` | yes | `Store.HandleAgentLog` |
| `agent-concierge` | `chat.messages` | no (the store group owns the tiers) | `concierge.handle` |
| `agent-researcher` (+ `-retry-*`) | `jobs.manual` | yes | `researcher.handle` |
| `agent-resolver` (+ `-retry-*`) | `cohort.candidates` | yes | `resolver.handle` |
| `agent-connector` (+ `-retry-*`) | `jobs.manual` | yes | `connector.handle` (v0.7) |
| `store-query` | `query.requests` | no | `Store.HandleQuery` |
| (none, from end) | `query.replies` | no | `web`: `Requester.Deliver` |
| (none, from end) | `cohort.published` | no | `web`: cohort cache invalidation |
| (none, from end) | `dictionary.changed` | no | `web`: dictionary and cohort cache invalidation |
| (none, from end) | ten topics (`cohort.published`, `dictionary.changed`, `job.events`, `agent.heartbeat`, `store.commands`, `jobs.manual`, `jobs.scheduled`, `job.control`, `query.requests`, `query.replies`) | no | `command-center`: Events tab, cache invalidation, agent health. See [Command Centre](command-center.md) |

Producers use idempotent, `acks=all` defaults of franz-go, a sticky key partitioner, a 1 MB batch limit and 5 retries,
and `Publish` waits for the broker acknowledgement.
