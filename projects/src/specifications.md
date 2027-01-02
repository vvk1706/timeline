title: Chronomap specification (hub)
group: hub
order: 0
status: partial Version 0.7 draft. Built: platform (Kafka, topics, Kafka UI, Kubernetes), web (Map and Agents tabs, with the Map edit window replacing the Edit tab), command-center (Data, Events, Agents, and Edit Enabled in Controls), store (commands, queries, outbox, conversations, settings), db (migrations 0001-0008), db-companion, the bus code, connection storage and map lines, manual create, edit and delete of all data entities and categories (D27), snapshots of the Map filters (save, load, list in the Command Centre), and the agents container (concierge, researcher, resolver, connector on the Gemini API), the dialog between people and agents, and the conversation and agent log in the database. Not built: the fetch pipeline stages, agents-companion, migrate job, full Controls in command-center.
summary: Entry point of the specification set. Chronomap is a server-rendered Earth map of human history: every statement is a source-backed cohort (entity, what happened, where, when) shown on a map with a time gauge and a query panel. Agents collect the data and propose connections between cohorts, Kafka carries everything, a store owns the database, companions let the operator look inside and one command-center steers.
---
## How to read this set {#how-to-read}

The specification is split into a **general part** and one document per **container**. Every document exists in two forms from one source: `.txt` (79 columns, for terminals and diffs) and `.html` (linked). Cross references are written once and become file links in both forms; the build fails if a link or an anchor is broken (D21).

1. Start with [principles, goals and decisions](principles-goals): why the system looks like this.
2. Read [building blocks](building-blocks) for the container map, networks, ports and deployment.
3. Read the document of the container you work on.
4. Use [data model](data-model), [event-driven design](event-driven-design) and [APIs](apis) as reference.

Status words: **built** (exists and is tested), **partial**, **planned** (specified only). Statements about the target design are marked "target" or "planned"; everything else describes what exists in the repository.

## Documents {#documents}

### General part {#general}

| Document | Content | Status |
|---|---|---|
| [Principles, goals and decisions](principles-goals) | Vision, goals, principles P1-P13, scope, decisions D1-D27, glossary. | current |
| [Data model](data-model) | Dictionaries, cohort, description fields, connections, time, categories, sources, jobs, the SQL schema, what is built today. | schema built (0001-0008), manual editing built; fetch pipeline not |
| [Event-driven design](event-driven-design) | Why Kafka only, the 44 topics, the envelope, patterns, reliability, rules. | topics and bus code built; carries web, agents, cc and store traffic |
| [APIs](apis) | HTTP routes, query string, SSE, JSON API, bus API, headers. | routes and store/agents messages built |
| [Building blocks](building-blocks) | Containers, diagram, networks, ports, images, hardening, Compose, Kubernetes, build order. | current |
| [Quality, roadmap and risks](quality-roadmap) | Non-functional targets, tests, milestones, risks, open questions. | current |

### Containers {#containers}

| Document | Role | Status |
|---|---|---|
| [web](web) | Presentation server, backend seam (store over Kafka or mock), security, process. | **built** |
| [Web UI](web-ui) | Pages (Map with edit window, Agents), map, query panel, time gauge, scripts, HTML rules. | **built** (stage 1) |
| [command-center](command-center) | Control plane: Data, Events, Agents, Controls (Edit Enabled built; rest mock). | **partial** (stage 1) |
| [agents](agents) | Agents (concierge, researcher, resolver, interim connector; Gemini API), conversation and agent log, research pipeline, publishing policy, LLM configuration, Agent Console behaviour. | **partial** (no fetching or scheduler; connector is interim and to be redesigned) |
| [agents-companion](agents-companion) | Read-only view of the agents. | planned (D23) |
| [store](store) | Command handlers, projections, query executor, outbox. | **partial** (no projections, lookups or AST compiler) |
| [kafka](kafka) | Broker image, listeners, per-deployment settings, topic script, build. | **built** |
| [kafka-companion](kafka-ui) | Kafka UI image and deployment. | **built** |
| [db](db) | PostgreSQL and PostGIS, access rules, backup. | **built** (no backup) |
| [db-companion](db-companion) | Read-only view of the database. | **built** (pgAdmin 4) |
| [topics](topics) | One-shot job that creates the topics. | **built** |
| [migrate](migrate) | One-shot job that creates the schema. | planned (init scripts do it today) |

