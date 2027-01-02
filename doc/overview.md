# Overview

## What Chronomap is

Chronomap is a historical atlas on a world map. The unit of knowledge is the **cohort**: one
source-backed statement that answers *who* (entities), *what* (title and summary), *where*
(locations) and *when* (a signed year range, `-44` = 44 BCE, no year 0). Cohorts are drawn as
markers on an Equal Earth map, filtered by category, entity, place, time range and free text, and
linked to each other by **connections** (cause, consequence, influence, ...).

Cohorts can be proposed by AI agents. Agent proposals are not shown as facts: they wait in a review
queue (status `needs_review`) until a person approves or rejects them, or until a publishing policy
based on confidence and number of sources lets them through. A proposal that repeats a published cohort
(same title, start year within 1) is marked **already existed** and offers Replace and Merge instead of Accept.

## What exists today

| Part | State | Notes |
|---|---|---|
| `web` container | built | Server-rendered HTML, two tabs (Map with double-click edit window and the **Snapshot** / **Load Snapshot** buttons, Agents), works without JavaScript; scripts only enhance it. The Agents tab has the dialog with the AI agents (with Complete dialog) and the unified review list for cohorts and connections (Accept, Reject, Delete, Replace) |
| `command-center` container | **built (v0.7)** | Operator console with Data, Events, Agents and Controls tabs. No database access: it listens to Kafka topics and sends queries. Controls has the working **Edit Enabled** switch (`setting.set.v1`); the rest is still a mock. The Data tab also lists the snapshots. See [Command Centre](command-center.md) |
| `store` container | built | The only process with a database connection. Consumes commands and queries from Kafka, writes PostgreSQL, publishes events through an outbox |
| Kafka (single broker, KRaft) | built | Topics created by a one-shot script, retry and dead-letter topics for the consumed pipeline topics |
| PostgreSQL 16 + PostGIS | built | Schema `migrations/0001_init.sql` to `0008_snapshots.sql`, roles `store_rw` and `companion_ro`, mock data |
| Kafka UI and pgAdmin companions | built | Loopback-only operator tools |
| In-memory mock backend | built | Used by `web` when `KAFKA_BROKERS` is not set |
| `agents` container | **built (v0.6)** | Concierge, researcher, resolver and connector (v0.7, the connection builder) call the Gemini API (the only container with internet and the LLM key). People talk to them on the Agents tab; proposals arrive as `needs_review` candidates, written in the language of the person's message with summaries of at least 100 words. The dialog and the agents' log travel on Kafka and are stored by the `store` (`conversation`, `conversation_message`, `agent_log`). Real Gemini calls need a key (`make gemini-key`); they were checked live on Docker and Kubernetes in v0.7. More agents (extraction, scheduler) are planned |
| `migrate` container | **planned** | Today the schema is applied by the database image as an init script |
| Job, agent and settings projections | **planned** | Tables exist (`job`, `job_event`, `job_result`, `agent_status`, `setting`) but no Go code reads or writes them, except `setting`, which holds the Edit Enabled switch (v0.7); the agents publish `job.events` and `agent.heartbeat`, and only the Command Centre observes them (in memory, nothing is stored) |

## How the pieces talk (short version)

```mermaid
flowchart LR
  B([Browser]) -->|HTTP| W[web]
  W -->|commands, queries, chat| K[(Kafka)]
  K -->|replies, events| W
  K -->|commands, queries, chat, agent log| S[store]
  K -->|10 topics, listen only| C[command-center]
  C -->|queries| K
  B -->|HTTP| C
  S -->|replies, events| K
  S -->|SQL| D[(PostgreSQL + PostGIS)]
  K <-->|chat, jobs, candidates, commands| A[agents]
  A -->|HTTPS| G([Gemini API])
```

* The browser only ever talks HTTP to `web`.
* `web` holds no database credentials. It reads by sending a **query request** over Kafka and writes by
  sending a **command** over Kafka.
* `store` answers on the topic named in the request's `reply_to` and announces changes as events
  through a transactional outbox.
* `agents` has no database and no inbound port; it talks to Kafka and, outbound only, to the Gemini API. The
  person's chat messages, the agents' replies and the agents' log lines are Kafka messages that the `store` also
  writes to the database.
* `command-center` has no database credentials either. It listens to ten topics for its Events tab and agent
  health, and sends queries for the tables it shows.
* The full picture with networks and ports is in [Architecture](architecture.md).

## Core vocabulary

