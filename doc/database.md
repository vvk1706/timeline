# Database

PostgreSQL 16 with PostGIS 3.4 (`postgis/postgis:16-3.4`), database `chronomap`. The schema is
`migrations/0001_init.sql`, `migrations/0002_manual_edit.sql` (v0.5), `migrations/0003_conversations.sql` (v0.6), `migrations/0004_dialog_complete.sql` (v0.7) and `migrations/0005_duplicate_candidates.sql`, `migrations/0006_connection_categories.sql`, `migrations/0007_duplicate_connections.sql` and `migrations/0008_snapshots.sql` (v0.7). It is owned and written by the `store` container only (G12); `web` has no connection.

Extensions: `postgis` (geometry) and `pg_trgm` (trigram indexes for name search).

## Entity-relationship diagrams

The schema is shown in three parts so each stays readable. Join tables (`cohort_entity`, `cohort_location`, `cohort_source`,
`connection_source`) are drawn as entities because they carry their own columns (role, ordinal, quote).

### Cohorts, connections and evidence

```mermaid
%%{init: {"themeVariables": {"fontSize": "16px"}}}%%
erDiagram
  category ||--o{ cohort : "category_id"
  cohort ||--o{ cohort_entity : "who"
  entity ||--o{ cohort_entity : ""
  cohort ||--o{ cohort_location : "where"
  location ||--o{ cohort_location : ""
  cohort ||--o{ cohort_decade : "time buckets"
  cohort_location ||--o{ cohort_decade : "per place"
  cohort ||--o{ cohort_source : "evidence"
  source ||--o{ cohort_source : ""
  raw_document ||--o{ source : "raw_document_id"
  cohort ||--o{ connection : "from_cohort_id"
  cohort ||--o{ connection : "to_cohort_id"
  connection_category ||--o{ connection : "category_id"
  connection ||--o{ connection_source : "evidence"
  source ||--o{ connection_source : ""
```

### Dictionaries: entities and locations

```mermaid
%%{init: {"themeVariables": {"fontSize": "16px"}}}%%
erDiagram
  entity ||--o{ entity_name : "aliases"
  entity ||--o{ entity_ext_id : "authority ids"
  entity ||--o{ entity_relation : "from_entity_id"
  entity ||--o{ entity_relation : "to_entity_id"
  source ||--o{ entity_relation : "source_id"
  location ||--o{ entity : "home_location_id"
  location ||--o{ location_name : "aliases"
  location ||--o{ location_control : "held by"
  entity ||--o{ location_control : "holder"
  location ||--o{ location : "parent_id"
```

### Jobs (reserved for agents)

```mermaid
%%{init: {"themeVariables": {"fontSize": "16px"}}}%%
erDiagram
  job ||--o{ job_event : "log"
  job ||--o{ job_result : "produced"
  job ||--o{ job : "parent_job_id"
```

Self-references: `category` has `parent_id` and `merged_into_id`; `entity` and `location` have `merged_into_id`;
`connection_category` has `merged_into_id`.

Tables without foreign keys (`outbox`, `processed_message`, `authority_lookup`, `agent_status`, `setting`, `saved_view`)
are described below.


## Enumerated types

| Type | Values |
|---|---|
| `entity_kind` | `person country empire dynasty organisation people religion work other` |
| `location_kind` | `city site region country_area sea river mountain island route other` |
| `cohort_status` | `draft published rejected needs_review` (also used by `connection.status`) |
| `dict_status` | `verified auto disputed` |
| `precision_t` | `day month year decade century millennium approximate` |
| `connection_direction` | `forward both` |

## Tables

### Categories

**`category`** - editable list (replaces a fixed enum, D12).

