# Overview

## What Chronomap is

Chronomap is a historical atlas on a world map. The unit of knowledge is the **cohort**: one
source-backed statement that answers *who* (entities), *what* (title and summary), *where*
(locations) and *when* (a signed year range, `-44` = 44 BCE, no year 0). Cohorts are drawn as
markers on an Equal Earth map, filtered by category, entity, place, time range and free text, and
linked to each other by **connections** (cause, consequence, influence, ...).

Cohorts can be proposed by AI agents. Agent proposals are not shown as facts: they wait in a review
queue (status `needs_review`) until a person approves or rejects them, or until a publishing policy
based on confidence and number of sources lets them through.

## What exists today

| Part | State | Notes |
|---|---|---|
| `web` container | built | Server-rendered HTML, three tabs (Map, Agents, Edit), works without JavaScript; scripts only enhance it |
| `store` container | built | The only process with a database connection. Consumes commands and queries from Kafka, writes PostgreSQL, publishes events through an outbox |
| Kafka (single broker, KRaft) | built | Topics created by a one-shot script, retry and dead-letter topics for the consumed pipeline topics |
| PostgreSQL 16 + PostGIS | built | Schema `migrations/0001_init.sql` + `0002_manual_edit.sql`, roles `store_rw` and `companion_ro`, mock data |
| Kafka UI and pgAdmin companions | built | Loopback-only operator tools |
| In-memory mock backend | built | Used by `web` when `KAFKA_BROKERS` is not set |
| `agents` containers | **planned** | No agent code exists. `web` publishes research jobs on `jobs.manual`; nothing consumes them yet |
| `migrate` container | **planned** | Today the schema is applied by the database image as an init script |
| Job, agent and settings projections | **planned** | Tables exist (`job`, `job_event`, `job_result`, `agent_status`, `setting`) but no Go code reads or writes them |

## How the pieces talk (short version)

```mermaid
flowchart LR
  B([Browser]) -->|HTTP| W[web]
  W -->|commands, queries, jobs| K[(Kafka)]
  K -->|replies, events| W
  K -->|commands, queries| S[store]
  S -->|replies, events| K
  S -->|SQL| D[(PostgreSQL + PostGIS)]
```

* The browser only ever talks HTTP to `web`.
* `web` holds no database credentials. It reads by sending a **query request** over Kafka and writes by
  sending a **command** over Kafka.
* `store` answers on the topic named in the request's `reply_to` and announces changes as events
  through a transactional outbox.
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
| Candidate | A cohort proposed by an agent (`generated = true`) that waits for review |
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
data/naturalearth/  embedded Natural Earth country polygons (public domain GeoJSON)
internal/
  bus/            Kafka contract: envelope, topics, message payloads, producer, consumer, request/reply
  model/          shared domain types and the query (filter) logic of the map
  store/          command handlers, query handlers, outbox relay, pruning, service wiring
  remote/         Kafka-backed implementation of the web Backend interface
  mock/           in-memory Backend with seed data
  web/            HTTP handlers, templates, static JS/CSS
  mapsvg/         server-side SVG map renderer (Equal Earth projection, marker glyphs)
migrations/       0001_init.sql, 0002_manual_edit.sql (PostgreSQL/PostGIS schema)
kafka/            broker image, Kafka UI image, create-topics.sh
db/companion/     pgAdmin image and server list
deployments/
  docker/         docker-compose.yml, Makefile, database init scripts, mock data SQL
  k8s/            Kustomize manifests for Kafka, web, Kafka UI, database, pgAdmin
projects/         design specification (markdown sources, build.py, generated txt/html)
reports/          daily progress reports
doc/              this documentation
```

## Technology

| Area | Choice |
|---|---|
| Language | Go (`go.mod`: `go 1.22`; images build with `golang:1.23-alpine`) |
| Kafka client | `github.com/twmb/franz-go` v1.18.1 |
| Database driver | `github.com/jackc/pgx/v5` v5.7.2 (pool) |
| Broker | Apache Kafka 3.8.0, single node, KRaft, 6 partitions per topic, 1 MB message limit |
| Database | PostgreSQL 16 with PostGIS 3.4 (`postgis/postgis:16-3.4`), extensions `postgis` and `pg_trgm` |
| Map | Equal Earth projection computed in Go, rendered as inline SVG, no map library |
| Front end | Go `html/template`, plain JavaScript (no framework, no build step), one CSS file |
| Images | Multi-stage builds, static binaries, `distroless/static-debian12:nonroot` |