## Changes in 0.7 {#changes-07}

Version 0.7 refines the Agents tab, replaces the Edit tab with the Map edit window, adds the Edit Enabled switch and dialog review to the Command Centre, draws connections on the map, and introduces an interim connection builder (`connector`).

- **Candidate buttons.** Each candidate has **Accept**, **Reject** and **Delete**. Delete removes the cohort, its links and its connections from the database for good (the existing `cohort.delete` command); Reject still keeps the row ([web UI](web-ui#agent-console)).
- **The dialog always shows its last record**, without a script (CSS only).
- **Complete dialog.** A button that completes the conversation and starts a new one. The messages were already stored, so the only new data is two columns on `conversation` (migration `0004_dialog_complete.sql`, [db](db#migration-0004)); new command `conversation.complete.v1` and query kind `dialogs` ([APIs](apis#bus-api)).
- **Command Centre, Agents tab:** a Dialogs table with every completed dialog and its full text ([command-center](command-center#routes)).
- **Agents answer in the language of the person, with full descriptions.** The concierge passes the person's own message on in the `research_topic` job (`message`); the researcher writes title, summary and display date in its language. Every summary has at least 120 words (what happened, then background, course of events, significance); a proposal with fewer than 100 words is dropped ([agents](agents#roster)).
- **A proposal that repeats a cohort already in the database is a candidate of its own, marked "already existed".** Until now the store merged it silently into the existing cohort, so the person saw no new candidate. Now the existing cohort is left alone and the candidate carries a link to it (`duplicate_of`, migration `0005_duplicate_candidates.sql`, [db](db#migration-0005)). Its choices are **Replace** (the cohort gets the candidate's text, dates and links), **Reject** and **Delete** (the Merge button was removed later in 0.7; the store still accepts the `merge` decision); **Accept** and "Approve all" skip it. Command `review.decide` gained the decisions `replace` and `merge`, `cohort.upsert` answers `duplicate_of` ([store](store#commands), [web UI](web-ui#agent-console)).
- **Edit Enabled.** The Controls tab of the Command Centre got its first working control, a switch that allows or forbids editing in web. The command `setting.set.v1` writes the setting `web.edit_enabled` to the `setting` table; web reads it with the new query kind `settings` and refuses edits while it is off ([command-center](command-center#settings), [web UI](web-ui#map-edit), [APIs](apis#bus-api)).
- **Map edit window and removal of the Edit tab.** On the Map tab, double-clicking any row of the five lists (categories, entities, locations, cohorts, connections) opens a pop-up edit window (`/map/edit`). The separate `/edit` tab and its routes were removed ([web UI](web-ui#map-edit), [APIs](apis#web-routes)).
- **Connections on the map and interim connection review (work in progress).** Published connections are drawn as curved coloured lines on the Map tab with Hide/Show controls and legend entries. On the Agents tab, the `connector` agent (`build_connections` job) proposes connection candidates that are shown with cohort candidates in the unified **Review results** list (with `Cohort` / `Connection` badges, unified `/agents/review`, and "Approve all" handling both), triggered via the concierge dialog ("find connections"). Migration `0006_connection_categories.sql` adds `response` and `following` categories, and `connection.category.new.v1` lets a person add categories. Note: the connections design is flagged as interim and will be re-thought ([agents](agents#connections)).
- **Snapshots of the Map filters.** A snapshot is the set of filters applied on the Map tab at one moment (categories, entities, locations, years, text search and the hidden connection lines). The **Snapshot** button opens a save window with a name (default: the time of the save, UTC) and an optional description; **Load Snapshot** opens a window that lists the saved snapshots, and **Load** restores the filters on the Map tab. The snapshots are rows of the new table `snapshot` (migration `0008_snapshots.sql`), written by the store with the command `snapshot.save.v1` and read with the query kind `snapshots`. The Data tab of the Command Centre lists every snapshot with a card ([web UI](web-ui#snapshots), [store](store#snapshots), [data model](data-model#snapshots), [db](db#migration-0008), [command-center](command-center), [APIs](apis#web-routes)). The unused table `saved_view` stays as it was.
- **Decision D30** ([principles](principles-goals#decisions)).

## Changes in 0.6 {#changes-06}

Version 0.6 builds the **agents container** and the **human to AI dialog**, and records every conversation. Everything below is built and tested; the notes say where it is specified.

- **A new container, `agents`** (`chronomap-agents:0.1`, `cmd/agents`): three agents, **concierge** (talks to the person, answers questions, hands research on), **researcher** (asks the model for dated, placed facts) and **resolver** (turns names into dictionary rows and proposes cohorts) ([agents](agents#roster)). They call the **Gemini API** over HTTPS ([LLM configuration](agents#llm)). The key is a mounted secret file; the container has no database and no inbound port, and joins a new network `internet` (outbound only).
- **The Agents tab is a real dialog.** The person's message goes to `chat.messages`; the concierge answers, or hands a `research_topic` job to the researcher; the researcher publishes `cohort.candidates`; the resolver stores the proposals as `needs_review` cohorts for the person to approve. The page shows each agent by name, the hand-offs and every model call with its tokens and time, and reloads itself while the agents work (no script, R1). One conversation per browser (cookie, D11: no login) ([web UI](web-ui#agent-console), [routes](apis#web-routes)).
- **Logging over Kafka, stored in the database.** Two new topics, `chat.messages` (the dialog, hand-offs and model calls) and `agent.log` (operational lines). The store consumes both and keeps them in the new tables `conversation`, `conversation_message` and `agent_log` ([data model](data-model#conversations), [store](store#conversations)). The topic list is now 44 ([event-driven design](event-driven-design#topics)).
- **Bus:** messages `chat.message.v1`, `agent.log.v1`, `cohort.candidates.v1`, a filled `agent.heartbeat.v1`, the query kind `conversation` ([APIs](apis#bus-api)).
- **Database:** migration `migrations/0003_conversations.sql` (idempotent). A new database gets it from the init scripts (`12-conversations.sql`); an existing one needs `make db-migrate` once ([db](db#migration-0003)).
- **Deployment:** the compose service `agents` with `read_only`, `cap_drop: ALL` and a health check by the binary; the Kubernetes Deployment `agents`; `make gemini-key KEY=...` (Compose) and `make gemini-secret KEY=...` (Kubernetes) store the key. Without a key the agents start and tell the person that the LLM is not configured ([building blocks](building-blocks#config)).
- **Decisions D28 and D29** ([principles](principles-goals#decisions)).

Not part of 0.6: fetching and extracting from web pages (the researcher uses what the model knows, and says so on every source it attaches), the scheduler, the connection builder, agents-companion, and `job.control` (pause and cancel).

## Changes in 0.5 {#changes-05}

Version 0.5 adds **human editing of the data** (goal G3, decision D7, now also D27). Everything below is built and tested; the notes say where it is specified.

- **A fourth tab, Edit**, with the same layout as Map: the map, the query panel and the results list, plus an editor under the map ([Edit tab](web-ui#edit-tab)). One page edits all four data entities: **cohort**, **entity**, **location** and **connection**. Each can be created, changed and deleted.
- **Delete checks the connections.** A cohort that still has connections is refused unless the person also confirms deleting them; an entity or a location that cohorts use, or a location that has child places or is the home of an entity, is refused. The page shows the counts before the person asks (`usage` query) and the store enforces the same rule ([store](store#manual-edit)).
- **Every manually changed row is tagged** with the id of the person and the time of the edit: `edited_by` and `edited_at` on `entity`, `location`, `cohort` and `connection`, written by the store in the same transaction. The tag is shown on the card, in the editor and in the lists, and carried in the change events ([data model](data-model#manual-edit)).
- **Rules that differ from agents:** a manual create never merges into an existing row but answers `conflict`; a cohort or connection a person creates is published at once (a connection is held back as `needs_review` while an end is not published); an update by id leaves the agent bookkeeping alone ([store](store#manual-edit)).
- **The user id** is a configured value (`EDITOR_ID`, default `local-editor`), not a login: D11 still holds ([decision D27](principles-goals#decisions), Q25).
- **Bus:** four delete commands, `edited_by` on the four upserts, five new query kinds (`cohorts_all`, `entities`, `locations`, `connection_categories`, `usage`) and the change `deleted` on the events ([APIs](apis#bus-api)).
- **Database:** migration `migrations/0002_manual_edit.sql` adds the two columns. A new database gets it from the init scripts; an existing one needs `make db-migrate` once ([db](db#migration-0002)).
- **Scripts:** unchanged in number (three) and within budget; `map.js` grew by one line (9.2 KB of 10 KB) so that the Edit tab opens a row with a normal page load.

Not part of 0.5: categories and connection categories are still edited by command only (the Edit tab has no category form), merging rows, undo and a history of edits (only the last edit is kept), and any login (Q25, Q14).

## Changes in 0.4 {#changes}

Version 0.3 was one file of 19 sections and three appendices. Version 0.4 is rebuilt around what was done in the first four days. Five further changes (D22 to D26) were added afterwards and are described in [the section below](specifications#changes-late); they are **specification only** and the technology and architecture of each is decided later.

### Structure {#changes-structure}

- One file became a constellation: six general documents and nine container documents. The old sections map as follows: 1-2 to principles; 3 and 6 to data model; 4 to event-driven design and building blocks; 5 and 14 to building blocks and the container documents; 7-8 to agents; 9-13 to web, web UI and APIs; 15-19 to quality and roadmap; Appendix A to the SQL schema in data model; Appendix B to building blocks; Appendix C to the repository layout.
- Documents are written once as Markdown-like sources in `projects/src` and generated by `projects/build.py`.

### Architecture decisions added {#changes-decisions}

| Id | Decision |
|---|---|
| D13 | One Dockerfile per binary, next to its code. |
| D14 | Thin images of our own for Kafka and Kafka UI; shared settings baked in, per-deployment values in the descriptors. |
| D15 | Kubernetes is a second first-class target next to Compose. |
| D16 | web is built first against a mock behind one `Backend` seam. |
| D17 | JavaScript rule relaxed to small plain scripts, each with a budget. |
| D18 | Time gauge stage 1 is a two-thumb range slider. |
| D19 | Query panel stage 1 with live in-place updates. |
| D20 | Host ports: web 8086, Kafka UI 8081, Kafka debug 9094. |
| D21 | The specification is a linked set built from one source. |

Also new: goal G13 and principles P1-P11 ([principles](principles-goals#principles)).

### Containers and platform {#changes-containers}

- New and built: `web` (image `chronomap-web:0.1`, 11 MB), `kafka-companion` (`timeline-kafka-companion:0.1`), the thin broker image `timeline-kafka:0.1`, the `topics` one-shot job, and the Kubernetes manifests with a NetworkPolicy. Built since: `db`, `db-companion` (`timeline-db-companion:0.1`) and `store` (`chronomap-store:0.1`). Networks `busnet`, `dbnet` and `uinet` exist; `internet` is planned.
- The topic list is now 34 topics: 6 commands, 3 events plus the compacted `dictionary.changed`, 4 request/reply, and 20 retry and dead-letter topics.
- `topics` is a container in its own right; later it becomes `store topics`. `migrate` is specified as `store migrate`.

### Product changes seen in the web container {#changes-web}

- Map tab and Agents tab, both server-rendered with an inline SVG map; zoom, pan, live in-place query, hover link between list and map.
- Time gauge as the first full-width row of the header; the Years box is the first block of the query form; the Agents tab filters the map by the same years.
- "Show me" is hidden when scripts run and stays as the fallback without them.
- A third query list, **Locations**, next to Categories and Entities: search, multi-select, counts, bulk links, URL parameters `loc` and `ls`, a chip, and Cyrillic search ([query panel](web-ui#query-panel), [query string](apis#query-params)). The Map page grew from 215 KB to 234 KB uncompressed.

### Open questions added {#changes-questions}

Q17 (keep the free-range gauge or build the bucket ruler first) and Q18 (keep the mock seed as a demo dataset, which conflicts with D7). Q4 is answered in practice by D17. Q19 to Q24 belong to the later changes below. The full list is in [quality and roadmap](quality-roadmap#questions).

### Later changes D22 to D26 {#changes-late}

Status at the time of writing: D22 is built (no limits in the store and the schema); D23 is half built (db-companion exists, agents-companion does not); D25 is partly built (tables, `connection.upsert`, review); D24 and D26 are specification only. The choice of technology, packaging and vocabulary of the unbuilt parts is deferred on purpose.

| Id | Change | Where |
|---|---|---|
| D22 | No limits on description fields. The 200-character limit on "what happened" is gone from the model, the extractor schema and the validator; the 500-character chat limit and 8 KB body limit stay as mock transport safeguards. | [data model](data-model#descriptions), [agents](agents#extractor) |
| D23 | Two new read-only operator containers beside the Kafka UI: db-companion (built, pgAdmin 4) and agents-companion (not built). | [db-companion](db-companion), [agents-companion](agents-companion) |
| D24 | A command-center container for command and control: agents, settings, budgets, jobs, dead letters, audit. It supersedes the "Command Center page" of D9. | [command-center](command-center) |
| D25 | Connections: a link between two cohorts, one-way or two-way, with a category from an editable list, a description of any length and an effect. New tables `connection`, `connection_category`, `connection_source`. | [data model](data-model#connections) |
| D26 | A connection builder agent that proposes candidate connections for review; it never publishes on its own. | [agents](agents#connections) |

Interfaces touched: new bus message types and planned topics (`settings.changed`, `agent.control`) in [event-driven design](event-driven-design#topics-planned) and [APIs](apis#bus-api); proposed host ports 8087, 8082 and 8083; new milestones M7 to M9 in [quality and roadmap](quality-roadmap#roadmap).

### Decided later {#decide-later}

| Topic | Question |
|---|---|
| Connection vocabularies, effect form, time order, drawing and querying | Q19, Q20, Q21 |
| Database companion: tool, roles, replica | Q22 |
| Agents companion: observation channel and history | Q23 |
| Command-center: packaging, technology, authentication, command and topic names | Q24 |

## Not built yet {#gaps}

For orientation, the work that separates the current state from the target. Built since the first draft: `internal/bus`, the round trip web, Kafka, store, and the db and db-companion containers.

1. The `migrate` job (`store migrate`) in place of the db init scripts ([migrate](migrate)), and the store on Kubernetes ([store](store#image)).
2. Job projections, lookup requests and the query AST in the store ([store](store)).
3. agents, starting with the Wikidata path ([agents](agents#roadmap)).
4. Manual edit of categories and connection categories, merging rows, and a history of edits (G3, D7) ([quality](quality-roadmap#roadmap), M10). Manual create, edit and delete of the four data entities is built in 0.5.
5. Removing the mock from web ([web](web#roadmap)).
6. A script and CSS budget decision for the map size ([quality](quality-roadmap#performance)).

## Version 0.3 {#v03}

The previous single-file specification (137 KB, sections 1-19 and appendices A-C) was replaced by this set. It remains in the git history before this change.
