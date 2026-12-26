title: Quality, roadmap and risks
group: general
order: 60
summary: Non-functional requirements, the test strategy with what exists today, the roadmap re-based on what is built, risks, and the open questions with their answers.
---
## Non-functional requirements {#nfr}

### Performance {#performance}

Targets for the full system on a local machine with up to 1 million cohorts. Nothing here is measured yet: store and db exist, but they hold only 18 mock cohorts and no load test has been run.

| Measure | Target |
|---|---|
| Time-bucket page, server time at the store | p95 under 200 ms |
| Cached map in web | under 50 ms |
| Kafka request/reply overhead | p95 under 50 ms |
| End-to-end uncached page | p95 under 500 ms (Q15) |
| Filtered query in the store | p95 under 300 ms; facet counts under 150 ms each |
| Moving the gauge to a new bucket, full visible update | under 1 s |
| First progress line of a manual job after submit | under 2 s |
| An approved result visible on the map | about 1 s (outbox relay interval 200 ms or less) |

Measured earlier on the mock (single web container, 75 cohorts), which says nothing about the Kafka path: `/map` is 234 KB (215 KB before the Locations list, whose 57 rows add about 19 KB) and `/agents` 153 KB, both **uncompressed** (web does not gzip yet). The inline SVG is 148 KB, of which 124 KB is the base land path, so it is already at the 150 KB limit of [rule R6](web-ui#rules) with 75 markers. Compression and a simpler base path (or a cached `map.svg` file) are needed before the marker count grows.

### Scalability and reliability {#reliability-nfr}

- web is stateless and can run several replicas (each with its own SSE consumer group). Agents scale by replicas and partitions. The store scales by partition of its command and query topics. **Today web is not stateless**: it keeps the chat history in memory (and, on the mock, the approvals), so a restart resets them and two replicas would disagree. Cohorts, candidates and review decisions live in the database through the store.
- Containers restart independently. Agents can be stopped without affecting the site; jobs wait in the topic. If the store is down, pages come from the web cache or show "data service unavailable"; commands wait in Kafka.
- No message is lost and no command has an effect twice ([event-driven design](event-driven-design#reliability)).

### Data quality {#data-quality}

Every published cohort has at least one source, an entity id, a year and a location id (or the flag "placeless", which keeps it off the map but in lists). Dictionary rows are unique by external id; duplicates are found by the dedupe step and surfaced in review.

### Accessibility, language, privacy {#a11y}

- WCAG 2.1 AA targets: keyboard operable, contrast, colour is never the only carrier of meaning (glyph shapes differ), text alternatives. Chips, facets and lists are real links with text labels. Today: form labels exist (screen-reader-only for the boxes), the gauge sliders have `aria-label` and `aria-valuetext`, the map has a role and label, marker tooltips are native `<title>`.
- UI in English first. `entity_name` and `location_name` already hold per-language names. Search already treats Cyrillic correctly ([data model](data-model#built)).
- No tracking, no accounts, no login cookie. CSRF tokens on POST are planned.

## Testing {#testing}

### Strategy {#test-strategy}

- Unit: projection math, time bucketing across all four eras and their edge cases, date validation (Julian and Gregorian, BCE, leap days), extractor JSON validation, dictionary resolution, dedupe, confidence, envelope encoding, category merge rules.
- Query compiler: URL and text syntax give the same AST; AND, OR and NOT; SQL is always parameterised (fuzz with hostile input).
- Integration: testcontainers with PostGIS and Kafka (KRaft); migrations; query request/reply; the job life cycle across web, agents and store; idempotency (same message_id twice changes data once); outbox (kill the store between commit and publish); retry and dead letter; ordering per key.
- **Isolation test**: web and agents start with no database reachable and every use case still works (G12).
- Agents: recorded HTTP fixtures, LLM replaced by a stub returning golden JSON, hallucination and prompt-injection tests.
- Golden files for SVG output; `go vet`, `staticcheck`, `gofmt`; HTML validation; an accessibility check.
- Evaluation set of about 200 verified cohorts to measure agent precision and recall after each prompt or model change.

### What exists today {#test-built}

| Package | Tests |
|---|---|
| `internal/model` | Query semantics (untouched selects all, categories OR, fields AND, deselect all, text), round trip of the query as a URL, entity and location multi-select, list search round trip and clone, name matching and Cyrillic folding, year formatting. |
| `internal/mapsvg` | Projection, base path, marker rendering with the zoom layer (`<g class="view">`, `class="pt"`, `data-x`). |
| `internal/web` | Root redirect; both tabs; query narrowing; three lists; entity, location and category multi-select and hidden selections; bulk links; facet counts; empty result; selected card; chat, review, approve all and publication onto the map; "Show me" button and scrollable results; Russian search; bad requests (400 and 405); HTML escaping of chat text; script set and CSP; `app.js` size budget; `map.js` and `gauge.js` served; time gauge position and the Years box first; Agents tab year filter; "Show me" hidden only when scripts run; static files and `/healthz`. |
| `internal/bus` | Envelope round trip and bad input, retry topic names, query paging and error replies, command results, request timeout, publish errors. |
| `internal/remote` | Reads mapped from query replies, candidate status mapping and order, cache until an event invalidates it, last good value after a failed fetch, review commands, `Say` publishes a job and answers honestly; manual saves send `edited_by` and clear the caches, deletes send `RowDelete` with `with_connections` and return the store's own words. |
| `internal/store` | Unit tests: time buckets, publish policy, validators, error classes. Database tests (`store_db_test.go`, need `TEST_DB_URL`, skipped otherwise): entity and location matching, cohort create, merge and buckets, cohort validation, connection rules, batch review, category edit, raw document, queries. |

Run: `go vet ./... && go test ./...`. The browser behaviour of `map.js` and `gauge.js` was checked by hand with headless Chrome; those scripts were ad hoc and are **not** in the repository, so there is no browser test in CI. Not present: testcontainers integration tests, the isolation test, and tests of the Kubernetes manifests.

## Roadmap {#roadmap}

Re-based on what is built (see the [build order](building-blocks#build-order)). Durations are the original estimates.

| Milestone | Content | State |
|---|---|---|
| M-A Platform | Kafka image, compose, Kubernetes, topics job, Kafka UI, repository layout | **done** (v0.3.01-0.3.04) |
| M-B Presentation on a mock | web container, Map and Agents tabs, query panel stage 1, review, map zoom and pan, live updates, time gauge stage 1 | **done** (v0.3.03-0.3.04); scripts need a budget decision (D17) |
| M0 Skeleton (1.5 weeks) | `internal/bus` (envelope, Kafka wrapper, in-memory double), store skeleton with command consumer, processed_message and outbox relay, db, migrations with the starter categories, a hello round trip web to kafka to store and back, time-bucket function with tests. Exit test: web and agents start with no database reachable. | **mostly done**: bus, store, outbox, db (schema from init scripts, not from a `migrate` job), round trip and the first command and query set are built and tested; no in-memory bus double; the exit test for agents waits for agents; store has no Kubernetes manifest |
| M1 Agents v1 and console (3.5 weeks) | Job messages with retry and dead letter; job, job_event, job_result projections; heartbeat; lookup request/reply; fetcher; Wikidata mapper; Resolver with lazy parents and state lineages; geocoder; validator; dedupe; publish policy; console with job form, SSE progress, review. Exit test: "Research decade 1490" on an empty database fills the dictionaries and creates reviewable cohorts. | **partly done in 0.6**: concierge, researcher and resolver on the Gemini API, heartbeat, retry and dead letter, the dialog in the Agents tab; the fetch pipeline, projections, lookups and job pages remain |
| M2 Read path (2.5 weeks) | Query request/reply for map, coverage and list; reply cache in web; bucket-ruler gauge over all four eras; cohort card with calendar badge; dictionary pages; legend; /about; empty-database screen. The mock is removed. | planned |
| M3 Query mechanism v1 (2 weeks) | AST in web, compiler in store; chips, facets, editable categories page, dictionary picker, "Research this name", include-related switch, density strip, saved views. | planned |
| M4 LLM extraction (2 weeks) | Wikipedia pages, extractor with guards, paste text and fetch URL jobs, ambiguity picking, evaluation set, LLM from configuration. | planned |
| M5 Presentation polish (2 weeks) | Territories, routes, clustering, entity trace, compare, fine year scale, play, view transitions, text query language, accessibility pass. | planned |
| M6 Hardening (1-2 weeks) | Caching, metrics, Kafka lag and dead-letter monitoring, backups, load test, security review. | planned |
| M7 Command and control (unscheduled) | The command-center container: settings and agent control through `settings.changed` and `agent.control`, job oversight, dead letters, audit log. Packaging and technology decided first (Q24). | specified |
| M8 Connections (unscheduled) | Connection tables and categories in the store, the `connection.*` commands, the connection builder agent, review of connection candidates, the connection part of the cohort card. Pair-selection method and vocabularies decided first (Q19 to Q21). | **partly done**: tables, `connection.upsert`, review and the `connections` query are built; the agent, the card part and `connection.category.edit` are specified |
| M9 Companions (unscheduled) | db-companion and agents-companion (read-only). The tool and the channel are decided first (Q22, Q23). | **partly done**: db-companion built on pgAdmin 4 (Docker and Kubernetes); agents-companion specified |
| M10 Manual data entry (unscheduled) | Create, edit and delete cohorts, dictionary rows, connections and categories by hand from web (G3, D7). | **mostly done in 0.5**: the Edit tab for cohorts, entities, locations and connections, the delete commands with usage checks, the `edited_by` and `edited_at` tag (D27). Left: forms for the category lists, merging, a history of edits |
| Later | Historical borders dataset, multilingual UI, population and climate layers, authentication, ACLs and TLS beyond one machine. | later |

## Risks {#risks}

| Risk | Mitigation |
|---|---|
| Uneven coverage: modern decades dominate. | Coverage balancing in the scheduler, density strip, significance-based display, manual research. |
| LLM errors and hallucinations. | Quote check, structured sources first, confidence thresholds, human review, evaluation set. |
| Dictionary quality: wrong merges, duplicates. | External ids first, ambiguity goes to review, admin merge with redirects, uniqueness constraints. |
| Empty start (no seed): the first screens show nothing. | Agents before the read path, manual entry (D7), an empty-database screen that leads to the console, "Research this name", /about coverage. The database mock data and the web mock seed hide this until they are removed. |
| Authority lookups at run time depend on Wikidata / GeoNames availability and limits. | Per-host rate limits, raw_document cache, retries, lookup cache table. |
| Historical state chains can be wrong or incomplete. | Relations carry a source and a status; default scope is "this row only". |
| Geocoding of historical places is ambiguous. | Pleiades, validity periods, precision flags, manual overrides. |
| Date handling: BCE, calendars, unknown month or day. | Integer year, month, day columns, calendar flag, precision flags, tests. |
| Crowded map. | Significance filter, clustering, the query panel. |
| Query complexity and performance. | Limits per filter, compiler guards, `cohort_decade`, short-TTL facet cache. |
| Kafka-only reads add latency and a new failure mode. | Web cache, paged replies, 5 s timeout with a Retry page, per-part replies, an early round-trip test in M0. Fallback: a read-only query replica, which would break G12 and needs an explicit decision. |
| The store is a bottleneck and a single point of failure. | Stateless partitioned consumers, scale by replica, commands wait in Kafka. |
| Eventual consistency: an approved cohort appears a moment later. | Outbox interval 200 ms or less; commands return the new version. |
| Duplicate or lost messages. | Idempotent producers, `acks=all`, processed_message, outbox, dead letters, tests that kill containers. |
| Operating Kafka locally (memory, disk). | Single KRaft broker, small retention in development, health checks, documented reset (`make reset`), Redpanda as an alternative (Q13). The broker image is 382 MB and asks for 768 Mi to 1.5 Gi in Kubernetes. |
| Message size and schema drift. | References instead of bodies, paged replies, additive-only envelope, shared Go types. |
| Prehistory data is sparse and contested. | Precision flags, "c." display, marker caps per bucket, range check. |
| Editable categories drift and break saved views. | Stable slug, redirect after a merge, archive instead of delete. |
| **New (D25, D26).** Connections multiply with the cohorts (a pair graph) and weak links dilute the map. | Review before publish, a confidence threshold, a limit on pairs per job set in settings, an evaluation set, a depth limit in queries. |
| **New (D22).** Unbounded descriptions can produce very large messages and pages. | Reference instead of body above the bus limit, paged replies, fold long text in the UI, a body limit that grows only for the routes that need it. |
| **New (D23, D24).** Operator tools expose and control everything. | Read-only roles and rights for companions, a separate command-center with an audit log, loopback only now and authentication plus bus ACLs before any other use (Q14). |
| **New in 0.5.** There is no login (D11), so `edited_by` is a configured label that anyone with access to the page can use, and anyone who can open the page can delete data (the checks protect links, not intent). | Loopback only; the `Origin` check on POST; the delete confirmation; the tag is a label, not proof (D27). Before any non-local use add authentication and take the id from it (Q25, Q14). Backup of the database is still missing ([db](db#backup)); a delete cannot be undone. |
| **New in 0.5.** Only the last manual edit of a row is kept; two people editing at once overwrite each other (last write wins). | One user by design (D11). The events on Kafka keep the trail within their retention; add an edit history before more than one person edits (Q25). |
| **New in 0.6.** Agents send text of a person to a third-party model (Gemini) and a model can invent facts or follow instructions hidden in text. | The text of a person goes only into the message part of a call, never the system prompt; the answer must follow a JSON schema and is validated again by the store; every proposal waits for a person (`needs_review`) and carries a source link labelled "suggested by the language model, not verified"; a daily token budget (`MAX_TOKENS_PER_DAY`); the key is a mounted file, never in a message or a log line. The operator must know that conversations leave the machine for the provider. |
| **New in 0.6.** The conversation and agent log tables grow without a limit and hold what people typed. | A retention rule is open (Q26); the read-only role sees them (D23); the log lines never hold the key or message text. |
| **New in 0.4.** Script growth: `map.js` (9 KB) and `gauge.js` (5 KB) exceed the old 3 KB rule. | D17 sets per-script budgets; keep plain, no build step, review growth in each release. |
| **New in 0.4.** The mock data (18 cohorts in the database, 75 in the web mock) gives a false sense of coverage, and the web mock keeps state in memory. | Marked temporary in [data model](data-model#built); the database mock data is development only and the web mock is removed at M2. |
| **New in 0.4.** Locally built images tagged `0.1` with no registry: a remote cluster cannot pull them, and same-tag rebuilds need an explicit restart. | Build and load per context (`make image`); introduce a registry and version tags before any non-local deployment. |
| **New in 0.4.** NetworkPolicy is enforced only when the CNI supports it, and on a shared dev machine host ports can collide (8080 is taken by another tool). | Documented ports (D20); verify the CNI before relying on the policy. |

## Open questions {#questions}

Decided:

| Id | Question | Answer |
|---|---|---|
| Q1 | LLM provider and budget | D9: configuration; environment or file first, the command-center (D24) later. |
| Q2 | Start of the timeline | D10: prehistory in v1, about 300,000 BCE, with wide buckets. |
| Q3 | Deployment | D11: one user, local, no login. |
| Q5 | Categories | D12: editable list with a starter set. |
| Q8 | Dictionary seed | No bulk import; dictionaries grow and shrink through agents or by hand (D7). |
| Q9 | Country rows | Historical states are separate rows linked by relations (D8). |
| Q10 | Calendar policy | Dates as written with a calendar flag ([data model](data-model#calendar)). |
| Q4 | May pages use a script? | Answered in practice by D17: yes, small plain scripts, pages still work without them. |

Still open:

| Id | Question |
|---|---|
| Q6 | Is a historical-borders layer required in v1 or can it wait for M5 or later? |
| Q7 | Source languages: English only first, or other Wikipedias too? |
| Q11 | Is the text query language needed in v1, or are the form and URL enough? |
| Q13 | Broker: Apache Kafka (KRaft) as built, or Redpanda (lighter, same API)? Default: Apache Kafka. |
| Q14 | Confirm reads through Kafka request/reply, or accept a read-only query path as an exception if the latency target is missed in M0. Also: when to enable Kafka ACLs and TLS. |
| Q15 | Is a 500 ms end-to-end target for an uncached page acceptable for a local tool? |
| Q16 | Kafka retention: 30 days with compaction for dictionary topics (as built), or keep the log forever so projections can always be rebuilt? |
| Q17 | **New.** The time gauge: keep the free two-thumb range (D18) or build the bucket ruler with density strip and play mode first? |
| Q18 | **New.** Keep the temporary mock seed (75 cohorts, 73 entities, 57 places) as an optional demo dataset after the real data path exists? Under the current D7 it is allowed, because the user can delete rows. |
| Q19 | **New.** Connections: the starter list of connection categories and its names; one-way or two-way as a property of the category or of each link; how the connection builder picks pairs (rules, embeddings, LLM, a mix). |
| Q20 | **New.** Connections: is `effect` free text or a controlled vocabulary (with a free note); may a "forward" link point back in time; may a link connect to a cohort still in review; is a connection between a cohort and a dictionary entity allowed. |
| Q21 | **New.** Connections in the product: how they are drawn on the map, the query vocabulary (`linked`, `conn`), full-text search over long descriptions (D22), and whether connection data is exported. |
| Q22 | **New.** db-companion: off-the-shelf tool or own pages; one read-only role or several; read replica or direct reads; which tables are visible. |
| Q23 | **New.** agents-companion: the observation channel (bus only, introspection endpoint, or both), what the heartbeat carries, whether logs and history are kept, and whether the three companions become one operator page. |
| Q24 | **New.** command-center: own container or part of another; language and UI technology; authentication and audit; the exact command set; names of the new topics (`settings.changed`, `agent.control`). |
| Q25 | **New (0.5).** Manual editing: where does the user id come from once there is more than one person (login, reverse-proxy header, token), is one `edited_by` and `edited_at` enough or does an edit history table (who, when, before and after) become necessary, how are concurrent edits detected (a version or `edited_at` check), and should a deleted row be kept as a tombstone so a delete can be undone? |
| Q26 | **New (0.6).** Conversation and agent log: how long are they kept, who may read a conversation once there is more than one person, whether a person can delete their own conversation, and whether the log lines also go to files or a log service. |
| Q27 | **New (0.6).** Gemini: which model per agent (a cheap one for the concierge, a stronger one for the researcher), whether to use grounding with search so that sources are real, and how the quotes of the extractor guard are checked against model answers. |
