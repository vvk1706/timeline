# Architecture

## System architecture diagram

```mermaid
%%{init: {"themeVariables": {"fontSize": "18px"}}}%%
flowchart TB
  user(["Browser"])

  subgraph uinet["uinet: ports published on 127.0.0.1"]
    direction LR
    web["<b>web</b><br/>:8086"]
    kui["<b>kafka-companion</b><br/>Kafka UI :8081"]
    pga["<b>db-companion</b><br/>pgAdmin :8082"]
  end

  subgraph busnet["busnet (internal): web and kafka-companion are members too"]
    direction LR
    topics["<b>topics</b><br/>one-shot"]
    kafka[("<b>kafka</b><br/>:9092")]
    store["<b>store</b><br/>only DB client"]
    agents["<b>agents</b><br/>planned"]
  end

  subgraph dbnet["dbnet (internal): db-companion is a member too"]
    db[("<b>db</b><br/>PostgreSQL + PostGIS")]
  end

  user -->|HTTP| web
  user -->|HTTP| kui
  user -->|HTTP| pga
  web <-->|"commands, queries,<br/>replies, events"| kafka
  kui -->|admin| kafka
  topics -->|create topics| kafka
  agents -.->|planned| kafka
  kafka <-->|"commands, queries,<br/>replies, events"| store
  store -->|"SQL (store_rw)"| db
  pga -->|"SQL (read-only)"| db

  style uinet fill:#ffffff,stroke:#9aa4b2
  style busnet fill:#f7f8fa,stroke:#9aa4b2
  style dbnet fill:#f7f8fa,stroke:#9aa4b2
  style agents stroke-dasharray: 5 5
```

`web`, `kafka-companion` and `db-companion` are drawn in the host-facing network, but each also belongs to the internal network named in the
subgraph titles (`web` and `kafka-companion` to `busnet`, `db-companion` to `dbnet`); Mermaid cannot place a node in two boxes.
The topics behind the arrows:

| Arrow | Topics |
|---|---|
| web to kafka | `store.commands` (review decisions, manual upserts and deletes), `query.requests` (reads), `jobs.manual` (research jobs) |
| kafka to web | `query.replies` (replies to queries and commands), `cohort.published` and `dictionary.changed` (cache invalidation) |
| kafka to store | `store.commands` and its retry tiers, `query.requests` |
| store to kafka | replies on `query.replies`, outbox events on `cohort.published` and `dictionary.changed`, moves to `retry.*` and `dlq` topics |

Three Docker networks implement the access rules:

| Network | Members | Purpose |
|---|---|---|
| `busnet` (internal) | kafka, topics, store, web, kafka-companion | Only containers on it can reach `kafka:9092`. No published ports |
| `dbnet` (internal) | db, store, db-companion | Only `store` (and the read-only pgAdmin) can reach `db:5432` |
| `uinet` | web, kafka-companion, db-companion | Carries the ports published on `127.0.0.1` |

`web` is on `busnet` and `uinet` but not on `dbnet`, so it **cannot** reach the database even if compromised.
The same rule is enforced in Kubernetes with NetworkPolicies (see [Deployment](deployment.md)).

## Containers

| Container | Image / source | Role | Talks to |
|---|---|---|---|
| `web` | `cmd/web/Dockerfile` (`chronomap-web:0.1`) | Presentation layer: renders the Map, Agents and Edit tabs, turns user actions into Kafka messages | Kafka only |
| `store` | `cmd/store/Dockerfile` (`chronomap-store:0.1`) | Owns the database. Applies commands, answers queries, relays outbox events, prunes bookkeeping | Kafka, PostgreSQL |
| `kafka` | `kafka/Dockerfile` (`timeline-kafka:0.1`, Apache Kafka 3.8.0) | Message bus, KRaft single node, topic auto-creation off | - |
| `topics` | same image as `kafka` + `kafka/create-topics.sh` | One-shot, idempotent topic creation | Kafka |
| `db` | `postgis/postgis:16-3.4` | PostgreSQL + PostGIS, schema applied by init scripts | - |
| `kafka-companion` | `kafka/companion/Dockerfile` (Provectus Kafka UI v0.7.2) | Operator UI for topics and messages | Kafka |
| `db-companion` | `db/companion/Dockerfile` (pgAdmin 4) | Operator UI with a read-only database role | PostgreSQL |
| `agents` | not built | Will research topics and propose cohorts | Kafka (planned) |
| `migrate` | not built | Will apply schema migrations | PostgreSQL (planned) |