| Term | Meaning |
|---|---|
| Cohort | One source-backed statement: title, summary, category, year range, entities, locations, sources, confidence, status |
| Category | An editable class of cohorts with a colour and a marker glyph; `other` is the undeletable fallback |
| Entity | Dictionary row for *who*: person, country, empire, dynasty, organisation, people, religion, work, other |
| Location | Dictionary row for *where*: city, site, region, sea, river, ... with optional PostGIS geometry |
| Source | A URL with title, publisher and licence; evidence for a cohort or a connection |
| Connection | A link between two cohorts with a category, a description and an effect; one-way or two-way |
| Candidate | A cohort proposed by an agent (`generated = true`) that waits for review. When it repeats a published cohort, `duplicate_of` points to that cohort |
| Dialog | A conversation between a person and the agents; completing it marks the conversation as completed and starts a new one |
| Snapshot | The filters of the Map tab at one moment, saved under a name and a description (v0.7); loading one opens the Map with those filters |
| Time bucket | The derived "decade" of a year: 10 years from 3000 BCE on, then 100, 1000 and 10000 years going back |
| Envelope | The JSON wrapper every Kafka message uses |
| Outbox | Table written in the same transaction as a change; a relay publishes its rows to Kafka |

## Cohort status life cycle

```mermaid
stateDiagram-v2
  [*] --> needs_review: agent proposal, confidence 0.5 or more
  [*] --> rejected: agent proposal, confidence below 0.5
  [*] --> published: auto_publish, confidence 0.8 or more, two sources or more
  [*] --> draft: explicit status
  needs_review --> published: review.decide approve
  needs_review --> rejected: review.decide reject
  draft --> published: review.decide approve
  published --> rejected: review.decide reject
  rejected --> published: review.decide approve
```

The first status of a new cohort comes from the sender (`status` field) or, when empty, from the
publish policy (see [Kafka messages](kafka-messages.md#cohortupsertv1)). Only `published` cohorts
appear on the map.

## Repository layout

```text
cmd/
  web/            web server entry point (+ Dockerfile)
  store/          store service entry point (+ Dockerfile)
  agents/         agents container entry point (+ Dockerfile)
  command-center/ Command Centre entry point (+ Dockerfile)
data/naturalearth/  embedded Natural Earth country polygons (public domain GeoJSON)
internal/
  bus/            Kafka contract: envelope, topics, message payloads, producer, consumer, request/reply
  llm/            LLM client interface, Gemini REST client, daily token budget
  agents/         concierge, researcher, resolver, connector, runtime (consumer groups, heartbeat), agent log
  cc/             Command Centre: Backend interface, Kafka-backed and mock backends, HTTP server, templates
  model/          shared domain types and the query (filter) logic of the map
  store/          command handlers, query handlers, outbox relay, pruning, service wiring
  remote/         Kafka-backed implementation of the web Backend interface
  mock/           in-memory Backend with seed data
  web/            HTTP handlers, templates, static JS/CSS
  mapsvg/         server-side SVG map renderer (Equal Earth projection, marker glyphs)
migrations/       0001_init.sql to 0008_snapshots.sql (PostgreSQL/PostGIS schema)
kafka/            broker image, Kafka UI image, create-topics.sh
db/companion/     pgAdmin image and server list
deployments/
  docker/         docker-compose.yml, Makefile, database init scripts, mock data SQL
  k8s/            Kustomize manifests for Kafka, web, store, agents, command-center, Kafka UI, database, pgAdmin
projects/         design specification (markdown sources, build.py, generated txt/html)
reports/          daily progress reports
doc/              this documentation (+ app-map.html, an interactive map of the application)
```

## Technology

| Area | Choice |
|---|---|
| Language | Go (`go.mod`: `go 1.22`; images build with `golang:1.23-alpine`) |
| Kafka client | `github.com/twmb/franz-go` v1.18.1 |
| LLM | Google Gemini REST API (`generateContent`, structured JSON output), plain `net/http`, no SDK; default model `gemini-3.5-flash-lite` |
| Database driver | `github.com/jackc/pgx/v5` v5.7.2 (pool) |
| Broker | Apache Kafka 3.8.0, single node, KRaft, 6 partitions per topic, 1 MB message limit |
| Database | PostgreSQL 16 with PostGIS 3.4 (`postgis/postgis:16-3.4`), extensions `postgis` and `pg_trgm` |
| Map | Equal Earth projection computed in Go, rendered as inline SVG, no map library |
| Front end | Go `html/template`, plain JavaScript (no framework, no build step), one CSS file |
| Images | Multi-stage builds, static binaries, `distroless/static-debian12:nonroot` |
