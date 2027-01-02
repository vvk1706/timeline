# Architecture

## System architecture diagram

```mermaid
%%{init: {"themeVariables": {"fontSize": "18px"}}}%%
flowchart TB
  user(["Browser"])

  subgraph uinet["uinet: ports published on 127.0.0.1"]
    direction LR
    web["<b>web</b><br/>:8086"]
    cc["<b>command-center</b><br/>:8087"]
    kui["<b>kafka-companion</b><br/>Kafka UI :8081"]
    pga["<b>db-companion</b><br/>pgAdmin :8082"]
  end

  subgraph busnet["busnet (internal): web, command-center and kafka-companion are members too"]
    direction LR
    topics["<b>topics</b><br/>one-shot"]
    kafka[("<b>kafka</b><br/>:9092")]
    store["<b>store</b><br/>only DB client"]
    agents["<b>agents</b><br/>concierge, researcher,<br/>resolver, connector"]
  end

  subgraph dbnet["dbnet (internal): db-companion is a member too"]
    db[("<b>db</b><br/>PostgreSQL + PostGIS")]
  end

  user -->|HTTP| web
  user -->|HTTP| cc
  user -->|HTTP| kui
  user -->|HTTP| pga
  web <-->|"commands, queries,<br/>replies, events"| kafka
  cc <-->|"listens to 10 topics,<br/>queries"| kafka
  kui -->|admin| kafka
  topics -->|create topics| kafka
  agents <-->|"chat, jobs, candidates,<br/>log, commands"| kafka
  agents -->|"HTTPS (Gemini API)"| llm(["Gemini API"])
  kafka <-->|"commands, queries,<br/>replies, events"| store
  store -->|"SQL (store_rw)"| db
  pga -->|"SQL (read-only)"| db

  style uinet fill:#ffffff,stroke:#9aa4b2
  style busnet fill:#f7f8fa,stroke:#9aa4b2
  style dbnet fill:#f7f8fa,stroke:#9aa4b2
  style llm fill:#ffffff,stroke:#9aa4b2
```

`web`, `command-center`, `kafka-companion` and `db-companion` are drawn in the host-facing network, but each also belongs to the internal network named in the
subgraph titles (`web`, `command-center` and `kafka-companion` to `busnet`, `db-companion` to `dbnet`); Mermaid cannot place a node in two boxes.
The topics behind the arrows:

| Arrow | Topics |
|---|---|
| web to kafka | `store.commands` (review decisions, manual upserts and deletes), `query.requests` (reads), `chat.messages` (what the person types) |
| kafka to web | `query.replies` (replies to queries and commands, and the conversation), `cohort.published` and `dictionary.changed` (cache invalidation) |
| agents to kafka | `chat.messages` (replies, hand-offs, model calls), `jobs.manual`, `cohort.candidates`, `job.events`, `agent.log`, `agent.heartbeat`, `store.commands` (entity, location and cohort upserts), `query.requests` |
| kafka to agents | `chat.messages` (concierge), `jobs.manual` (researcher), `cohort.candidates` (resolver), `query.replies`, and their retry tiers |
| kafka to store | `store.commands`, `chat.messages` and `agent.log` with their retry tiers, `query.requests` |
| store to kafka | replies on `query.replies`, outbox events on `cohort.published` and `dictionary.changed`, moves to `retry.*` and `dlq` topics |
| kafka to command-center | A group-less `Listener` on `cohort.published`, `dictionary.changed`, `job.events`, `agent.heartbeat`, `store.commands`, `jobs.manual`, `jobs.scheduled`, `job.control`, `query.requests`, `query.replies` (the Events tab and agent health) |
| command-center to kafka | `query.requests` only (entities, locations, cohorts, connections, dialogs, conversations, messages, agent logs, agent usage) |

Four Docker networks implement the access rules:

| Network | Members | Purpose |
|---|---|---|
| `busnet` (internal) | kafka, topics, store, web, agents, command-center, kafka-companion | Only containers on it can reach `kafka:9092`. No published ports |
| `dbnet` (internal) | db, store, db-companion | Only `store` (and the read-only pgAdmin) can reach `db:5432` |
| `uinet` | web, command-center, kafka-companion, db-companion | Carries the ports published on `127.0.0.1` |
| `internet` | agents | Outbound access to the Gemini API. The only container with it. Nothing is published |

`web` and `command-center` are on `busnet` and `uinet` but not on `dbnet`, so they **cannot** reach the database even if compromised. `agents` is on `busnet` and `internet` only: it has no database and no inbound port.
The same rule is enforced in Kubernetes with NetworkPolicies (see [Deployment](deployment.md)).

## Containers