| Column | Type | Notes |
|---|---|---|
| `id` | serial PK | |
| `slug` | text unique | Stable; used in URLs and by the extractor |
| `name`, `description` | text | `description` is shown to the extractor in its prompt |
| `colour` | text | `#rrggbb`, default `#888888` |
| `glyph` | text | Default `circle` |
| `sort_order` | int | |
| `parent_id` | int FK | Optional, one level |
| `is_active` | bool | False = archived |
| `merged_into_id` | int FK | Redirect of an old slug after a merge |
| `created_at` | timestamptz | |

Seeded with 12 rows (politics, war, science, technology, art, religion, economy, exploration, migration, disaster,
society, other). `other` (sort 99) is the fallback.

**`connection_category`** - same idea for connections: `slug`, `name`, `description`, `is_directed`, `colour`,
`sort_order`, `is_active`, `merged_into_id`. Not seeded by the migration; the mock data adds `cause`, `consequence`,
`influence`, `parallel`, `continuation`.

### Dictionaries

**`entity`** - the *who*. `id` bigserial, `kind` entity_kind, `name`, `description`, `wikidata_id` (unique),
`wikipedia_url`, `image_url`, `start_year/month/day`, `end_year/month/day`, `home_location_id` FK, `significance`
(0..100), `status` dict_status, `merged_into_id` FK, `created_by_job`, `created_at`.
Indexes: trigram on `name`; `(start_year, end_year)` to find the state alive in a year.

* **`entity_name`** - aliases with `lang`, `valid_from_year`, `valid_to_year`, `is_primary`; trigram index.
* **`entity_ext_id`** - authority ids `(scheme, value)` such as viaf or gnd, primary key `(scheme, value)`.
* **`entity_relation`** - state lineages: `relation` in `successor_of part_of split_from merged_into ruler_of member_of
  parent_of`, with `from_year`, `to_year`, `status`, `source_id`. Primary key `(from_entity_id, relation, to_entity_id)`.

**`location`** - the *where*. `id` bigserial, `kind` location_kind, `name`, `geom geometry(Geometry,4326)`,
`geom_type` (`point line polygon`), `precision` (`exact approximate area`, default `approximate`), `parent_id` FK,
`geonames_id`, `pleiades_id`, `wikidata_id` (each unique), `significance`, `status`, `merged_into_id`,
`created_by_job`, `created_at`. Indexes: GiST on `geom`, trigram on `name`.

* **`location_name`** - aliases (Byzantium / Constantinople / Istanbul) with validity years.
* **`location_control`** - who held a place and when: `(location_id, entity_id, from_year)`, `to_year`, optional
  `geom MultiPolygon` for a territory overlay.

**`authority_lookup`** - cache of authority lookups, primary key `(scheme, query)`, `result jsonb`, `fetched_at`.
Not used by any Go code yet.

### Cohorts

**`cohort`** - the central table.

| Column | Type | Notes |
|---|---|---|
| `id` | bigserial PK | |
| `title`, `summary` | text not null | No length limit |
| `category_id` | int FK not null | |
| `tags` | text[] | GIN index |
| `year_from`, `year_to` | int not null | Signed; `-44` = 44 BCE |
| `month_from`, `day_from`, `month_to`, `day_to` | smallint | 1..12 / 1..31 |
| `calendar` | text | `gregorian` (default) or `julian` |
| `calendar_inferred` | bool | True when picked by the 1582 rule |
| `precision_from`, `precision_to` | precision_t | Default `year` |
| `display_date` | text | As written: "c. 1495-1498" |
| `decade_from`, `decade_to` | int **generated, stored** | `time_bucket(year_from / year_to)`; never typed in |
| `significance` | smallint | 0..100 |
| `confidence` | real | 0..1 |
| `status` | cohort_status | Default `draft` |
| `generated` | bool | Proposed by an agent |
| `created_by_run` | bigint | Reserved (extraction run) |
| `created_at` | timestamptz | |

Check constraints: neither year is 0; `year_from <= year_to`; `year_from >= -300000`; no month or day before 3000 BCE.
Indexes: `(year_from, year_to)`, `category_id`, GIN on `tags`.

