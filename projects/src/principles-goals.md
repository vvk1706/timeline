title: Principles, goals and decisions
group: general
order: 10
summary: Why Chronomap exists, what it must do, the rules every container obeys, and the register of all decisions taken so far (D1-D26).
---
## Vision {#vision}

Show the history of humankind on one world map. The user moves a time gauge to a point in time and the map immediately shows "the picture of that period": who (or what) was doing what, and where on Earth. The user can then narrow the picture to exactly the people, countries, places, categories and periods of interest, and can ask software agents to research more, live, from the same browser window.

## Goals {#goals}

1. **G1.** One map of the Earth is the main and only canvas.
2. **G2.** Time is navigated through a time gauge. The target gauge steps one decade at a time from 3000 BCE to now and uses wider steps (100 / 1,000 / 10,000 years) in prehistory (see [time buckets](data-model#time-buckets)).
3. **G3.** Information can be obtained from internet with help of AI agents as well as created/edited/deleted manually.
4. **G4.** Every fact is normalised into the shape ENTITY / FIGURE, then WHAT HAPPENED, then WHERE, then WHEN, and stored in a database. This record is called a **cohort** ([data model](data-model#cohort)).
5. **G5.** Every fact keeps its source, so the user can verify it.
6. **G6.** Separate containers: web, agents, store, kafka, db, plus helpers, the operator companions and the command-center (see [building blocks](building-blocks#catalogue)).
7. **G7.** Go is the main language, pages are server-rendered HTML, JavaScript is kept small and optional ([web UI rules](web-ui#rules)).
8. **G8.** Two key dictionaries, one for entities (persons, countries, organisations, ...) and one for locations (places with their historical names). All cohorts point into them, so one person or place is one row everywhere.
9. **G9.** Each cohort stores the precise year and, if known, month, day and a real date, in addition to the time bucket used by the gauge.
10. **G10.** The browser is connected to the agents: the user can run requests manually, watch progress live and approve results (the Agent Console, see [web UI](web-ui#agent-console)).
11. **G11.** Interactive query: the user can narrow the view to specific sets of cohort attributes, and the gauge, map and lists all follow that selection ([query panel](web-ui#query-panel)).
12. **G12.** Kafka is the only integration path. Only the store container talks to the database; web and agents never do ([event-driven design](event-driven-design#why)).
13. **G13.** (0.4) The same images run on two targets, Docker Compose and Kubernetes ([deployment](building-blocks#deployment)).
14. **G14.** (0.4+) Cohorts are connected to each other (cause, influence, parallel, ...) by connections with a category, a description and an effect, so the map can tell the story between events ([connections](data-model#connections)).
15. **G15.** (0.4+) The operator can see inside every stateful part through read-only companions and can steer the system from one command-center ([command-center](command-center)).

## Non-goals (v1) {#non-goals}

- No user accounts, comments or social features. There is one local user (D11); manual edits carry that user's configured id (D27).
- No 3D globe and no native mobile app.
- No attempt to be a complete encyclopaedia; coverage grows over time.

## Architecture principles {#principles}

These rules apply to every container. A change that breaks one of them needs a new decision in the register below.

| Rule | Statement | Detail |
|---|---|---|
| P1 | Kafka is the only integration path between containers. No container calls another directly. | [event-driven design](event-driven-design#rules) |
| P2 | Only `store` holds database credentials. The database network is internal. | [store](store#boundary), [db](db#access) |
| P3 | Cohorts reference dictionary rows by id and never carry free-text names. | [data model](data-model#dictionaries) |
| P4 | Every fact keeps its source, licence and retrieval time. | [data model](data-model#sources) |
| P5 | HTML first. Every feature works without JavaScript; scripts only enhance. | [web UI rules](web-ui#rules) |
| P6 | One local user, everything on localhost, no login in v1 (D11). | [web security](web#security) |
| P7 | Configuration, not code, for LLM provider, budgets and schedules (D9). | [agents](agents#llm) |
| P8 | One Dockerfile per binary, one image per container, the same image on Docker and Kubernetes (D13, D15). | [building blocks](building-blocks#images) |
| P9 | At-least-once delivery with idempotent consumers; state can be rebuilt from the log. | [reliability](event-driven-design#reliability) |
| P10 | Build against a seam. The web container runs on an in-memory mock until the bus exists (D16). | [web backend seam](web#backend) |
| P11 | Least privilege at run time: non-root user, read-only root file system, all capabilities dropped, internal networks. | [building blocks](building-blocks#hardening) |
| P12 | Observe and control are separate. Companions only observe (read-only by construction); only the command-center controls (D23, D24). | [command-center](command-center), [db-companion](db-companion#readonly), [agents-companion](agents-companion#readonly) |
| P13 | Description text is never cut by the system. Limits protect transport, not data (D22). | [data model](data-model#descriptions) |

## Scope {#scope}

### Time range {#scope-time}

The v1 range is about 300,000 BCE to the current year (D10). Prehistory is part of v1 on a coarser scale. Years are signed integers: 1 BCE is -1, 44 BCE is -44, and there is no year 0. Earlier years are rejected by the validator. The rules for time buckets and dates are in the [data model](data-model#time).

### Geography {#scope-geo}

The whole Earth, WGS84 positions (lon/lat). Points, lines and polygons live in the location dictionary. The base map is Natural Earth 110m countries, embedded in the web binary and drawn in the Equal Earth projection.

### Subjects {#scope-subjects}

Persons, countries and empires, dynasties, organisations, peoples and cultures (entity dictionary). Cities, sites, regions, seas (location dictionary). Wars and battles, discoveries and inventions, works (books, monuments), natural events and disasters, migrations and trade routes (cohorts).

## Register of decisions {#decisions}

Every decision has a short id. "Where" points to the document that holds the details.

| Id | Decision | Where |
|---|---|---|
| D1-D6 | Dictionary rules: cohorts hold ids only, provenance and status on every row, alias lookup before creation, admin merge with redirects, names valid for the cohort date, dictionaries feed the facets. | [data model](data-model#dictionary-rules) |
| D7 | Dictionaries can grow or decrease by agents or user. User can edit dictionaries (create/edit/delete). | [data model](data-model#dictionary-rules), [agents](agents#resolver) |
| D8 | Historical countries are separate entity rows linked by `successor_of` / `part_of`. | [data model](data-model#dictionary-rules) |
| D9 | LLM provider, model and budget are configuration. The control UI is the command-center container (D24). | [agents](agents#llm), [command-center](command-center#settings) |
| D10 | Prehistory is in v1; the gauge uses time buckets of 10 / 100 / 1,000 / 10,000 years. | [data model](data-model#time-buckets) |
| D11 | One user, all containers local, no login, services on localhost only. | [web](web#security) |
| D12 | Categories are an editable table. The fixed list is only the starter set. | [data model](data-model#categories) |
| D13 | (0.4) One Dockerfile per binary, kept next to its code (`cmd/web/Dockerfile`, `kafka/Dockerfile`, ...). The build context is the repository root for Go binaries. | [building blocks](building-blocks#images) |
| D14 | (0.4) Kafka and Kafka UI are our own thin images (`timeline-kafka`, `timeline-kafka-companion`) built on the upstream ones. Shared settings are baked in; only per-deployment values stay in compose and Kubernetes. The topics job reuses the broker image. | [kafka](kafka#image), [kafka-ui](kafka-ui#image) |
| D15 | (0.4) Kubernetes is a second first-class target: kustomize manifests in `deployments/k8s`, namespace `timeline`, a NetworkPolicy that mirrors the internal bus network, NodePorts 31081 and 31086, images built locally and loaded into the cluster. | [building blocks](building-blocks#k8s) |
| D16 | (0.4) The web container is built first, against a `Backend` seam implemented by an in-memory mock (`internal/mock`). Kafka request/reply replaces the mock without touching the handlers. | [web](web#backend) |
| D17 | (0.4) The JavaScript rule is relaxed from "one file of at most 3 KB" to "a few small plain scripts, no framework, no build step, loaded from our own origin". Every page still works with scripts off. Budgets per script are in the web UI document. | [web UI](web-ui#rules) |
| D18 | (0.4) The time gauge ships first as a two-thumb range slider that edits the from/to years. The bucket ruler of the original design stays as the target. | [web UI](web-ui#gauge) |
| D19 | (0.4) The query panel ships first with a stage-1 vocabulary (categories, entities and locations by name, years, text) and live in-place updates. The full vocabulary is the target. | [web UI](web-ui#query-panel), [APIs](apis#query-params) |
| D20 | (0.4) Host ports: web 8086, Kafka UI 8081, Kafka debug 9094 (loopback only), Kubernetes NodePorts 31086 and 31081. Port 8080 stays free because other tools use it. | [building blocks](building-blocks#ports) |
| D21 | (0.4) The specification is a set of linked documents built from one source. Every document exists as `.txt` and `.html`. | [hub](specifications#how-to-read) |
| D22 | (0.4+) **No limits on description fields.** The cohort summary, dictionary and category descriptions, connection description and effect, quotes and notes are unbounded text. The earlier 200-character limit is removed. Bus size (1 MB) and request body limits remain as transport safeguards. | [data model](data-model#descriptions) |
| D23 | (0.4+) **Companions are read-only.** Two new operator containers, `db-companion` and `agents-companion`, join the Kafka UI. Each can read and cannot change the thing it shows, enforced by role, network and rights, not by convention. Technology is decided later. | [db-companion](db-companion#readonly), [agents-companion](agents-companion#readonly) |
| D24 | (0.4+) **A command-center container** is the control plane: agent control, settings, budgets, job oversight, dead letters, data administration, audit. It replaces the "Command Center page" idea of D9 stage 2 and is the only container that issues control commands. Packaging and technology are decided later. | [command-center](command-center) |
| D25 | (0.4+) **Connections** link two cohorts one-way or two-way, with a category from an editable list, a free description and an effect. They are data, not part of the cohort. Shape fixed, vocabularies and technology open. | [data model](data-model#connections) |
| D26 | (0.4+) **A connection builder agent** proposes candidate connections from stored cohorts; a person reviews them; nothing is published automatically. | [agents](agents#connections) |
| D27 | (0.5) **Manual edits are tagged with a user id.** A person can create, change and delete cohorts, entities, locations and connections in the Edit tab. Every row changed by hand carries `edited_by` (the user id) and `edited_at` (the time). The user id is a configured value (`EDITOR_ID`, default `local-editor`) because D11 means there is no login; it is a label, not proof of identity. A manual create never merges into an existing row, and a delete is refused while something still points at the row. | [data model](data-model#manual-edit), [store](store#manual-edit), [web UI](web-ui#edit-tab) |
| D28 | (0.6) **Every agent conversation is kept.** Messages between people and agents, hand-offs between agents and every language-model call (model, tokens, time) travel on the topic `chat.messages` and operational log lines on `agent.log`. The store, which alone owns the database, persists both in `conversation_message` and `agent_log`. The topics are the log, the tables are its queryable copy. The text of a conversation is never sent to the LLM as instruction; the API key is never in a message or a log line. | [agents](agents#conversation-log), [data model](data-model#conversations) |
| D29 | (0.6) **Agents are three small roles, and the model is Gemini by configuration.** concierge (the person's contact), researcher (proposes facts by name) and resolver (names to ids, proposals to the store); one container, one consumer group each. The LLM is reached through one Go interface with a Gemini implementation; the model name, the key file and the daily token budget are configuration (D9). A proposal from an agent always waits for review (needs_review) unless the job asked for automatic publishing. | [agents](agents#roster), [LLM configuration](agents#llm) |
| D30 | (0.7) **A person can complete a dialog; completed dialogs are kept and reviewable, and a candidate can be deleted for good.** "Complete dialog" on the Agents tab marks the conversation as completed in the database (nothing is copied or removed: the messages already are in `conversation_message`) and the browser starts a new, empty conversation. The Command Centre lists the completed dialogs. "Delete" on a candidate is the existing `cohort.delete` of D27, with its connections: the row is removed from the database, unlike Reject, which keeps it with status `rejected`. | [web UI](web-ui#agent-console), [store](store#conversations), [command-center](command-center) |

## Glossary {#glossary}

| Term | Meaning |
|---|---|
| Cohort | One atomic, source-backed statement: entity, what happened, where, when. |
| Connection | A link between two cohorts, one-way or two-way, with a connection category, a description and an effect. |
| Connection category | An entry of the editable list that types a connection: cause, influence, parallel, ... (examples, not decided). |
| Effect | What one cohort did to another along a connection, in free text. |
| Companion | A read-only operator container that shows the inside of a stateful part: Kafka UI, db-companion, agents-companion. |
| Command-center | The control-plane container that commands agents, settings, jobs and dead letters. |
| Connection builder | The agent type that proposes candidate connections for review. |
| Candidate | A cohort proposed by an agent that waits for review. Shown dashed on the map. |
| Entity | A person, state, organisation, people, work ... from the entity dictionary. |
| Location | A place or area from the location dictionary. |
| Time bucket ("decade") | The step of the gauge. 10 years from 3000 BCE, wider before. |
| Job | A request for the agents to research something. Manual (from the console) or scheduled. |
| Command | A message that asks a container to do something. Delivered at least once. |
| Event | A message that states a fact that happened. Many consumers. |
| Projection | A table or view that the store keeps up to date by consuming events. |
| Outbox | A table in the database that holds events until the relay has published them. |
| Bus | The Kafka cluster and the `internal/bus` code that wraps it. |