## Go package architecture

```mermaid
flowchart LR
  cmdweb["cmd/web"]
  cmdstore["cmd/store"]
  web["internal/web"]
  remote["internal/remote"]
  mock["internal/mock"]
  store["internal/store"]
  bus["internal/bus"]
  model["internal/model"]
  mapsvg["internal/mapsvg"]
  ne["data/naturalearth"]

  cmdweb --> web
  cmdweb --> remote
  cmdweb --> mock
  cmdweb --> ne
  cmdstore --> store
  web --> model
  web --> mapsvg
  remote --> bus
  remote --> model
  mock --> model
  store --> bus
```

| Package | Responsibility | Depends on |
|---|---|---|
| `internal/bus` | The Kafka contract: `Envelope`, topic and type names, all payload structs, `Producer`, `Consumer` (retry/DLQ), `Listener`, `Requester` | franz-go |
| `internal/model` | UI-side domain types (`Category`, `Cohort`, `Candidate`, `ChatMsg`) and the `Query` filter | stdlib |
| `internal/store` | Command handlers, query handlers, outbox relay, pruning, `Service` that wires consumers | `bus`, pgx |
| `internal/remote` | `Backend` implementation that talks to the store over Kafka, with caches | `bus`, `model` |
| `internal/mock` | `Backend` implementation on in-memory seed data (75 cohorts) | `model` |
| `internal/web` | HTTP handlers, templates, static assets, view models | `model`, `mapsvg` |
| `internal/mapsvg` | Equal Earth projection, base map path from GeoJSON, marker glyph shapes, SVG rendering | stdlib |

`web.Backend` is the seam between pages and data:

```go
type Backend interface {
    Categories() []model.Category
    Cohorts() []model.Cohort
    Cohort(id int) (model.Cohort, bool)
    Candidates() []model.Candidate
    Chat() []model.ChatMsg
    Say(text string)
    Review(id int, approve bool)
    ApproveAbove(min float64) int

    // Edit tab (v0.5)
    AllCohorts() []model.Cohort
    Entities() []model.Entity
    Locations() []model.Location
    ConnCategories() []model.ConnCategory
    Connections(cohortID int) []model.Connection
    Usage(target string, id int) model.Usage
    SaveEntity(by string, e model.Entity) (int, error)
    SaveLocation(by string, l model.Location) (int, error)
    SaveCohort(by string, c model.Cohort) (int, error)
    SaveConnection(by string, k model.Connection) (int, error)
    Delete(by, target string, id int, withConnections bool) error
}
```

`cmd/web` picks the implementation at start-up: `remote.Backend` when `KAFKA_BROKERS` is set,
`mock.Backend` otherwise.

## Message flows

### Read: query request and reply

```mermaid
sequenceDiagram
  autonumber
  participant B as Browser
  participant W as web (remote.Backend)
  participant K as Kafka
  participant S as store
  participant D as PostgreSQL

  B->>W: GET /map
  W->>W: cache miss (30 s TTL)
  W->>K: query.requests: query.run.v1 {kind: cohorts}, reply_to = query.replies, key = kind
  K->>S: consumer group store-query
  S->>D: SELECT ... WHERE status = 'published' (bound parameters)
  D-->>S: rows
  S->>K: query.replies: query.reply.v1, same correlation_id, page 1 (up to 900 KB)
  K-->>W: Listener (no group, reads from end)
  W->>W: Requester.Deliver matches correlation_id
  opt more pages (next > offset)
    W->>K: query.run.v1 with offset = next
    K->>S: ...
    S->>K: next page
  end
  W-->>B: HTML with inline SVG map
```

### Write: command with result

```mermaid
sequenceDiagram
  autonumber
  participant W as web
  participant K as Kafka
  participant S as store
  participant D as PostgreSQL
  participant R as outbox relay (in store)

  W->>K: store.commands: review.decide.v1, reply_to = query.replies
  K->>S: consumer group store
  S->>D: BEGIN
  S->>D: INSERT processed_message ON CONFLICT DO NOTHING
  alt message already processed
    S->>D: ROLLBACK
    S->>K: command.result.v1 {ok: true, duplicate: true}
  else new message
    S->>D: apply change (UPDATE cohort ...)
    S->>D: INSERT outbox (cohort.published.v1)
    S->>D: COMMIT
    S->>K: command.result.v1 {ok: true, count: n}
  end
  K-->>W: reply, web clears its caches
  loop every 200 ms
    R->>D: SELECT unsent outbox rows FOR UPDATE SKIP LOCKED
    R->>K: cohort.published (key = cohort id)
    R->>D: UPDATE outbox SET sent_at
  end
  K-->>W: cohort.published event, web clears its caches
```