* **`cohort_entity`** `(cohort_id, entity_id, role)` + `ordinal` - the *who*; PK includes the role.
* **`cohort_location`** `id`, `cohort_id`, `location_id`, `role`, `ordinal`, optional `geom_override` (route or front line).
* **`cohort_decade`** `(decade, cohort_id, cohort_location_id)` - which time buckets a cohort is visible in, see below.
* **`cohort_source`** `(cohort_id, source_id)` + `quote`, `extraction_run_id`.

### Sources and connections

* **`raw_document`** `id` (text, **SHA-256** of the cleaned text), `url`, `fetched_at`, `http_status`, `content_type`, `body`,
  `content_hash` (unique).
* **`source`** `id`, `url`, `title`, `publisher`, `license`, `retrieved_at`, `raw_document_id` FK. Matched by URL, not unique.
* **`connection`** `id`, `from_cohort_id`, `to_cohort_id`, `direction`, `category_id`, `description`, `effect`,
  `effect_reverse`, `status`, `confidence`, `generated`, `created_by_job`, `created_by_run`, `created_at`.
  Constraints: `from <> to`; a two-way link has `from < to` (stored once); `effect_reverse` only when `direction = 'both'`.
  Unique `(from_cohort_id, to_cohort_id, category_id)`; indexes on from, to and category.
* **`connection_source`** `(connection_id, source_id)` + `quote`, `extraction_run_id`.

### Manual edit columns (`0002_manual_edit.sql`)

In v0.5, `entity`, `location`, `cohort` and `connection` each gained two nullable columns:

| Column | Type | Notes |
|---|---|---|
| `edited_by` | text | User id stamped when a manual command carries `edited_by`; `NULL` if never edited by a person |
| `edited_at` | timestamptz | Timestamp of the last manual edit |

Agent writes leave these columns unchanged.

### Duplicate candidates (`0005_duplicate_candidates.sql`)

In v0.7, `cohort` gained one nullable column, with an index on the non-null values:

| Column | Type | Notes |
|---|---|---|
| `duplicate_of` | bigint FK `cohort(id)` `ON DELETE SET NULL` | The published cohort that this candidate repeats (same title ignoring case, start year within 1). Set by the store when an agent proposes a cohort that matches a published one; `NULL` for every other cohort. A candidate with it set cannot be accepted: a person replaces or merges it into that cohort, rejects it or deletes it. When the cohort it repeats is deleted, the column goes back to `NULL` and the candidate is an ordinary one. |

### Connection categories (`0006_connection_categories.sql`)

In v0.7 the migration adds the connection categories `response` ("Response", a reaction to the other cohort) and `following` ("Following", the other cohort continues the same path) next to the mock data's `cause`, `influence` and `parallel` (`ON CONFLICT (slug) DO NOTHING`, so it can run twice). More categories are added on the Agents tab (`connection.category.new.v1`); each has a `description` that the connection builder reads and a `colour` that is the colour of its lines on the map.

### Job projections (reserved for agents)

No Go code reads or writes these yet.

| Table | Content |
|---|---|
| `job` | `id` (text, the envelope job id), `type`, `params jsonb`, `origin`, `requested_by`, `status` (default `queued`), `progress`, `last_error`, `parent_job_id`, timestamps, `last_event_offset` |
| `job_event` | Log shown by a console: `job_id`, `message_id` (unique, makes the projection idempotent), `at`, `level`, `step`, `message`, `data jsonb` |
| `job_result` | What a job produced: `job_id`, `kind` (cohort/entity/location/connection), `ref_id`, `action` (created/matched/merged/rejected), `note`, `decision` |
| `agent_status` | Projection of `agent.heartbeat`: `agent_id`, `agent_type`, `last_seen`, `current_job_id`, `stats jsonb` |

### Messaging bookkeeping (store only)

