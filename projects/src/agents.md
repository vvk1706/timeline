title: Container: agents
group: container
order: 20
status: planned Not built. Nothing consumes `jobs.manual`; web shows a mock agent with five canned topics only without the store (M1 builds the real one, M4 adds the LLM).
summary: The only container that calls the internet and the LLM. A Go worker process that runs the research pipeline (seed, discover, fetch, extract, resolve, geocode, validate, dedupe), the connection builder, the publishing policy, scheduling, LLM configuration, reliability and safety. It has no database connection.
---
## Role {#role}

agents collects, structures and proposes information. It is the **only** container with outbound internet access and the only one that sees the LLM key. It has **no database credentials** and no inbound port (an optional health port only). Everything it must store or look up goes to the [store](store) as a Kafka message ([event-driven design](event-driven-design#rules)).

The worker runs a configurable number of goroutines per agent type. Each agent type is a Kafka consumer group on one topic. A job is created either by the scheduler (automatic backfill, `jobs.scheduled`) or by the user in the Agent Console (`jobs.manual`, see [the console](agents#console)).

> **Implementation status.** The agents container is not built: there is no `cmd/agents`, and `jobs.manual` messages from web are published and not consumed. What exists around it: the store commands an agent will use (`entity.upsert`, `location.upsert`, `cohort.upsert`, `connection.upsert`, `raw_document.save`, `review.decide`) and the job tables in the database (with mock rows). The Agents tab of web shows database candidates and review screens, or a mock agent without `KAFKA_BROKERS` ([web](web#backend)); they are the target look of the console ([web UI](web-ui#agent-console)). Under D7 and G3 the user can also create, edit and delete data by hand, without an agent; that path is specified in [store](store#commands) and not yet built in web.

## Flow {#flow}

Every stage hands its result to the next as a Kafka message:

```
jobs.manual / jobs.scheduled
     -> Seeder / Discovery   (plan: URLs, ids)
     -> Fetcher              -> store.commands: raw_document.save
     -> doc.fetched          (cleaned text sections, by raw_document_id)
     -> Extractor            (LLM + rules)
     -> cohort.candidates    (names, not ids)
     -> Resolver             <-> lookup.requests / lookup.replies (store)
     -> Geocoder, Validator, Deduplicator (lookups through the same pair)
     -> store.commands: upsert entity / location / cohort
        (status draft, published or needs_review)
every stage -> job.events    (progress, result rows, warnings)
```

Each message carries `job_id`, so the store can build the job projection ([data model](data-model#jobs)) and web can stream progress. A stage that needs a dictionary row sends a lookup request and waits for the reply with its `correlation_id` (timeout 10 s, then the step is retried).

## Pipeline stages {#pipeline}

SEED, DISCOVER, FETCH, EXTRACT, RESOLVE, GEOCODE, VALIDATE, DEDUPE, STORE (draft), then AUTO-PUBLISH or REVIEW.

### Seeder {#seeder}

Creates **jobs only**; it imports no dictionary data (D7). Jobs are per decade ("what happened in the 1490s?"), per category, per important entity, per country and period. It uses list pages such as "Timeline of ...", "1490s", "List of ..." and Wikidata queries. Scheduled seeding is switched off with `SCHEDULER=off`; then data grows only from manual jobs.

### Discovery {#discovery}

Finds candidate URLs and ids. Structured sources first:

1. Wikidata (SPARQL): entities with dates and coordinates.
2. Wikipedia (REST API, dumps): decade, year and topic articles.
3. Pleiades, GeoNames, Natural Earth: ancient and modern places.
4. DBpedia, Seshat (polities), HYDE (population): later.
5. General web pages only through an allow-list of domains.

### Fetcher {#fetcher}

A polite HTTP client: `robots.txt` respected, per-host rate limit, ETag and If-Modified-Since, retries with back-off, a User-Agent with contact information. It publishes cleaned text as `doc.fetched` messages and asks the store to save it as a `raw_document`. The message carries the sha256-based id and never the full page twice ([large content](event-driven-design#large-content)).

### Extractor (LLM and rules) {#extractor}

Input: a cleaned text chunk. Output: strictly validated JSON. Structured sources (Wikidata) are mapped by plain Go code with no LLM. Free text goes to the LLM with a fixed prompt and a JSON schema. **The LLM produces names, never ids.**

```
{
  "entity":   {"name": "Leonardo da Vinci", "kind": "person", "wikidata": "Q762"},
  "what":     "the statement, as long as the source needs (no length limit, D22)",
  "category": "art",                     (a slug from the active category list)
  "place":    {"name": "Milan", "lat": null, "lon": null},
  "when":     {"year_from": 1495, "year_to": 1498,
               "month_from": null, "day_from": null,
               "month_to": null,   "day_to": null,
               "calendar": "julian | gregorian | null",
               "precision": "year",
               "as_written": "c. 1495-1498"},
  "quote":    "exact supporting sentence from the source"
}
```

Prehistory: `when` may be `{"year_from": -40000, "year_to": -38000, "precision": "millennium", "as_written": "about 40,000 years ago"}` with calendar null.

**Hallucination guards.** The quote must occur literally in the source text; the year (and month and day if given) must appear in or be derivable from the chunk. Items that fail are discarded and counted in the run statistics.

**Calendar.** The extractor copies the calendar the text states ("O.S.", "Julian", "N.S.") into `when.calendar` and leaves it null when the text is silent. It never converts dates. The Validator applies the rule of [the calendar policy](data-model#calendar) (null means Julian before 15 Oct 1582 and Gregorian from then on, with `calendar_inferred = true`).

### Resolver {#resolver}

Turns extracted names into dictionary ids. The dictionaries start empty; agents fill them here, and the user can also create, edit and delete rows by hand (D7). The agent holds no dictionary: each "local" step below is a lookup request to the store (`lookup.requests`), and creating a row is a `store.commands` upsert whose reply (or the `dictionary.changed` event) returns the id. The agent may keep a small in-memory cache fed by `dictionary.changed`.

| Kind | Steps |
|---|---|
| Entity | 1. local row by wikidata id. 2. local exact match in `entity_name` valid for the event year. 3. authority lookup (Wikidata search, cached in `authority_lookup`) filtered by kind and life span. 4. create the row from the authority answer (status "auto", `created_by_job` = current job) with names, life span and external ids. |
| Location | 1. local row by geonames, pleiades or wikidata id. 2. local match in `location_name` valid for the event year. 3. authority lookup (GeoNames, Pleiades, Wikidata, cached). 4. create the row through the Geocoder and create the missing parents up to country level (lazy hierarchy, D7). |

**States (D8).** For a country or empire the Resolver picks the row whose life span contains the event year ("Roman Empire" for 100 CE, "Roman Republic" for -100). When it creates a state row it also reads the authority's lineage statements and creates relations to states that already exist in the dictionary (`successor_of`, `part_of`, `split_from`, `merged_into`), with status "auto" and the source. Predecessors and successors the cohort does not need are **not** created in advance; they appear when a later job needs them, and the relation is then added.

**Ambiguity.** Two candidates within a score margin, or two states alive in the event year, are not guessed. The cohort goes to `needs_review` with the candidates attached, and the console shows a "pick one" choice ([review](agents#review)).

### Geocoder {#geocoder}

Fills the geometry of new location rows: gazetteer cache, then Wikidata coordinates, then Pleiades (ancient), then GeoNames or Nominatim. Historical names ("Constantinople" to Istanbul) go through `location_name`. Territories are matched to polygons where possible, otherwise a point.

### Validator {#validator}

Rules:

- `year_from <= year_to`; month 1 to 12; day valid for the month and for the stated or inferred calendar.
- The entity existed at the event time (life span; for countries the row alive in that year, D8).
- The location exists at that time (name validity); coordinates inside plausible bounds.
- The category slug is an active category, else "other".
- The year is inside the supported range (about -300000 to the current year, D10) and no month or day before 3000 BCE; the summary is not empty. There is **no maximum length** (D22): a long summary is kept whole, and the validator may only lower confidence for an unusual length.

It computes `confidence = f(source count, source type, extractor certainty, resolver certainty, geocoder certainty)`.

### Deduplicator {#deduplicator}

Merges duplicates by the keys in [data model](data-model#indexes) and unions their sources.

### Connection builder {#connections}

D26. A separate agent type that works on **stored cohorts**, not on web pages. It looks for links between cohorts and proposes them as **candidate connections** ([data model](data-model#connections)); a person approves them. It does not fetch the internet by default and never publishes on its own. Architecture and technology are decided later (Q19 to Q21); this section fixes only what it must do.

**Input.** A scope: one cohort, an entity, a location, a time range or a category, or a whole bucket ("connect the 1490s"). It reads cohorts, their entities, locations, times and sources through lookup requests to the store ([store](store#queries)); it has no database access.

**Evidence.** Candidate pairs come from signals, none of them decisive alone:

| Signal | Example |
|---|---|
| Shared entity, location or category within a time window | two cohorts of the same ruler within 20 years |
| Explicit statement in a source | "as a result of", "in response to", "led to" in a stored quote or in a fetched document |
| Authority links | Wikidata properties such as cause of, followed by, part of, significant event |
| Reference between sources | one source cites the other event |
| Semantic similarity | an embedding or LLM judgement over summaries (technology open) |

**Output.** For each candidate pair the agent produces a candidate connection with: the two cohort ids, the direction (one-way or two-way), the connection category (a slug from the active list), a **description** and an **effect**, each as long as needed (D22), the evidence (source ids and quotes, or "inferred"), and a confidence. Like extraction, the LLM sees only text, answers in a strict schema, and names cohorts by the ids it was given; it never invents ids. A quote or fact it claims must be present in the input (the same guard as the extractor).

**Flow.** `job.requested` of type `build_connections` (new, [data model](data-model#jobs)) on `jobs.manual` or `jobs.scheduled`; the agent publishes progress on `job.events` and the candidates as `connection.upsert` commands on `store.commands` with status `needs_review` and `generated = true`; the store records them as job results of kind `connection` for the console. The exact message types are planned in [APIs](apis#bus-api).

**Rules.**

- Never publish automatically in v1. Even high confidence only raises the position in the review queue (this is stricter than [the cohort policy](agents#publishing)).
- Suggest, do not infer in a loop: a connection may rest on two cohorts, never on another unreviewed connection.
- One pair, one category: the agent first looks up existing connections between the two cohorts and does not propose a duplicate.
- Budget: connection building uses the same token budgets and kill switch; the number of pairs per job is limited by a setting, not by a fixed constant, so a large scope is split by time buckets.
- Quality is measured on a small evaluation set of verified connections, like the extractor (M4).

**Open (not decided here).** The pair-selection method (rules first, embedding, LLM, or a mix); how far a link may reach in time; whether the agent may also run the web search for supporting text; whether a connection can be proposed together with the cohort during extraction; and whether `effect` follows a controlled vocabulary or stays free text (Q19, Q20).

### Significance scorer {#significance}

Computes significance 0 to 100 from Wikipedia page size, number of language editions, Wikidata sitelinks and incoming links. The UI uses it to decide what to show when the map is crowded.

## Publishing policy {#publishing}

| Condition | Result |
|---|---|
| confidence at least 0.8, and 2 or more sources or one structured source | published |
| 0.5 to 0.8 | `needs_review` (review queue, Agent Console) |
| below 0.5 | rejected (kept for audit) |

Manual jobs start with "publish automatically" **off** (default): everything they create waits for the user's approval.

## Scheduling {#scheduling}

- Initial backfill: all time buckets (decades, and wider buckets in prehistory), highest-significance entities first.
- Continuous: refresh sources older than N days; re-run when `prompt_version` changes; fill the decades with the fewest events first (coverage balancing).
- Manual jobs have priority: they travel on `jobs.manual`, and agents consume `jobs.scheduled` only while `jobs.manual` has no lag.
- Budget controls: maximum LLM tokens per day, maximum requests per host per minute, a global kill switch (setting `agents.enabled` or an environment variable). Manual jobs show their token and request use and are refused when the budget is exhausted.

## LLM configuration {#llm}

D9: the LLM is configuration, not code.

- Keys: provider kind (OpenAI-compatible API or a local model server), base URL, model name, API key (a secret from the environment or a mounted file, never in Kafka messages or logs), temperature, maximum tokens per call, daily token budget, per-job cap.
- **Stage 1 (now):** read from environment variables or a config file when agents start. A change means restarting the container.
- **Stage 2 (later):** the [command-center](command-center) container edits the same keys. The store saves them in the `setting` table and publishes them on a compacted topic `settings.changed`; agents pick them up without a restart ([settings flow](command-center#settings)). The command-center also manages agents, schedules, budgets and the kill switch. It is not part of M1 to M4 ([roadmap](quality-roadmap#roadmap)).
- Agents reach the model through one Go interface, `LLMClient`. A new provider is one new implementation and no pipeline change.
- Every `extraction_run` records provider, model and `prompt_version`, so results of different models can be compared and re-run.

## Reliability {#reliability}

- Idempotent jobs (`content_hash` prevents double work). The store deduplicates every command by `message_id` ([event-driven design](event-driven-design#reliability)).
- Retries through the retry topics with exponential delay (1 m, 10 m, 1 h), then the dead-letter topic ("dead" job state after three attempts).
- Graceful shutdown: the agent stops fetching, finishes or abandons the current step and does not commit its offset, so the message is delivered again.
- Pause and cancel: the agent reads `job.control` between steps and acts on its `job_id` (cooperative). The job projection shows the new status when the agent confirms through `job.events`.
- Heartbeat: every worker publishes `agent.heartbeat`; the console shows "no agent online" when it is stale. Later the heartbeat also carries statistics and the settings version, which the [agents-companion](agents-companion#views) shows.

## Agent Console {#console}

Purpose: the user asks the agents for information from the browser, sees what they do, and decides what goes into the database. The pages belong to web ([web UI](web-ui#agent-console)); the behaviour below is what agents and store provide.

### Where it is {#console-where}

- The page `/agents` in the same window as the map. Operating the agents (switches, budgets, kill switch) is **not** done here but in the [command-center](command-center). Planned: a "Research this" button on every entity, location, decade and cohort card, and on the empty-result message of the query panel ("Nothing found for this selection - ask the agents").
- Access (D11): one user, local stack, no login. web listens on 127.0.0.1 only and whoever opens the page is the admin. Requests still cost tokens and traffic, so the budget limits above apply. A login is added before any non-local deployment.

### Request types {#request-types}

Every request is a plain HTML form (no script needed).

| Request type | Parameters |
|---|---|
| Research entity | entity (dictionary pick or new name), optional kind, time range, categories |
| Research location | location (dictionary pick or new name), time range |
| Research decade | decade or time bucket (or a range, including prehistoric buckets), categories, region or bbox |
| Research topic | free text ("Silk Road trade", "Black Death") |
| Fetch URL | a specific URL to read and extract from |
| Paste text | text with an optional source URL, extracted into cohorts |
| Fill gaps | "find more for the current filter": the current query is the job scope |
| Re-check | re-run extraction and validation for a cohort, entity or location (for example after the user corrects a dictionary row) |
| Build connections | propose candidate connections for a cohort, entity, location, time range or category ([connection builder](agents#connections)); the result is a review list of connection candidates |

Common options: maximum documents, maximum LLM tokens, allowed domains, language, "publish automatically" (default off), dry run (extract but do not store).

### Live progress {#progress}

- After submit, web publishes the job to `jobs.manual` and the browser opens `/agents/jobs/{id}`. The page shows status, a progress bar, the step log (`job.events`: "fetching en.wikipedia.org/...", "12 candidate cohorts", "resolved 'Milan' to location 77") and token and request use.
- Updates arrive over Server-Sent Events (`GET /agents/jobs/{id}/events`). web consumes `job.events` in its own consumer group and pushes the matching messages as HTML fragments. History from before the page was opened comes from the job projection through a query request.
- Without a script the page refreshes itself (meta refresh, 2 s) while the job runs and reads the projection: same content, no live stream.
- Pause, Resume and Cancel are plain POST forms that publish on `job.control`. The page shows "cancel requested" until the agent confirms through `job.events`.

### Review of results {#review}

- A finished job lists its `job_result` rows (read through a query request): cohort, entity, location or connection, the action (created, matched existing, merged, rejected) and a diff-like preview.
- Per row: Approve, Reject, Edit (change entity, location or date and save), and "Pick candidate" for ambiguous dictionary matches. For a connection row the card shows both cohorts, the category, the direction, the description and the effect, and Edit may change any of them or turn a one-way link into a two-way one.
- Bulk: approve all above confidence X.
- Approve, reject and edit are `store.commands` messages. Approved rows become `published`; the store emits `cohort.published` and web invalidates the cached map for the affected decades, so the cohort appears within about a second.
- Preview: a "show on map" link opens `/map` with `job=ID`, so only that job's results are drawn (a query facet), highlighted before approval.

Built today: the dialog (publishes the job; no agent answers), the candidate list read from the database, Approve, Reject and "Approve all above" as `review.decide` commands to the store (see [web](web#status)). On the mock backend the same screens run against canned topics.

### Safety and limits {#safety}

- One local user (D11). Planned: a CSRF token on all POST forms, a rate limit on job creation, a limit on concurrent manual jobs. Every job records who started it (a fixed "local" user for now).
- Agents reach only allow-listed domains, even for "Fetch URL"; other domains need an explicit admin setting.
- Pasted text and fetched pages are **untrusted**. They are never read as instructions for the LLM (prompt-injection guard: fixed system prompt, JSON-only output, schema validation, quote check).

### What the user cannot do {#cannot}

Execute arbitrary code or SQL. The console creates only jobs of the fixed types above with validated parameters. web has no database connection at all, so even a bug in a page reaches the data only through the store's validated commands and queries.

## Bus use {#bus}

| Produces | `jobs.scheduled`, `doc.fetched`, `cohort.candidates`, `job.events`, `agent.heartbeat`, `store.commands` (including `connection.upsert`), `lookup.requests` (and retry and dead-letter topics of the topics it consumes) |
|---|---|
| Consumes | `jobs.manual`, `jobs.scheduled`, `job.control`, `doc.fetched`, `cohort.candidates`, `lookup.replies`, `cohort.published`, `dictionary.changed` |

Message shapes: [APIs](apis#bus-api).

## Process and image {#image}

- Binary `cmd/agents` (planned), one Dockerfile `cmd/agents/Dockerfile` in the same pattern as web ([building blocks](building-blocks#images)): static Go binary on distroless, non-root, read-only root file system.
- Networks: `busnet` and `internet`. No published port.
- Environment: `KAFKA_BROKERS`, `AGENT_CONCURRENCY`, `AGENT_TYPES`, `SCHEDULER`, `LLM_*`, `MAX_TOKENS_PER_DAY`, `ALLOWED_DOMAINS`, `CONTACT_EMAIL` ([configuration](building-blocks#config)). The LLM key is a mounted secret file.
- Compose service and start order: [target additions](building-blocks#compose-target).

## Roadmap {#roadmap}

1. M1: job messages with retry and dead letter, fetcher, Wikidata mapper, Resolver with lazy parents and state lineages, geocoder, validator, dedupe, publish policy, heartbeat.
2. M4: Wikipedia pages, LLM extractor with guards, paste text and fetch URL jobs, ambiguity picking, the evaluation set of about 200 verified cohorts.
3. M8 (unscheduled): the connection builder ([connections](agents#connections)).
4. M7 (unscheduled): command-center control and `settings.changed`.
5. Observation by the [agents-companion](agents-companion).

Exit test of M1: "Research decade 1490" on an empty database fills the dictionaries and creates reviewable cohorts ([quality and roadmap](quality-roadmap#roadmap)).
