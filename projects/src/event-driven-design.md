title: Event-driven design
group: general
order: 30
summary: Why Kafka is the only integration path, the topic catalogue (as created by kafka/create-topics.sh), the message envelope, the three communication patterns, and the reliability rules.
---
## Why Kafka only {#why}

Decision G12 / P1: **Kafka is the only integration path between containers.** The web container and the agents have no database connection and never call each other. Consequences:

- Each container can stop and restart on its own. The log keeps its position (consumer offsets) and the commands it missed.
- The browser reaches the agents only through web and Kafka (a job message plus a Server-Sent Events stream).
- A bug in a page cannot reach the data except through the store's validated commands and queries.
- The price is that every read costs a Kafka round trip, so web caches rendered maps and the target latency is checked early (see [quality](quality-roadmap#performance)).

> **Implementation status.** Kafka, the topics and the Kafka UI are built and deployed. The bus code is `internal/bus` (envelope, producer, consumer with retry and dead letter escalation, request/reply). store consumes `store.commands` and `query.requests` and publishes through the outbox ([store](store)). web uses the bus when `KAFKA_BROKERS` is set: it sends queries and commands, and listens to `cohort.published` to clear its caches (`dictionary.changed` clears the entity and location lists since 0.5; categories expire after 60 s) ([web](web#backend)). Since 0.5 the delete commands and the manual `edited_by` on upserts exist, web also listens to `dictionary.changed`, and the events carry the change `deleted` ([APIs](apis#bus-api)). Since 0.6 the **agents container is built** ([agents](agents)): concierge, researcher and resolver consume `chat.messages`, `jobs.manual` and `cohort.candidates`, call the Gemini API, and write through `store.commands`; the dialog and the agents' log travel on `chat.messages` and `agent.log` and the store keeps both in the database ([conversation log](agents#conversation-log)). Not built: the fetch pipeline stages, job projections, lookup requests (the resolver uses the ordinary `query.requests` and `store.commands`).

## Topic catalogue {#topics}

Names are lower-case and dot-separated. Every topic has 6 partitions and replication factor 1 (single broker). Messages are JSON with the envelope below and stay under 1 MB; large content travels by reference. The list is created by [`kafka/create-topics.sh`](kafka#topics-script), which is idempotent. It creates **44 topics**.

### Commands {#topics-commands}

A command means "do this". One logical consumer group.

| Topic | From | To | Purpose |
|---|---|---|---|
| `jobs.manual` | web | agents | Manual research requests from the Agent Console. High priority. |
| `jobs.scheduled` | agents | agents | Planned and recurring research. Low priority: consumed only while `jobs.manual` has no lag. |
| `job.control` | web | agents | Pause, resume, cancel. Key = job_id. Read between steps (cooperative). |
| `store.commands` | web, agents | store | Writes: upsert entity, upsert location, upsert cohort, review decision (approve, reject, merge), save raw document, category edits. |
| `doc.fetched` | agents | agents | Pipeline stage: a fetched, cleaned document section ready for extraction. |
| `cohort.candidates` | agents | agents | Pipeline stage: extracted but unresolved candidates. Since 0.6 the researcher publishes one message per research job, with the proposals **by name, never ids** (`cohort.candidates.v1`), key = job_id; the resolver consumes it. |

### Events {#topics-events}

An event means "this happened". Produced once by the owner of the fact, consumed by any number of subscribers.

| Topic | From | To | Purpose |
|---|---|---|---|
| `job.events` | agents | store, web | Progress, warnings, stage changes, result summaries. Key = job_id. The store keeps them in `job_event`; web streams them to the browser. |
| `cohort.published` | store | web, agents | A cohort was created, changed or its review status changed. Key = cohort id. |
| `dictionary.changed` | store | web, agents | An entity or location row was created, merged or renamed. **Compacted**, key = dictionary id. |
| `agent.heartbeat` | agents | store, web | Liveness of each worker. The console shows "no agent online" when it is stale. |
| `chat.messages` | web, agents | store, agents | v0.6. The dialog between people and agents, the hand-offs between agents and every LLM call (`chat.message.v1`). Key = conversation id. The store keeps each message in `conversation_message`; the concierge reads the user messages. |
| `agent.log` | agents | store | v0.6. Operational log lines of the agents (`agent.log.v1`). Key = agent name. The store keeps them in `agent_log`. |

### Request / reply {#topics-reqrep}

Short-lived topics (retention 1 day).

| Topic | From | To | Purpose |
|---|---|---|---|
| `query.requests` | web | store | Map, facet, list and trace queries (the AST, never SQL). |
| `query.replies` | store | web | Answers, correlated by id, paged. Also carries `command.result.v1`, the answer to a command that set `reply_to`. |
| `lookup.requests` | agents | store | Dictionary and authority lookups for the Resolver. |
| `lookup.replies` | store | agents | Answers to the above. |

### Failure handling {#topics-failure}

For each of the seven consumed pipeline topics (`jobs.manual`, `jobs.scheduled`, `store.commands`, `doc.fetched`, `cohort.candidates`, and since 0.6 `chat.messages` and `agent.log`) there are three delayed-retry topics, `.retry.1m`, `.retry.10m`, `.retry.1h`, and a dead-letter topic `.dlq` (7 x 4 = 28 topics). Totals: 6 commands + 5 plain events + `dictionary.changed` + 4 request/reply + 28 failure topics = **44** (34 before 0.6). The retry tiers of `chat.messages` and `agent.log` are read by the store, which persists both; the concierge, which also reads `chat.messages`, reads only the main topic, so a database failure of the store never makes an agent answer twice. A message that fails three times moves through the retry topics and then to the dead-letter topic with the error attached. Dead letters can be inspected in [Kafka UI](kafka-ui). Built in `internal/bus`: the consumer sends a failed message to the next retry topic with an `error` header and after the last tier to the dead-letter topic; a message that is not a valid envelope goes straight to the dead-letter topic.

Reply flow (built): web sends a command with `reply_to = query.replies` and a fresh `correlation_id`; store applies it in one transaction and answers `command.result.v1` with the same `correlation_id`. A duplicate delivery is answered with `duplicate=true`. web waits at most 5 s ([web](web#backend)).

### Planned topics {#topics-planned}

Not created by `create-topics.sh` and not in the count of 44. They arrive with the containers that need them; names are provisional (Q24).

| Topic | From | To | Purpose |
|---|---|---|---|
| `settings.changed` | store | agents, web | Compacted. The current value of every runtime setting, keyed by setting key ([command-center](command-center#settings)). |
| `agent.control` | command-center | agents | Enable or disable an agent type, set concurrency, kill switch. Read between steps. |
| `observe.*` (if chosen) | agents | agents-companion | Only if the observation channel needs more than `agent.heartbeat` and `job.events` ([agents-companion](agents-companion#channel)). |

New message types on existing topics: `connection.upsert.v1` on `store.commands` and `connection.changed.v1` as a variant of `cohort.published` are built; connection review goes through `review.decide.v1` with target `connection` ([APIs](apis#bus-api)).

## Message envelope {#envelope}

All topics use one envelope. The type and version make evolution explicit; consumers ignore unknown fields; changes are additive only.

| Field | Meaning |
|---|---|
| message_id | uuid. Idempotency key. |
| correlation_id | Ties a reply to its request. |
| causation_id | The message that caused this one. |
| type | For example `job.requested.v1`. |
| schema_version | Integer. |
| created_at | Timestamp. |
| producer | Container and instance. |
| job_id | If the message belongs to a job. Also the usual partition key. |
| payload | The body. |

The schema of every message type is a Go struct in `internal/bus` with a JSON example in the repository.

## Communication patterns {#patterns}

| Pattern | How it works |
|---|---|
| Command | The producer does not wait for the effect. Delivered at least once; the consumer is idempotent. |
| Event | Produced once by the owner of the fact. The producer does not know the subscribers. |
| Request / reply | The caller publishes the request with a `correlation_id` and a reply topic. The store runs the work and publishes the reply with the same id. The caller keeps a map correlation_id to waiting handler and applies a timeout (5 s for pages, 10 s for agent lookups). |

### How the browser is connected to the agents {#browser-agents}

1. The browser submits an HTML form to web.
2. web publishes `job.requested` to `jobs.manual` and answers with a redirect to the job page.
3. An agent consumes the message, runs the job, and publishes progress to `job.events` and candidates onward.
4. The store records each event in its job projection. web consumes the same topic (its own consumer group) and pushes the events to the browser over Server-Sent Events. Without JavaScript the job page reloads itself and reads the projection through a query request.
5. Pause or cancel is a message on `job.control`, keyed by job_id.

## Large content and ordering {#large-content}

- Kafka messages are limited to 1 MB (`KAFKA_MESSAGE_MAX_BYTES`). A fetched page is cleaned and, if still large, split into sections of up to 200 KB sent as separate `doc.fetched` messages. Each carries `raw_document_id = sha256(cleaned text)`, so the id is known without asking the store.
- The store saves the text on a `raw_document.save` command; later messages refer only to the id.
- Query replies are paged (default 5000 map items per page, with page number and total).
- Order is guaranteed only inside a partition. Keys: job_id for job topics, normalised name for `cohort.candidates`, dictionary id for `dictionary.changed`, cohort id for `cohort.published`, normalised query hash for `query.requests`.

## Reliability {#reliability}

- Producers use idempotent mode and `acks=all`.
- Consumers commit offsets only after the work is durable.
- The store keeps `processed_message (message_id, consumer)`. Handling a command and recording its id happen in one database transaction, so a redelivered message has no second effect.
- The store publishes events through a **transactional outbox**: the change and the outbox row commit together; a relay publishes the rows and marks them sent. A crash can duplicate an event but never loses one.
- Delayed retries and dead letters as above.
- Graceful shutdown: an agent stops fetching, finishes or abandons the step and does not commit its offset, so the message is redelivered.
- The log can rebuild the projections if the database is rebuilt. Retention is 30 days by default (`KAFKA_LOG_RETENTION_HOURS=720`); dictionary topics are compacted. See [questions](quality-roadmap#questions) (Q16).

## Rules {#rules}

1. No container calls another directly. All traffic goes over the topics above.
2. Only `store` holds database credentials; the database network is internal ([db](db#access)).
3. Each container may produce and consume only the topics listed for it in its own document. When ACLs are enabled (Q14) they will enforce this table:

| Container | Produces | Consumes |
|---|---|---|
| web | `jobs.manual`, `job.control`, `store.commands`, `query.requests` | `job.events`, `query.replies`, `cohort.published`, `dictionary.changed`, `agent.heartbeat` |
| command-center (planned) | `store.commands`, `job.control`, `jobs.manual`, `agent.control` | `agent.heartbeat`, `job.events`, `settings.changed`, `*.dlq`, `query.replies` |
| agents | `jobs.scheduled`, `doc.fetched`, `cohort.candidates`, `job.events`, `agent.heartbeat`, `store.commands`, `lookup.requests` | `jobs.manual`, `jobs.scheduled`, `job.control`, `doc.fetched`, `cohort.candidates`, `lookup.replies`, `cohort.published`, `dictionary.changed` |
| store | `query.replies`, `lookup.replies`, `cohort.published`, `dictionary.changed` (through the outbox) | `store.commands`, `query.requests`, `lookup.requests`, `job.events`, `agent.heartbeat`, `jobs.manual`, `jobs.scheduled` |
| topics (job) | creates all topics | none |
| kafka-companion | none | reads any topic for display |
| agents-companion (planned) | none | `agent.heartbeat`, `job.events`, consumer-group metadata, `*.dlq` |
| db-companion (built) | none | none (reads the database, read-only; not on `busnet`) |

## Pipeline flow {#pipeline-flow}

How a manual research request travels, end to end (target design):

```
browser --form--> web --jobs.manual--> agents (seed, discover, fetch)
                                         |-- store.commands: raw_document.save --> store
                                         |-- doc.fetched --> agents (extract, LLM)
                                         |-- cohort.candidates --> agents (resolve, geocode, validate, dedupe)
                                         |       '-- lookup.requests / lookup.replies <--> store
                                         '-- store.commands: upsert entity / location / cohort --> store
every stage ----job.events----> store (projection) and web (SSE to the browser)
store ----cohort.published / dictionary.changed (outbox)----> web, agents
```