| Container | Image / source | Role | Talks to |
|---|---|---|---|
| `web` | `cmd/web/Dockerfile` (`chronomap-web:0.7`) | Presentation layer: renders the Map (with edit window) and Agents tabs, turns user actions into Kafka messages | Kafka only |
| `command-center` | `cmd/command-center/Dockerfile` (`chronomap-command-center:0.7`) | Operator console: Data, Events, Agents and Controls (Edit Enabled switch; rest mock) tabs (see [Command Centre](command-center.md)) | Kafka only |
| `store` | `cmd/store/Dockerfile` (`chronomap-store:0.7`) | Owns the database. Applies commands, answers queries, relays outbox events, prunes bookkeeping | Kafka, PostgreSQL |
| `kafka` | `kafka/Dockerfile` (`timeline-kafka:0.1`, Apache Kafka 3.8.0) | Message bus, KRaft single node, topic auto-creation off | - |
| `topics` | same image as `kafka` + `kafka/create-topics.sh` | One-shot, idempotent topic creation | Kafka |
| `db` | `postgis/postgis:16-3.4` | PostgreSQL + PostGIS, schema applied by init scripts | - |
| `kafka-companion` | `kafka/companion/Dockerfile` (Provectus Kafka UI v0.7.2) | Operator UI for topics and messages | Kafka |
| `db-companion` | `db/companion/Dockerfile` (pgAdmin 4) | Operator UI with a read-only database role | PostgreSQL |
| `agents` | `cmd/agents/Dockerfile` (`chronomap-agents:0.7`) | Four agents (concierge, researcher, resolver, connector) that talk to people and call the Gemini API; the only container with internet and the API key | Kafka, Gemini API |
| `migrate` | not built | Will apply schema migrations | PostgreSQL (planned) |

## Go package architecture