| Table | Content |
|---|---|
| `outbox` | `id` bigserial, `topic`, `key`, `message_id` uuid unique, `payload jsonb` (a full envelope), `created_at`, `sent_at`. Partial index `outbox_unsent` on `id WHERE sent_at IS NULL` |
| `processed_message` | `(message_id, consumer)` PK, `processed_at`. The store uses consumer `store.commands` |

### Conversation and agent log (v0.6, migration 0003)

Written by the store only, from the Kafka topics `chat.messages` and `agent.log`. Kafka is the log; these tables are
its queryable copy. `message_id` is the envelope id and makes every write idempotent. `job_id` is plain text with no
foreign key, because the `job` projection is not filled yet.

| Table | Content |
|---|---|
| `conversation` | `id` text PK (uuid made by `web`), `started_by`, `created_at`, `last_message_at`, `completed_at`, `completed_by` (v0.7, migration 0004: NULL while the dialog is open; set by `conversation.complete.v1`) |
| `conversation_message` | `id` bigserial, `message_id` uuid unique, `conversation_id` FK (cascade), `at`, `sender_kind` (`user`/`agent`), `sender`, `recipient`, `kind` (`message`/`handoff`/`llm_call`/`error`), `content` (no length limit), `job_id`, `model`, `prompt_tokens`, `completion_tokens`, `latency_ms`, `data jsonb`. Index on `(conversation_id, at, id)`; partial index on `job_id` |
| `agent_log` | `id` bigserial, `message_id` uuid unique, `at`, `level` (`debug`/`info`/`warn`/`error`), `agent`, `instance`, `event`, `message`, `conversation_id` (no FK), `job_id`, `data jsonb`. Indexes on `at`, `(agent, at)`, and partial ones on conversation and job |

```mermaid
%%{init: {"themeVariables": {"fontSize": "16px"}}}%%
erDiagram
  conversation ||--o{ conversation_message : "conversation_id"
```

The store writes a message in one transaction: insert the `conversation` row if new, insert the message (`ON CONFLICT
(message_id) DO NOTHING`), and move `last_message_at` forward. `store_rw` has full DML on the tables; `companion_ro`
can read them.

### Other

* **`setting`** `key`, `value jsonb`, `updated_at`, `updated_by` - runtime configuration (LLM provider, model, budget); never secrets. Since v0.7 it holds one row written by the Command Centre through the store: `web.edit_enabled` (JSON `true` or `false`; no row means editing is on).
* **`saved_view`** `slug`, `title`, `query`, `created_at` - saved searches. Unused; the snapshot feature below replaces it in practice.
* **`snapshot`** (v0.7, `0008_snapshots.sql`) `id`, `name` (not empty), `description`, `filters jsonb` (the Map filters as an object of string lists, e.g. `{"q":["rome"],"cat":["war"],"from":["-500"]}`), `created_by`, `created_at`; index `snapshot_by_time (created_at DESC)`. Written by the store command `snapshot.save`, read by the query kind `snapshots`. Snapshots are never changed or deleted by the application.

## Time buckets

The "decade" of a year is a bucket on a non-linear scale, so the time gauge can show 300,000 years of prehistory with
modest storage.

| Years | Bucket width |
|---|---|
| `y >= -3000` | 10 |
| `-10000 <= y < -3000` | 100 |
| `-100000 <= y < -10000` | 1000 |
| `y < -100000` | 10000 |

Examples: `1994 -> 1990`, `-44 -> -50`, `-3000 -> -3000`, `-3001 -> -3100`, `-10001 -> -11000`, `-100001 -> -110000`.
Year 0 does not exist. The rule is implemented twice and must stay identical: the SQL function `time_bucket(int)` and the
Go function `store.TimeBucket` (both tested).

