title: Container: command-center
group: container
order: 15
status: built Stage 1 built with 4 tabs (Data, Events, Agents, Controls).
summary: The control plane of the system. One container from which the operator commands and controls agents, settings, jobs and dead letters. It is the only place that issues control commands; the companions only observe.
---
## Role {#role}

The command-center does the **command and control** functions that no other container may do (D24):

- start, stop, pause and configure the agents (types, concurrency, schedules, budgets, kill switch);
- edit the runtime settings, first of all the LLM configuration (D9, stage 2);
- oversee every job, not only the user's own: pause, resume, cancel, retry;
- handle dead letters: inspect, replay, discard;
- issue the administrative data commands that are not part of research (merge, archive, category and connection-category edits, re-run after a prompt change).

It is a **control plane**. It holds no data of its own, reads and writes only through Kafka messages ([event-driven design](event-driven-design#rules)) and has no database credentials (P2). Observation (what is happening) belongs to the companions ([Kafka UI](kafka-ui), [db-companion](db-companion), [agents-companion](agents-companion)); the command-center is where the operator then **acts**.

> **Implementation status.** Stage 1 implemented with four tabs:
> - **Data tab**: Presents all data from the database (entities dictionary, locations dictionary, cohorts, connections, and since 0.7 the snapshots of the Map filters) in scrollable tables (7 lines tall), with full record cards on click.
> - **Events tab**: Streams and lists all events in Kafka with timestamps, producer, topic, and message types, with full payload event cards on click.
> - **Agents tab**: (0.7, built) from top to bottom: one **indicator per agent** (concierge, researcher, resolver) with its name, its health and the tokens it consumed; the **Dialogs** table: every dialog that a person completed on the Agents tab of web, newest first (completed, started, by, messages, first message, id), where a click on a row opens the whole dialog under the table, message by message with sender, kind, model and tokens; and three tables that show the database tables as they are: **Conversations** (`conversation`), **Conversations messages** (`conversation_message`) and **Agents Logs** (`agent_log`), each the newest 200 rows with every column (long text is cut at 500 characters; the full text is in the cell tooltip). Health is *Online* when the agent's container has sent an `agent.heartbeat` within the last 90 s (the agents beat every 30 s), else *Offline*; the Command Centre keeps the last heartbeat in memory, so after its own restart an agent is Offline until its next beat. Tokens are the sum of prompt and completion tokens of the stored model calls (`llm_call` rows) of the agent, all time and since 00:00 UTC. Read through the store queries `dialogs`, `conversation`, `conversations`, `conversation_messages`, `agent_logs` and `agent_usage`; the Command Centre writes nothing. The mock panel of Stage 1 (pause, restart, kill switch) is gone from this tab.
> - **Controls tab**: (0.7) the control **Edit Enabled** is built: it switches editing in web on and off (see [settings flow](command-center#settings)). Settings, dead letter queues, budgets and data administration are still mocks.
> - **Communication**: The container interacts with other containers over Kafka only, without any database credentials.

## Why a separate container {#why}

| Question | Answer |
|---|---|
| Why not the Agents tab of web? | The Agent Console (web) is for research: ask for information, watch progress, review results. It creates jobs of fixed, validated types. Control functions change how the whole system behaves and can stop it. They need their own page set, their own stricter access rule and an audit trail. |
| Why not inside store? | The store is a data service with no UI and no knowledge of agents. Control needs a UI and a producer to agent topics. |
| Why not inside the companions? | Companions are read-only by design (D23). Mixing a control path into them would remove the guarantee that makes them safe to open. |

Whether this is one container, a second port of web, or a module of another container is the open packaging question (Q24). The recommended option, used in this document, is **its own container**.

## Functions {#functions}

| Area | Functions | Effect is carried by |
|---|---|---|
| Agents | List instances and their state; enable or disable an agent type (Seeder, Discovery, Fetcher, Extractor, Resolver, Geocoder, Validator, Deduplicator, Connection builder); set concurrency; pause or resume all; **kill switch** | `agent.control` command, `setting.set` command (planned) |
| Schedules | Scheduler on or off; backfill order; refresh age; coverage balancing on or off | settings |
| Budgets | Tokens per day, per job, requests per host per minute, allowed domains, concurrent manual jobs | settings |
| LLM | Provider kind, base URL, model, temperature, tokens per call, prompt version; **the key is a reference, never shown or stored in the database** | settings |
| Jobs | List all jobs with filters; pause, resume, cancel; retry a failed or dead job; set priority class | `job.control`, `jobs.*` |
| Dead letters | Browse `*.dlq` topics through the bus, show the error, replay one message or all, discard | commands that move messages between topics |
| Data administration | Merge dictionary rows, archive, edit categories and connection categories, mark rows disputed, re-run extraction or connection building after a prompt or model change | `store.commands` |
| Audit | Who did what and when, with the old and new value | written by the store |

## Settings flow {#settings}

1. The operator edits a value in the command-center.
2. It publishes `setting.set.v1` on `store.commands` ([APIs](apis#bus-api)).
3. The store validates it, writes the `setting` row ([data model](data-model#bookkeeping)) and the audit row, and puts `settings.changed` into the outbox.
4. Agents consume the compacted `settings.changed` topic and apply it without a restart. They confirm through `agent.heartbeat`, which carries the settings version each instance runs.

**Built (0.7): Edit Enabled.** The Controls tab shows the state of the setting `web.edit_enabled` (*Enabled* or *Disabled*; no row means enabled) and one button, *Disable editing* or *Enable editing*. The button posts to `POST /controls/edit`, which sends `setting.set.v1` with `key` `web.edit_enabled`, a JSON `true` or `false`, and `edited_by` `command-center`; the store upserts the `setting` row (any other key or value is refused as `invalid`). The Command Centre reads the state back with the store query `settings`. Web reads the same query (cached 3 s), so the switch works within seconds and **no `settings.changed` topic is needed yet**. While it is off, web shows no edit hooks, the edit window answers 403, and `POST /edit/...` and `POST /map/edit/...` answer 403 ([web UI](web-ui#map-edit)). If the store cannot be asked, the Command Centre shows *Enabled* and web keeps the last answer it had.

Rules: settings never contain secrets; a value has a type and a validator; a change that cannot be applied (for example an unreachable LLM endpoint) is reported by the agent and shown in the command-center; there is always a documented default.

## Safety {#safety}

- It is the most powerful interface of the system. D11 (one local user, loopback only) still holds, but the rule is stricter than for web: **a login is required before any non-local use**, and ACLs and TLS on the bus come with it (Q14).
- Every command is recorded in an audit log with the operator, time, target, old value and new value.
- Destructive commands (discard dead letters, kill switch, merge) need a confirmation step. Plain HTML forms, a CSRF token, no script required.
- It can only send the fixed command types it knows. It cannot run SQL, read the database or call the internet.
- The kill switch is delivered on a dedicated topic that agents read between steps, and separately by the heartbeat settings version, so one lost message does not leave an agent running.

## Pages and routes {#routes}

Server-rendered HTML like [web](web), same security headers ([APIs](apis#headers)).

| Path | Content |
|---|---|
| `GET /` | Redirects to `/data`. |
| `GET /data` | Data tab: Dictionaries (entities, locations), Cohorts, Connections and (0.7) Snapshots in scrollable tables (7 visible rows) with record full cards on click. The Snapshots table lists id, name, description, the filters in words, who saved it and when; `?sel_type=snapshot&sel_id=` opens the card with the stored filter parameters. Read-only: snapshots are made and loaded on the Map tab of [web](web-ui#snapshots). |
| `GET /events` | Events tab: List of Kafka events with timestamp, producer, and topic, with full event card on click. |
| `GET /agents` | Agents tab (0.7): agent indicators (name, health, tokens), the table of completed dialogs, then the tables Conversations, Conversations messages and Agents Logs. `?sel=<conversation id>` opens one dialog; an id that is not a completed dialog shows no card. |
| `GET /controls` | Controls tab: the **Edit Enabled** switch (0.7) and mock system controls (settings, DLQ, rate limits, administration). `?notice=` and `?err=` show the result of the last change. |
| `POST /controls/edit` | Edit Enabled (0.7): `enabled=on` or `enabled=off`; `Origin` must match the host; redirects `303` to `/controls?notice=...`. |
| `GET /healthz` | Health check (`ok`). |

## Bus use (target) {#bus}

| Produces | `store.commands` (settings, data administration), `job.control`, `jobs.manual` (retries), `agent.control` (planned) |
|---|---|
| Consumes | `agent.heartbeat`, `job.events`, `settings.changed`, the `*.dlq` topics (read), `query.replies` (for lists) |

`agent.control` and `settings.changed` are **planned topics that do not exist yet** ([event-driven design](event-driven-design#topics-planned)). The 44 topics created today do not change until these are built.

## Deployment (proposed) {#deployment}

- Image `chronomap-command-center` (D13), same hardening as the other containers ([building blocks](building-blocks#hardening)).
- Networks: `busnet` and `uinet`; no `dbnet`, no `internet`.
- Host port 8087, loopback only (D20 pattern); Kubernetes NodePort 31087. Proposed, not reserved.
- Environment: `KAFKA_BROKERS`, `HTTP_ADDR`; no secrets.

## Open decisions {#open}

Technology and architecture are decided later. The questions are collected in [quality and roadmap](quality-roadmap#questions):

- Q24: packaging (own container, a port of web, or a module of store), language and UI technology, the authentication mechanism, the exact command set and audit schema.
- Q14: ACLs and TLS on the bus, needed before the command-center is used outside one machine.

## Roadmap {#roadmap}

Unscheduled milestone M7 ([roadmap](quality-roadmap#roadmap)): settings and agent control first (it replaces restart-on-change), then job oversight, dead letters and the audit log.