```mermaid
flowchart LR
  cmdweb["cmd/web"]
  cmdstore["cmd/store"]
  cmdagents["cmd/agents"]
  cmdcc["cmd/command-center"]
  cc["internal/cc"]
  agents["internal/agents"]
  llm["internal/llm"]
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
  cmdagents --> agents
  cmdcc --> cc
  cc --> bus
  agents --> llm
  agents --> bus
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
| `internal/agents` | The three agents (`concierge.go`, `researcher.go`, `resolver.go`), the `Roster`, the `Runtime` (consumer groups, retry tiers, heartbeat) and the Kafka-backed agent log (`log.go`) | `bus`, `llm` |
| `internal/cc` | The Command Centre: `Backend` interface, `RemoteBackend` (Kafka listener and queries), `MockBackend`, HTTP `Server`, templates and static files | `bus` |
| `internal/llm` | `Client` interface, the Gemini implementation (`gemini.go`) and the daily token `Budget` | stdlib |
| `internal/web` | HTTP handlers, templates, static assets, view models | `model`, `mapsvg` |
| `internal/mapsvg` | Equal Earth projection, base map path from GeoJSON, marker glyph shapes, SVG rendering | stdlib |

`web.Backend` is the seam between pages and data:

```go
type Backend interface {
    Categories() []model.Category
    Cohorts() []model.Cohort
    Cohort(id int) (model.Cohort, bool)
    Candidates() []model.Candidate
    Chat(conv string) []model.ChatMsg
    Say(conv, by, text string)
    Review(id int, approve bool)
    ResolveDuplicate(id int, replace bool) error // v0.7: Replace (true) or Merge (false) into the existing cohort
    CompleteDialog(conv, by string) error        // v0.7: ends the dialog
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

### Conversation and research request

```mermaid
sequenceDiagram
  participant U as User
  participant W as web
  participant K as Kafka
  participant C as concierge
  participant R as researcher
  participant V as resolver
  participant G as Gemini API
  participant S as store

  U->>W: POST /agents/chat text="research the Silk Road"
  W->>K: chat.messages: chat.message.v1 {conversation_id, sender_kind: user}
  W-->>U: 303 redirect, page reloads itself every 4 s
  K-->>C: chat.message.v1
  C->>S: query.requests: conversation (the last turns)
  C->>G: generateContent (system prompt, turns, JSON schema)
  G-->>C: {action: research, reply, topic}
  C->>K: chat.messages: llm_call, reply, handoff
  C->>K: jobs.manual: job.requested.v1 {type: research_topic, params}
  K-->>R: job.requested.v1
  R->>G: generateContent (topic, categories, JSON schema)
  G-->>R: candidates by name
  R->>K: chat.messages: llm_call, handoff
  R->>K: cohort.candidates: cohort.candidates.v1 (names, never ids)
  K-->>V: cohort.candidates.v1
  V->>S: query.requests: entities, locations
  V->>S: store.commands: entity.upsert, location.upsert, cohort.upsert (generated, needs_review)
  V->>K: chat.messages: "Proposed N facts, M wait for your review"
  K-->>S: chat.messages, agent.log (stored in conversation_message, agent_log)
  K-->>W: cohort.published invalidates caches, candidates appear in review
```

### Candidate that repeats a published cohort (v0.7)

```mermaid
sequenceDiagram
  participant V as resolver
  participant S as store
  participant D as PostgreSQL
  participant W as web
  participant U as User

  V->>S: store.commands: cohort.upsert.v1 (generated)
  S->>D: published cohort with same title (ignoring case), start year within 1?
  S->>D: INSERT candidate with duplicate_of = that cohort, needs_review
  S-->>V: command.result.v1 {duplicate_of}
  W->>S: query candidates (duplicate_of in every row)
  W-->>U: card "already existed" + link, buttons Replace, Merge, Reject, Delete
  U->>W: POST /agents/review action=replace or merge
  W->>S: store.commands: review.decide.v1 {decision: replace or merge, target: existing cohort}
  S->>D: update the existing cohort, remove the candidate, rebuild time buckets
  S->>D: INSERT outbox (cohort.published for both changes)
```

Accept is refused for such a candidate (`conflict`) and "Approve all" skips it. Replace and Merge cannot be undone.

Every arrow into `chat.messages` and `agent.log` is also stored in the database by the store. A message that the
agents repeat after a crash has the same `message_id` (derived from the message it answers), so the store keeps one row.
Without an API key (`LLM_API_KEY_FILE` empty) the concierge answers with an `error` message that says so.

## Reliability and consistency rules

| Rule | Where | How |
|---|---|---|
| Only the store touches the database (G12) | `internal/store`, compose networks | `web` has no DB credentials and no route to `dbnet` |
| Queries are never SQL | `internal/bus/messages.go`, `store/query.go` | A query has a `kind` and typed `params`; the store compiles it to SQL with bound parameters |
| At-least-once delivery, idempotent effect | `store.runCommand` | `processed_message (message_id, consumer)` is inserted in the same transaction as the change; a redelivery is a no-op answered with `duplicate: true` |
| No lost events | `store/outbox.go` | Events are written to the `outbox` table in the same transaction as the change and published by a relay; a crash can duplicate an event but never lose one |
| Ordered events | `RelayOnce` | Rows are sent in `id` order; on a publish failure the batch stops so later rows wait |
| Multiple store instances | `RelayOnce` | `FOR UPDATE SKIP LOCKED` lets a second instance take other rows |
| Idempotent agent replies | `bus.DeriveUUID`, `agents` | An agent derives the id of its reply, of the job and of the candidate message from the message it answers; after a crash the same ids are sent again and the store keeps one row |
| Offsets committed after handling | `bus.Consumer.Run` | Auto-commit is off; offsets are committed only for records whose handler returned |
| Retry without blocking | `store.Service.Run` | Every retry tier is read by its own consumer group, so a sleeping tier never holds back the main topic |
| Deterministic failures are answered, not retried | `store.classify` | SQLSTATE `23505` becomes `conflict`; other `23xxx`/`22xxx` become `invalid`; other errors are retried |
| Message size | `store/query.go` | A reply page is cut at 900 KB; `next` carries the offset of the following page |
| Web stays up when the store is down | `remote.cache` | A failed fetch returns the last good value; `web` serves pages even when Kafka is unreachable |
| Pruning | `store.RunPrune` | Hourly delete of `processed_message` and sent `outbox` rows older than `PROCESSED_RETENTION` (default 168 h) |

## Security posture

* `web`, `store`, `agents` and `command-center` run as `nonroot` in distroless images, read-only root filesystem, all capabilities dropped,
  `no-new-privileges`.
* The store password is a mounted secret file (`DB_PASSWORD_FILE`), merged into `DB_URL` at start-up; it never
  appears in the environment.
* Database roles: `store_rw` has DML but no DDL; `companion_ro` has `SELECT` only, read-only sessions, a 30 s
  statement timeout and 5 connections.
* Published ports are bound to `127.0.0.1` only. Kafka itself is not published unless the debug override is used.
* `web` sends `Content-Security-Policy: default-src 'self'` and related headers (see [Web application](web.md#security-headers)). `command-center` sends a CSP that also allows inline scripts and styles (see [Command Centre](command-center.md#security-headers)).
* The Gemini API key is a mounted secret file (`LLM_API_KEY_FILE`) that only `agents` sees. It is sent in the `x-goog-api-key` header and never appears in a URL, an error text, a Kafka message or a log line. The text of a person goes only into the message part of a model call, never into the system prompt. Conversations leave the machine for the provider when the agents answer.
* Kafka traffic is `PLAINTEXT` inside the internal network; there is no authentication on the bus yet.