`store.Buckets(from, to)` lists every bucket a cohort touches, so a cohort spanning 100,000 years costs about 100
`cohort_decade` rows, not 100,000. After each cohort change the store deletes the cohort's `cohort_decade` rows and
inserts one row per bucket **and per cohort location**.

## Roles and privileges

Created by `deployments/docker/db/00-roles.sh` (passwords from secret files) and `20-grants.sql`.

| Role | Used by | Rights |
|---|---|---|
| `chronomap` | Database owner, init scripts, future `migrate` | Everything |
| `store_rw` | `store` | `SELECT/INSERT/UPDATE/DELETE` on all tables, sequence usage; no DDL |
| `companion_ro` | pgAdmin | `SELECT` only; `default_transaction_read_only = on`, `statement_timeout = 30s`, `idle_in_transaction_session_timeout = 60s`, connection limit 5 |

Default privileges give tables created by later migrations the same grants. `PUBLIC` has no access to the database.

## Initialisation and mock data

On the **first start of an empty data volume** the postgres image runs, in order:

| Script | Purpose |
|---|---|
| `00-roles.sh` | Creates `store_rw` and `companion_ro` |
| `10-schema.sql` | `migrations/0001_init.sql` |
| `11-manual-edit.sql` | `migrations/0002_manual_edit.sql` (for an existing database run `make db-migrate`) |
| `12-conversations.sql` | `migrations/0003_conversations.sql` (v0.6; `make db-migrate` applies it to an existing database) |
| `13-dialog-complete.sql` | `migrations/0004_dialog_complete.sql` (v0.7; `make db-migrate` applies it to an existing database) |
| `14-duplicate-candidates.sql` | `migrations/0005_duplicate_candidates.sql` (v0.7; `make db-migrate` applies it to an existing database) |
| `32-connection-categories.sql` | `migrations/0006_connection_categories.sql` (v0.7; mounted after the mock data, which inserts categories with fixed ids; `make db-migrate` applies it to an existing database) |
| `33-duplicate-connections.sql` | `migrations/0007_duplicate_connections.sql` (v0.7; mounted after the mock data; `make db-migrate` applies it to an existing database) |
| `34-snapshots.sql` | `migrations/0008_snapshots.sql` (v0.7; mounted after the mock data; `make db-migrate` applies it to an existing database) |
| `20-grants.sql` | Grants and role settings |
| `30-mock-data.sql` | 19 locations (with aliases), 25 entities (with aliases and authority ids) |
| `31-mock-cohorts.sql` | 18 cohorts with links, sources and raw documents, entity relations, location control, 5 connection categories, 6 connections, 4 jobs with events and results, an agent status, outbox and processed-message rows, authority lookups, settings, 2 saved views; then resets all sequences |

The mock data is for development only; a real installation should start with empty dictionaries (remove the two
`3x` files from the init directory, or `make db-reset` and start without them). Note that the web UI in Kafka mode
shows the 16 mock cohorts with status `published` on the map (all 19 mock locations have a geometry), and lists the 2
generated ones (1 `needs_review`, 1 `rejected`) as candidates. It does **not** show the 75 cohorts of the in-memory mock.

## Queries the store runs

| Purpose | SQL shape |
|---|---|
| Categories | `SELECT slug,name,colour,glyph FROM category WHERE is_active ORDER BY sort_order, id` |
| Cohorts for the map | `cohortSelect` joins category, first entity, a `LEFT JOIN LATERAL` for the first place with a geometry, the first source; point = `ST_PointOnSurface(geom)` |
| Connections of a cohort | `connection` joined to `connection_category`, `from = $1 OR to = $1`, optionally only `published` |
| Category resolution | Recursive CTE that follows `merged_into_id` up to depth 10, fallback `other` |
| Outbox relay | `SELECT ... FROM outbox WHERE sent_at IS NULL ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED` |

All statements use bound parameters. The one exception is the `where` fragment of `queryCohorts`, which is assembled from
constants and an integer id only, never from user text.