### Failure handling of a command

```mermaid
flowchart TD
  m[Record on store.commands] --> p{Envelope valid?}
  p -- no, poison --> dlq[store.commands.dlq]
  p -- yes --> h[Handler: transaction]
  h --> r{Result}
  r -- ok --> c[Commit offset]
  r -- "rejected on merits<br/>(invalid, not_found, conflict)" --> ans["command.result.v1 ok=false<br/>no retry"]
  ans --> c
  r -- "transient error<br/>(DB down, timeout)" --> t1[store.commands.retry.1m]
  t1 -- fails again --> t2[store.commands.retry.10m]
  t2 -- fails again --> t3[store.commands.retry.1h]
  t3 -- fails again --> dlq
```

### Research request (job)

```mermaid
sequenceDiagram
  participant U as User
  participant W as web
  participant K as Kafka
  participant A as agents (planned)

  U->>W: POST /agents/chat text="Silk Road trade"
  W->>K: jobs.manual: job.requested.v1 {type: research_topic, params: {topic}, origin: manual}
  W-->>U: chat reply "sent to the agents ... no agent has picked it up yet"
  K-->>A: planned consumer
  A-->>K: planned: store.commands cohort.upsert.v1 (generated = true)
  K-->>W: cohort.published invalidates caches, candidates appear in review
```

Today nothing consumes `jobs.manual`; the message waits in Kafka (retention 30 days) until an agent exists.

## Reliability and consistency rules

| Rule | Where | How |
|---|---|---|
| Only the store touches the database (G12) | `internal/store`, compose networks | `web` has no DB credentials and no route to `dbnet` |
| Queries are never SQL | `internal/bus/messages.go`, `store/query.go` | A query has a `kind` and typed `params`; the store compiles it to SQL with bound parameters |
| At-least-once delivery, idempotent effect | `store.runCommand` | `processed_message (message_id, consumer)` is inserted in the same transaction as the change; a redelivery is a no-op answered with `duplicate: true` |
| No lost events | `store/outbox.go` | Events are written to the `outbox` table in the same transaction as the change and published by a relay; a crash can duplicate an event but never lose one |
| Ordered events | `RelayOnce` | Rows are sent in `id` order; on a publish failure the batch stops so later rows wait |
| Multiple store instances | `RelayOnce` | `FOR UPDATE SKIP LOCKED` lets a second instance take other rows |
| Offsets committed after handling | `bus.Consumer.Run` | Auto-commit is off; offsets are committed only for records whose handler returned |
| Retry without blocking | `store.Service.Run` | Every retry tier is read by its own consumer group, so a sleeping tier never holds back the main topic |
| Deterministic failures are answered, not retried | `store.classify` | SQLSTATE `23505` becomes `conflict`; other `23xxx`/`22xxx` become `invalid`; other errors are retried |
| Message size | `store/query.go` | A reply page is cut at 900 KB; `next` carries the offset of the following page |
| Web stays up when the store is down | `remote.cache` | A failed fetch returns the last good value; `web` serves pages even when Kafka is unreachable |
| Pruning | `store.RunPrune` | Hourly delete of `processed_message` and sent `outbox` rows older than `PROCESSED_RETENTION` (default 168 h) |

## Security posture

* `web` and `store` run as `nonroot` in distroless images, read-only root filesystem, all capabilities dropped,
  `no-new-privileges`.
* The store password is a mounted secret file (`DB_PASSWORD_FILE`), merged into `DB_URL` at start-up; it never
  appears in the environment.
* Database roles: `store_rw` has DML but no DDL; `companion_ro` has `SELECT` only, read-only sessions, a 30 s
  statement timeout and 5 connections.
* Published ports are bound to `127.0.0.1` only. Kafka itself is not published unless the debug override is used.
* `web` sends `Content-Security-Policy: default-src 'self'` and related headers (see [Web application](web.md#security-headers)).
* Kafka traffic is `PLAINTEXT` inside the internal network; there is no authentication on the bus yet.
