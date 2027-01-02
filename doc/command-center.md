# Command Centre

The Command Centre (container `command-center`, source `cmd/command-center` and `internal/cc`) is the
operator console of Chronomap (v0.7). It shows what is in the database, what travels on Kafka, and how the agents
are doing, and controls whether editing is enabled in `web` (`Edit Enabled`).

It has **no database credentials**. It reads in two ways only:

* it listens to Kafka topics (group-less, from the end) and keeps what it saw in memory;
* it sends `query.run.v1` requests to the `store` and shows the replies.

## Tabs and routes

| Route | Tab | Content |
|---|---|---|
| `GET /` | | `303` to `/data` |
| `GET /data` (`sel_type`, `sel_id`) | Data | Five tables: Entities, Locations, Cohorts, Connections, Snapshots. A row opens a card below the table |
| `GET /events` (`sel`) | Events | Kafka Events Stream: the last 500 messages seen, newest first. A row opens an event card with the payload as indented JSON |
| `GET /agents` (`sel` = dialog id) | Agents | One indicator per agent, the Dialogs table (completed dialogs, a click opens the whole text), and the tables Conversations, Conversations messages and Agents Logs |
| `GET /controls` | Controls | **Edit Enabled** (v0.7, working): shows whether editing in web is *Enabled* or *Disabled* and one button to switch it. The rest is a Stage 1 **mock**: LLM provider settings, Dead Letter Queue, budget and rate limits, data administration (buttons disabled). `?notice=` and `?err=` show the result of the last change |
| `POST /controls/edit` | Controls | `enabled=on` or `enabled=off`; the `Origin` must match the host; sends `setting.set.v1` to the store and redirects `303` to `/controls` |
| `GET /healthz` | | `ok`, used by the health checks |
| `GET /static/...` | | CSS and scripts embedded in the binary |

## Data tab

Reads the queries `entities`, `locations`, `cohorts_all`, `connections` and `snapshots` (see
[Kafka messages](kafka-messages.md)). Results are cached for 30 s (snapshots for 5 s). `cohort.published` clears the cohort and
connection caches; `dictionary.changed` clears the entity, location and cohort caches. Connections are fetched with one
query per cohort.

The **Snapshots** table (v0.7) lists every snapshot saved on the Map tab of `web`, newest first: id, name, description,
filters and time. `sel_type=snapshot` opens a card with the full description and the filters.

## Events tab

The remote backend listens to ten topics: `cohort.published`, `dictionary.changed`, `job.events`,
`agent.heartbeat`, `store.commands`, `jobs.manual`, `jobs.scheduled`, `job.control`, `query.requests` and
`query.replies`. Each message becomes an `EventRecord` (id, topic, producer, type, timestamp, payload). Only the
newest 500 are kept; they are lost when the container restarts.

## Agents tab

| Part | Source |
|---|---|
| Agent indicators (concierge, researcher, resolver, connector) | Name, health (Online / Offline), time of the last heartbeat, tokens (all time and today) |
| Dialogs | Query `dialogs`: completed conversations that have messages, newest completion first. `?sel=<id>` opens the whole dialog (query `conversation`) |
| Conversations | Query `conversations`: every column of the `conversation` table |
| Conversations messages | Query `conversation_messages`: every column of `conversation_message` |
| Agents Logs | Query `agent_logs`: every column of `agent_log` |

**Health.** The backend records every `agent.heartbeat` in memory, one entry per container instance. An agent is
**Online** when an instance that runs it beat within the last 90 s (`heartbeatTTL`); the agents beat every 30 s.
After a restart of the Command Centre every agent is Offline until its next beat.

**Tokens.** A heartbeat carries one total for the whole container, so tokens per agent come from the store: query
`agent_usage` sums prompt and completion tokens of the `llm_call` rows of `conversation_message` per sender, over
all time and since 00:00 UTC. An agent that never called the model (the resolver today) shows 0.

**Tables.** The three database tables show the newest 200 rows with no paging or filter; long text is cut at 500
characters in the store and shown in full in the cell tooltip. They are not cached. The Dialogs table is not paged
either (the store limit is 5000).

## Backends

| Backend | When | Data |
|---|---|---|
| `RemoteBackend` | `KAFKA_BROKERS` is set | Kafka listener and queries to the store |
| `MockBackend` | `KAFKA_BROKERS` is empty | Sample data, one sample dialog |

Every query has a 5 s timeout. A failed fetch returns the last good value.

## Security headers

| Header | Value |
|---|---|
| `Content-Security-Policy` | `default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'` |
| `Cache-Control` | `no-store` |

Unlike [web](web.md#security-headers), the Command Centre allows inline scripts and styles. HTTP server timeouts are
5 s (header), 10 s (read), 20 s (write) and 60 s (idle); shutdown waits at most 5 s. The binary has a
`-healthcheck` flag for the container health check.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Listen address inside the container |
| `KAFKA_BROKERS` | empty | Comma separated brokers; empty selects the mock backend |

In Docker Compose the broker list comes from `CC_KAFKA_BROKERS` and the port `127.0.0.1:${COMMAND_CENTER_PORT:-8087}`
is published. See [Deployment and operations](deployment.md#command-center-v07).

## Limits

* Read-only except for one control: **Edit Enabled** (v0.7) writes the setting `web.edit_enabled` through the store (`setting.set.v1`). The other controls of the Controls tab are mocks; agent controls (`agent.control`), other settings and DLQ inspection and
  replay are planned.
* Tables show the newest 200 rows; there is no paging, search or filter.
* Events and heartbeats are kept in memory only.
