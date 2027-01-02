title: Data model
group: general
order: 20
summary: The dictionaries, the cohort, connections between cohorts, time and calendar rules, categories, sources, the job projections and the full SQL schema. The database belongs to the store container; this document is the contract every other container codes against.
---
## Overview {#overview}

Everything in Chronomap is a **cohort**: one source-backed statement of the form ENTITY, what happened, WHERE, WHEN. Entity and location are rows of two **key dictionaries**; a cohort holds ids, never names. Cohorts are tied together by **connections** (cause, influence, parallel, ...), which carry their own category, description and effect ([connections](data-model#connections)). Time is stored at three levels (precise year, optional date, time bucket). The cohort and dictionary tables are owned and written by the [store](store#boundary) container only; other containers see this data as Kafka messages ([APIs](apis#bus-api)).

> **Implementation status.** The PostgreSQL schema in [the SQL appendix](data-model#sql) is the target. `migrations/0001_init.sql` creates it and the `db` container applies it; the `store` container reads and writes it ([store](store)). web shows the database content through the store when `KAFKA_BROKERS` is set, otherwise it runs on an in-memory model, `internal/model`, with a reduced cohort (see [what is built](data-model#built)).

## Key dictionaries {#dictionaries}

Two dictionaries are the vocabulary of the whole system. A name is never typed into a cohort. This gives one identity per person, state or place, makes filtering exact ("everything Rome did"), avoids spelling variants, and lets agents resolve a name once and reuse the result.

### Entity dictionary {#entity}

Who or what acts. One row per real-world subject.

| Field | Meaning |
|---|---|
| kind | person, country, empire, dynasty, organisation, people, religion, work, other. "country" covers any state, historical or modern. |
| name | Canonical display name, for example "Leonardo da Vinci". |
| names | Alternative names per language and per period (`entity_name`): "Persia" / "Iran", "Byzantium" / "Eastern Roman Empire". |
| description | Neutral text of any length (D22), image, links. |
| life span | start_year / end_year (born or founded, died or dissolved) with optional month and day. |
| external ids | `wikidata_id` (unique) plus other authority ids in `entity_ext_id` (VIAF, GND, ...). |
| home | Optional home location (birthplace, capital). |
| significance | 0..100. Decides what to draw when the map is crowded. |
| relations | `entity_relation`: parent_of, successor_of, part_of, split_from, merged_into, member_of, ruler_of, each with a time range. |

### Location dictionary {#location}

Where it happens. One row per place or area.

| Field | Meaning |
|---|---|
| kind | city, site, region, country_area, sea, river, mountain, island, route, other. |
| name | Canonical English name, for example "Istanbul". |
| names | Historical and multilingual names with validity period (`location_name`): "Byzantium" up to 330, "Constantinople" 330 to 1930, "Istanbul" from 1930. |
| geometry | PostGIS point, line or polygon, WGS84. |
| parent | Parent location: city, region, country area. |
| external ids | `geonames_id`, `pleiades_id`, `wikidata_id`. |
| precision | exact, approximate or area. |
| control | `location_control`: which entity held the place in which years, optionally with a territory polygon. |

### Dictionary rules {#dictionary-rules}

1. **D1.** Cohorts reference `entity_id` and `location_id` only (foreign keys).
2. **D2.** Every dictionary row carries provenance: sources, the job that created it, and a status (verified, auto, disputed).
3. **D3.** New names found by agents are first looked up through the alias tables and external ids. Only if nothing matches is a new row created, with status "auto". Ambiguous cases go to review.
4. **D4.** Merging two rows is an explicit operation. All cohort references are re-pointed and the old id stays as a redirect (`merged_into_id`).
5. **D5.** The UI shows the name valid for the cohort date ("Constantinople" for 1200, "Istanbul" for 2000); filters always work on the stable id.
6. **D6.** Dictionaries have their own pages and APIs ([APIs](apis#web-routes)) and are the source of the facets in the query panel.
7. **D7.** Dictionaries can grow or decrease by agents or user. The user can edit dictionaries (create/edit/delete). Both ways go through the store as commands (`entity.upsert`, `location.upsert`, `entity.delete`, `location.delete`). Consequences:
  - Agents: there is no bulk import of Wikidata or GeoNames; a fresh installation starts with empty dictionaries (only the Natural Earth base map exists) unless the optional mock data of the db init scripts is loaded. Every agent row is created by the [Resolver](agents#resolver) while it processes a job, with its authority id and a link to the job.
  - Exactness comes from authority ids, not from a local copy. When the local dictionary has no match, the Resolver asks the authority (Wikidata, GeoNames, Pleiades) and creates the row with that id.
  - Hierarchies are built lazily: when a cohort needs a location, the Resolver also creates its missing parents up to country level.
  - User: rows created or edited by hand have no `created_by_job` and carry `edited_by` and `edited_at` ([manual editing](data-model#manual-edit)). The Edit tab and the delete commands are built (0.5).
  - Pickers, facets and dictionary browsers show what the agents and the user have stored so far. A name that is not found offers "Research this name", a manual job.
  - `/about` shows dictionary size and coverage per bucket, so users see how complete the data is.
8. **D8.** Historical countries are separate entity rows. "Roman Republic", "Roman Empire", "Western Roman Empire", "Kingdom of Italy" and "Italy" are five rows, never one row per modern country. They are connected through `entity_relation`:
  - `successor_of`: Roman Empire to Roman Republic, and so on up to Italy.
  - `part_of`: a province or vassal state to its overlord.
  - `split_from` / `merged_into`: divisions and unions.
  - Each row has its own life span and names; each relation has a time range, so a chain can be followed forward and backward.
  - A cohort always points to the state that existed at the time. If several rows fit, the cohort goes to review; it is never guessed.
  - Query "include related" follows `successor_of` / `part_of` in a chosen direction and depth. The default for a country is "this row only".

## The cohort {#cohort}

A cohort is one atomic, source-backed statement.

```
ENTITY  (id -> entity dictionary)   who or what acted
  -> WHAT HAPPENED  (title, summary, category, tags)
  -> WHERE  (id -> location dictionary, optional own geometry)
  -> WHEN   (precise year/date + time bucket + precision)
```

Example: entity #1042 Leonardo da Vinci (person) painted "The Last Supper" (category art) at location #77 Milan. The time is year_from 1495, year_to 1498, precision "year-range", source Wikipedia / Wikidata Q762, confidence 0.93.

Exact-date example: the Apollo 11 crew (organisation: NASA) at the Moon (site); date 1969-07-20, precision day.

Rules:

- A cohort has one or more entities (roles: actor, target, ruler, author, participant) and one or more locations (roles: where, from, to, via, area); all are dictionary ids.
- A cohort may add its own geometry for a route or a front that is not a dictionary object.
- Geometry types: point, line (route, march, trade), polygon (territory).
- Dates and locations carry precision flags and the UI draws imprecise data differently.
- Status: draft, published, rejected, needs_review.
- **No length limits on description fields (D22).** The cohort `summary`, the entity, location, category and connection descriptions, quotes and notes are unbounded text. The earlier limits (200 characters for "what happened", 500 for chat text in the mock) are removed from the model, the extractor schema, the validator and the interfaces; see [description fields](data-model#descriptions).

## Description fields {#descriptions}

D22. Every free-text description in the model is unbounded: the database type is plain `text`, no `CHECK (length ...)`, no truncation in any container. The rule covers:

| Field | Where |
|---|---|
| `cohort.title` and `cohort.summary` | what happened |
| `entity.description`, `location` description | dictionary rows |
| `category.description`, `connection_category.description` | prompt text for the agents |
| `connection.description`, `connection.effect`, `connection.effect_reverse` | connections |
| `cohort_source.quote`, `connection_source.quote`, `job_result.note`, `job_event.message` | evidence and logs |

Consequences:

- **Bus.** The Kafka message limit of 1 MB stays ([event-driven design](event-driven-design#large-content)). Text near that size travels by reference (a `raw_document`-style id), never by cutting it. Replies are paged so a page of long descriptions stays below the limit.
- **Validator.** It no longer rejects or shortens a long summary. It may still reject an **empty** one and may lower confidence for a suspiciously short or very long one.
- **Extractor.** The prompt asks for a faithful, complete statement; no character budget. The quote check ([agents](agents#extractor)) is unchanged.
- **Web.** The mock chat limit of 500 characters and the 8 KB body limit protect the server, not the model; they are transport safeguards for the mock and are revisited when real jobs exist (the paste-text job needs a larger body). Pages fold long descriptions behind a "read more" link without a script.
- **Search and indexes.** Long text is searched with the same word match as today. A full-text index (`tsvector`, per language) is added when volume needs it (Q21). Trigram indexes stay on names only, not on descriptions.
- **Display.** Cards show the whole text; lists show the beginning of it. The cut is made when drawing, not when storing.

## Connections {#connections}

D25. A **connection** is a link between two cohorts: "this event is connected to that event, in this way, with this effect". Cohorts stay atomic statements; connections add the story between them (causes, consequences, influence, parallels) without copying facts. This section fixes the **concept and the data shape**; the technology, the vocabularies and the way connections are queried and drawn are decided later (Q19 to Q21).

> **Implementation status.** Partly built. The tables `connection`, `connection_category` and `connection_source` exist in the schema, the store handles `connection.upsert` and the review of connections, and the query kind `connections` returns the connections of a cohort. The database holds mock connections (5 categories, 6 connections). Not built: the connection builder agent, the connection part of the cohort card in web, the connection browser and `connection.category.edit`.

### Shape {#connection-shape}

| Part | Meaning |
|---|---|
| ends | Two cohorts, `from` and `to`. A cohort may have many connections, and a pair may be connected in more than one way (one per category). |
| direction | **Forward** (one-way): `from` affects `to`. **Both** (two-way): the cohorts affect each other or belong together. A two-way link is stored once, with the lower id as `from`, so there is never a mirrored duplicate. |
| category | A row of an editable list, `connection_category`, in the same spirit as event categories (D12). Name, description, colour, a hint whether it is naturally one-way. Illustrative only, not decided: cause, consequence, influence, response, continuation, parallel, conflict, dependency, contradiction. |
| description | Free text of any length (D22): why and how the cohorts are connected, in words a reader can follow. Required. |
| effect | Free text of any length: what the `from` cohort did to the `to` cohort (what changed because of it). Required. For a **both** connection an optional second text, `effect_reverse`, gives the effect of `to` on `from`; if it is empty the effect is the same both ways. |
| evidence | Sources and quotes in `connection_source`, like `cohort_source`. A connection without a source is allowed only when it is derived from the cohorts' own sources and says so. |
| status, confidence | Draft, needs_review, published, rejected; confidence 0 to 1. Candidate connections from an agent start as `needs_review` (D26). |
| generated | True when an agent proposed it. The UI marks it "proposed by an agent". |

### Rules {#connection-rules}

1. Both ends must be existing cohorts. A connection to a **candidate** cohort is allowed while both are in review, and is published only when both ends are published.
2. A connection never connects a cohort to itself.
3. The same pair with the same category exists once; a different category is a different connection.
4. Merging two cohorts re-points their connections to the surviving cohort (like D4) and drops the ones that would become self-links or duplicates.
5. Connections are a graph over cohorts. The time order of the ends is **not** forced: an effect can be described for a "forward" link whose `to` cohort is earlier (for example a later event explained by an earlier one is the normal case; a retrospective reinterpretation is the exception). Whether to forbid or only flag a link that goes backwards in time is open (Q20).
6. Deleting a cohort removes its connections only through the admin merge or reject flow; a published connection never points at a rejected cohort.
7. The connection category list is editable like the event category list: rename, recolour, merge, archive. A starter set is decided later (Q19); until then the list may be empty.

### Where they appear {#connection-ui}

Target, not fixed: the cohort card lists its connections with category, direction and a one-line start of the description (the full text on a detail page); the map may draw a connection between two shown cohorts as a thin line or arc, one-way with an arrowhead; a query field "connected to" and a "follow connections" depth are part of the target query vocabulary ([APIs](apis#query-target)). None of this is built or decided.

### Who creates them {#connection-sources}

- The **connection builder agent** proposes candidates from the cohorts already stored ([agents](agents#connections), D26). Nothing it proposes is published without review.
- A person can create or edit a connection in the review (Agent Console, later the command-center).
- A source that states a link outright (a Wikipedia sentence "as a result of ...") can be extracted together with the cohort. This is a possible later extension of the extractor and is not specified.

## Manual editing {#manual-edit}

Since 0.5 a person can create, change and delete the four data entities by hand (G3, D7, D27). The rows say who did it.

| Column | Table | Meaning |
|---|---|---|
| `edited_by` | `entity`, `location`, `cohort`, `connection` | The user id of the person who last changed the row by hand. Null: no person has touched it. |
| `edited_at` | the same four | When that edit was committed (database time). Null together with `edited_by`. |

Rules:

1. **Only a person sets the tag.** The store writes `edited_by` and `edited_at` when the command carries `edited_by` (a manual command) and never when it does not (an agent). An agent that updates a row afterwards leaves the tag as it is, so the tag always names the last **human** editor.
2. **One tag, no history.** Only the last manual edit is kept. The outbox events carry `edited_by` as well, so Kafka keeps the trail within its retention (Q25).
3. **A create does not merge.** An agent that finds a near-duplicate merges into it (D3, connection rule 3). A person who asks for a new row gets `conflict` with the id of the row that exists.
4. **A person's cohort and connection are published at once**; a connection becomes `needs_review` while one of its ends is not published, as for agents.
5. **An update by id replaces the fields of the Edit form** (so an optional field can be cleared) and leaves the agent bookkeeping alone: tags, `generated`, `confidence`, and the review status of a connection.
6. **Delete is checked** against what still points at the row:

| Delete of | Refused while | The person may |
|---|---|---|
| entity | a cohort uses it, or it was merged into this row | change those first |
| location | a cohort uses it, a child place has it as parent, an entity has it as home, or it was merged into this row | change those first |
| cohort | it has connections | confirm deleting its connections with it (`with_connections`) |
| connection | never | delete it |

A cohort delete removes its entity, location, decade and source links (they cascade). Sources and dictionary rows stay.

The user id is a short label (`EDITOR_ID`); see D27 and Q25 for why it is not an account.

## Time {#time}

### Time buckets {#time-buckets}

The step width of the gauge depends on the era. In this set "decade" means "time bucket" unless 10 years is stated.

| Era | Bucket width | Steps |
|---|---|---|
| 3000 BCE to now | 10 years | about 500 |
| 10,000 BCE to 3001 BCE | 100 years | 70 |
| 100,000 BCE to 10,001 BCE | 1,000 years | 90 |
| 300,000 BCE to 100,001 BCE | 10,000 years | 20 |

`bucket(year) = floor(year / w) * w`, where w is the width of the era the year falls in. Examples: 1994 gives 1990, -44 gives -50, -3000 gives -3000, -3001 gives -3100, -10001 gives -11000, -100001 gives -110000. These edge conventions are fixed and tested. The function exists as `time_bucket(y)` in [the SQL appendix](data-model#sql).

### WHEN: three levels {#when}

| Field | Meaning |
|---|---|
| year_from, year_to | Signed integers, always filled: the precise year or range, for example 1495..1498. |
| month / day (from, to) | Optional. Stored as integers because SQL date types do not cover BCE and the Julian switch. Empty before 3000 BCE. |
| calendar | gregorian or julian, as written in the source. |
| calendar_inferred | True when the calendar was chosen by the 1582 rule and not stated. |
| precision (from, to) | day, month, year, decade, century, millennium, approximate. |
| display_date | The text as the source states it: "c. 1495-1498", "15 March 44 BCE". |
| decade_from, decade_to | **Generated** from the years with `time_bucket`. They drive the gauge and the bucket index. |

Rules:

- The bucket is derived, never typed in. The year is the truth.
- If only a decade or century is known, year_from..year_to spans it and the UI draws it as imprecise.
- A cohort can span many buckets. It is active in every bucket between decade_from and decade_to (materialised in `cohort_decade`; a 100,000-year culture costs about 100 rows).
- Prehistoric facts are almost always imprecise. "About 12,000 years ago" is converted to a signed year by the extractor and flagged approximate. The UI shows "c. 40,000 BCE" and never suggests precision it does not have.
- The UI shows the most precise statement available: "20 July 1969" over "July 1969" over "1969" over "1960s".

### Calendar policy {#calendar}

Dates are kept as written in the source. Nothing is converted to the proleptic Gregorian calendar.

1. If the source states the calendar ("Old Style", "O.S.", "Julian", "Gregorian"), use that.
2. Otherwise use the historians' convention: before 15 Oct 1582 is Julian, from that day on Gregorian, and set `calendar_inferred = true`. The card then says "Julian (assumed)".
3. The year is never shifted. The bucket comes from the year as written.
4. Date filters compare the stored year, month and day as written. Sorting inside a year uses month and day as written.
5. The validator checks month and day against the stated calendar (29 Feb 1700 is valid in Julian, invalid in Gregorian). The extractor copies calendar words but never converts.
6. A display-time conversion is not part of v1; the stored data keeps it possible.

## Categories {#categories}

Categories are an editable table (D12), not a fixed list.

| Column | Meaning |
|---|---|
| slug | Unique, stable. Used in URLs and by the extractor. |
| name, description | Display name; the description is shown to the extractor in its prompt. |
| colour, glyph | `#rrggbb` and one glyph from the fixed library: circle, square, diamond, triangle, cross, star (the full target library adds swords, arrow, book). |
| sort_order, parent_id, is_active, merged_into_id | Ordering, one optional level of nesting, archive flag, redirect after a merge. |

The starter set is inserted by the first migration: politics, war, science, technology, art, religion, economy, exploration, migration, disaster, society, other. "other" cannot be deleted; it is the fallback.

| Operation | Effect |
|---|---|
| Rename, recolour | Changes one row, so every cohort follows at once. |
| Merge A into B | Moves the cohorts of A to B and archives A; the old slug redirects. |
| Archive | Hidden from pickers and facets; old cohorts keep it. |
| Delete | Only for a category with no cohorts. |

The extractor receives the active categories (slug and description) in its prompt and must answer with a slug. An unknown slug is stored as "other" and the proposal is kept in `cohort.tags`.

## Sources and licences {#sources}

Every cohort has at least one source. A `source` row keeps URL, title, publisher, licence and retrieval time; `cohort_source` links them and keeps a short quote. `raw_document` stores the cleaned fetched text under the id `sha256(cleaned text)`, so the id is known without asking the store ([event-driven design](event-driven-design#large-content)).

| Source | Licence | Rule |
|---|---|---|
| Wikidata | CC0 | Free to use. |
| Wikipedia text | CC BY-SA | Store licence and URL, show attribution on each card and on /about, store short quotes and own summaries only. |
| Natural Earth | Public domain | Shipped as the base map. |
| GeoNames, Pleiades | CC BY | Show attribution. |
| User-pasted text | The user's responsibility | Stored with the note "provided by the user". |

Agents respect robots.txt and terms of use and reach only allow-listed domains. LLM-generated summaries carry the flag `generated` and the UI marks them "generated from sources".

## Jobs and agent bookkeeping {#jobs}

Jobs are no longer a work queue in the database. The queue is Kafka. The store consumes the job topics and keeps these **projections** so the Agent Console can list and review jobs through query requests:

| Table | Content |
|---|---|
| job | Projection of the job life cycle: id (= job_id of the message), type, params, origin (manual, scheduled, follow_up), status, progress, last_error, timestamps. |
| job_event | Projection of `job.events`: the progress log. `message_id` is unique, which makes the projection idempotent. |
| job_result | What a job produced, for review: kind (cohort, entity, location, connection), ref_id, action (created, matched, merged, rejected) and the decision. |
| agent_status | Projection of `agent.heartbeat`: agent id, type, last seen, current job. |
| extraction_run | One LLM run: model, prompt version, stats. Also used by the connection builder. |

Job statuses: queued, running, paused, cancel_requested, done, failed, dead, cancelled. Job types: research_topic, research_entity, research_location, research_decade, fetch_url, extract_text, geocode, dedupe, validate, enrich_entity, refresh_source, build_connections (planned, D26). Priority, attempts and locking are Kafka concerns (topic choice, retry topics, consumer groups) and are not stored here.

## Conversations and agent log {#conversations}

D28, version 0.6, migration `0003_conversations.sql` (completion columns: D30, 0.7, `0004_dialog_complete.sql`). The store writes these three tables from the topics `chat.messages` and `agent.log`; they are the queryable copy of the Kafka log. The SQL is in [the schema](data-model#sql).

| Table | Content |
|---|---|
| `conversation` | One row per dialog: `id` (text; the uuid that web keeps in the browser cookie), `started_by` (the first user, D11), `created_at`, `last_message_at`. Since 0.7 (D30, migration `0004_dialog_complete.sql`): `completed_at` and `completed_by`, both NULL while the dialog is open. Completing a dialog sets them; the messages stay in `conversation_message`, and web continues with a new `id`. |
| `conversation_message` | One row per message, in the order `at`, `id`. `message_id` (uuid, unique) is the envelope id and the idempotency key. `sender_kind` is `user` or `agent`; `sender` is the person id or the agent name; `recipient` names the addressed party (NULL means the other side); `kind` is `message`, `handoff`, `llm_call` or `error`; `content` is text with no length limit (D22). For `llm_call` the columns `model`, `prompt_tokens`, `completion_tokens` and `latency_ms` say what the call cost. `job_id` ties the message to a job (no foreign key: the job projection is filled later), `data` holds free JSON. Deleting a conversation deletes its messages. |
| `agent_log` | One row per log line: `message_id` (unique), `at`, `level` (debug, info, warn, error), `agent`, `instance`, `event` (a short machine name), `message`, `conversation_id` and `job_id` (both without a foreign key, a line may exist without a dialog), `data`. |

Indexes serve the three questions that are asked: the messages of a conversation (`conversation_id, at, id`), the messages of a job, and the log by time, agent, conversation or job. Nothing is deleted automatically yet; a retention rule (delete log lines older than N days) is open (Q26).

## Messaging bookkeeping {#bookkeeping}

Two tables exist only because of the bus ([event-driven design](event-driven-design#reliability)):

- `outbox`: events written in the same transaction as the change they announce. A relay publishes them and sets `sent_at`.
- `processed_message`: `(message_id, consumer)`; a redelivered command finds its id here and has no second effect.

`setting` holds runtime configuration (LLM provider, model, budget, agent switches), written through the [command-center](command-center#settings); it never holds secrets. `saved_view` holds bookmarked query states.

## Snapshots {#snapshots}

(0.7, migration `0008_snapshots.sql`.) A snapshot is the set of filters applied on the Map tab at one moment, saved by a person under a name so that it can be restored later. The table `snapshot` is written by the store only, from the command `snapshot.save.v1`.

| Column | Type | Meaning |
|---|---|---|
| `id` | bigserial, primary key | |
| `name` | text, not empty, at most 200 characters | What the person typed; an empty name becomes the time of the save, `YYYY-MM-DD HH:MM:SS` (UTC). |
| `description` | text, at most 2000 characters, default empty | Optional. |
| `filters` | jsonb object | The query of the Map tab as URL parameters, each key with a list of values: `f` (the query was submitted), `cat`, `ent`, `loc`, `from`, `to`, `q`, `hall` and `hc` (the connection lines hidden). No other key is accepted: the list searches (`cs`, `es`, `ls`) and the selection (`sel`, `csel`) are not filters. |
| `created_by` | text | The configured person id ([D11](principles-goals#decisions), D27). |
| `created_at` | timestamptz, default now | |

Index `snapshot_by_time` on `(created_at DESC, id DESC)`. Snapshots are not edited or deleted by the application yet. The filters are kept as the same URL parameters the Map tab has in its address, so that restoring a snapshot is a link to `/map?...` and no second format exists. The older table `saved_view` (`slug`, `title`, `query`) is not used by it and stays unused.

## Indexes, deduplication {#indexes}

Key indexes:

- `cohort_decade (decade)` including `cohort_id`; `cohort (year_from, year_to)`; `cohort (category_id)`; GIN on `cohort.tags`.
- `cohort_entity (entity_id)`, `cohort_location (location_id)`.
- `connection (from_cohort_id)`, `(to_cohort_id)`, `(category_id)`; unique `(from_cohort_id, to_cohort_id, category_id)`.
- GiST on `location.geom` and `cohort_location.geom_override`.
- Trigram indexes on entity and location names and aliases.
- Unique: `entity.wikidata_id`, `location.geonames_id`, `raw_document.content_hash`, `job_event.message_id`.
- `outbox (sent_at) WHERE sent_at IS NULL`; `processed_message (processed_at)` for pruning.

Resolution keys:

- Entity: `wikidata_id`, else normalised name or alias plus kind plus life span.
- Location: geonames, pleiades or wikidata id, else normalised name or alias plus kind plus distance under 25 km.
- Cohort: primary entity, normalised title, year plus or minus 1, location within 50 km. Near-duplicates are merged, sources are unioned, and confidence rises when independent sources agree.
- Connection: the pair of cohorts plus the category; the pair is unordered for a two-way link.

## What is built today {#built}

The database is built: `migrations/0001_init.sql` creates 27 tables, the `db` container applies it on the first start together with two roles (`store_rw`, `companion_ro`) and mock data, and the `store` container reads and writes it. The web container maps the store's replies into `internal/model` (`internal/remote`), or reads `internal/mock` when no bus is configured. This is a deliberately reduced shape behind the seam ([web](web#backend)).

| Real model | Built today |
|---|---|
| Full schema (section [SQL schema](data-model#sql)) | Created in the database by `migrations/0001_init.sql` (27 tables, PostGIS, pg_trgm). Applied by the db init scripts, not yet by a `migrate` job. |
| Dictionaries and cohorts | Written through the store commands `entity.upsert`, `location.upsert`, `cohort.upsert` and `category.edit`. Deleting a dictionary row, `entity.merge` and relation edits are not built. No web page edits them yet. |
| Cohort with `entity_id`, `location_id` | In the database: the full shape (dates, calendar, precision, confidence, time buckets in `cohort_decade`). In web: `Cohort` with `Entity` and `Place` as plain strings, `Lon`, `Lat`, `Year`, `Significance`, `Source`. No month, day, calendar, bucket or confidence. |
| Editable category table | Database: the 12 starter categories from the migration, editable through `category.edit`. Web mock: `Category` {slug, name, colour, glyph}, starter set plus three Russian categories: 15 in total. |
| Candidate from an agent | `Candidate` = cohort + confidence + status + job. Database: cohorts with status `needs_review` or `rejected`, written by the resolver agent since 0.6 (`generated = true`). The mock agent answers five fixed topics; the real agents run in the agents container. |
| Query parameters | `Query`: `f`, `cat`, `ent`, `loc`, `from`, `to`, `q`, `cs`, `es`, `ls`. Fields are AND, values in a field are OR. Filters run in web over the list returned by the store. |
| Data | Database (mock data from `deployments/docker/db`): 19 locations, 25 entities, 18 cohorts (16 published on the map, 1 needs review, 1 rejected), 5 connection categories, 6 connections, 4 jobs. Web mock (only without `KAFKA_BROKERS`): 75 cohorts, 73 entity names, 57 place names, 15 of the cohorts Russian. |

Search folding (`model.Fold`) lower-cases and treats "e with diaeresis" as "e", so "петр" finds "Пётр". The same rule runs in `app.js`. Transliteration is not supported.

## SQL schema {#sql}

The full schema (PostgreSQL 16, PostGIS 3, pg_trgm). It is created by `migrations/0001_init.sql`; the listing below is the design copy.

```include schema.sql
```
