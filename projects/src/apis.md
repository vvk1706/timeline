title: APIs
group: general
order: 40
summary: Every interface of the system on one page: the bus API (topics and payloads), the HTTP routes of the web container as built and as planned, the query-string vocabulary, the JSON API, the SSE stream, the health endpoints and the Kafka UI.
---
## Interfaces at a glance {#overview}

| Interface | Between | Status | Document |
|---|---|---|---|
| HTTP pages and forms | Browser and web | built (Map, Agents, Edit with forms for manual data entry) | [routes](apis#web-routes) |
| Static assets | Browser and web | built | [web UI](web-ui#assets) |
| Query string (the query is a URL) | Browser and web | stage 1 built | [below](apis#query-params) |
| Server-Sent Events | web to Browser | planned | [below](apis#sse) |
| JSON read API | Tools and web | planned | [below](apis#json-api) |
| Bus API (Kafka topics) | All containers | built for store, web and agents (commands, queries, events, dialog, log) | [event-driven design](event-driven-design#topics) |
| Health | Orchestrator and web | built for web, store and Kafka UI | [below](apis#health) |
| Kafka UI | Browser and Kafka | built | [Kafka UI](kafka-ui) |
| Companions (database, agents) | Browser and the operated container | database: built (pgAdmin, read-only); agents: planned (since 0.6 the dialog and log are in the database, so a read-only view can show them) | [db-companion](db-companion), [agents-companion](agents-companion) |
| Command center | Browser and the control bus | planned | [command-center](command-center) |

## HTTP routes of the web container {#web-routes}

### Built {#routes-built}

These routes exist in `internal/web/web.go`, run on the store over Kafka (or on the mock without `KAFKA_BROKERS`) and are covered by tests. Only GET and POST are used. Pages send `Cache-Control: no-store`.

| Method and path | Purpose | Parameters |
|---|---|---|
| `GET /` | Redirect (303) to `/map`. | none |
| `GET /map` | Map tab: map, query panel, results, selected card. | The [query string](apis#query-params) and `sel` (cohort id). |
| `GET /agents` | Agents tab: map with published cohorts (solid), pending cohort candidates (dashed markers) and pending connections (dashed lines), five candidate object snippets below the map (Category, Location, Entity, From, To with New/Existing badges), the Years filter under the time gauge, the dialog with the agents (concierge, researcher, resolver, connector), unified review list (cohorts and connections). While the agents are working the page reloads itself every 4 s with `<meta http-equiv="refresh">` (no script needed). | `from`, `to` narrow the map; `sel` marks a cohort candidate; `csel` marks a connection candidate; `notice`, `cnotice`, `dnotice` show messages. The cookie `chronomap_conversation` (HttpOnly, SameSite=Lax, 30 days) names the browser's conversation. |
| `POST /agents/chat` | Send a message to the agents: web publishes `chat.message.v1` on `chat.messages` and the concierge answers (or hands off research or `build_connections`). 303 to `/agents#chat-end`. | form: `text` (no length limit on the text, D22; the body is capped at 8 KB as a transport safeguard). The conversation id comes from the cookie; a missing or malformed cookie gets a new id. |
| `POST /agents/review` | Accept, reject, replace, merge or delete a cohort or connection candidate, or accept in bulk. 303 to `/agents#review`. | form: `action` = `approve` (button Accept), `reject`, `delete`, `replace`, `merge` or `approve_all`; `kind` = `cohort` (default) or `connection`; `id` for single-item actions; `min` (0.5 to 0.9) for `approve_all`. |
| `POST /agents/connections` | Direct trigger for `build_connections` on `jobs.manual` (0.7, interim). | form: `cohort` (repeated ids, at least 2) or `all=1`. |
| `POST /agents/connection-review` | Accept or reject one connection candidate (0.7, interim; also handled by `/agents/review` with `kind=connection`). 303 to `/agents#review`. | form: `id`, `action` = `approve` or `reject`. |
| `POST /agents/connection-category` | Add a connection category (0.7). 303 to `/agents#review`. | form: `slug`, `name`, `description`, `colour`, `directed`. |
| `POST /agents/complete` | Complete the dialog (0.7, D30): the store marks the conversation completed and the browser gets a new conversation id. 303 to `/agents#chat-end` with a notice. | no fields. |
| `GET /map/snapshot/save` | Snapshot window (0.7): the save form for the filters in the query string (`f`, `cat`, `ent`, `loc`, `from`, `to`, `q`, `hall`, `hc`) with the name set to the timestamp. A fragment when the request has `X-Requested-With: fetch`, a page otherwise. | same query parameters as `/map` |
| `POST /map/snapshot/save` | Save a snapshot: `204` for a fetch request, `303` back to `/map?...&snote=...` otherwise, `422` with the form and the reason when refused, `403` for a foreign `Origin`. 64 KB limit. Not governed by Edit Enabled. | form: `name`, `description` and the filter fields |
| `GET /map/snapshot/load` | Load Snapshot window (0.7): the saved snapshots, newest first, each with a **Load** link to `/map?...` with its filters. Fragment or page as above. | none |
| `GET /map/edit` | Edit window of the Map tab (0.7, replaces `/edit`): returns the edit form for one row. 403 while editing is disabled. | query: `kind` = `category`, `entity`, `location`, `cohort` or `connection`; `id` (slug for category); `sel` (cohort id for connection). |
| `POST /map/edit/{kind}/save` | Save from the Map edit window: `204` on success, `422` with form and error, `403` while editing is disabled. `Origin` check, 64 KB limit. | form fields of each kind (see [Map edit window](web-ui#map-edit)). |
| `POST /map/edit/{kind}/delete` | Delete from the Map edit window: `204` on success, `409` with reason, `403` while editing is disabled. `Origin` check, 64 KB limit. | form: `id`, `with_connections` (for cohorts). |
| `GET /healthz` | Liveness: plain text `ok`. | none |
| `GET /static/*` | Embedded assets: `style.css`, `app.js`, `map.js`, `gauge.js`. | none |

Errors: a body that cannot be parsed or an unknown action gives 400; a wrong method gives 405; an unknown `kind` in `/edit/{kind}/...` gives 404. A `POST` whose `Origin` header names another host gives 403 (there is no login, D11, so this is what keeps another site from editing). Edit bodies are limited to 64 KB. Every manual write is stamped with the configured user id ([D27](principles-goals#decisions)).

### Planned {#routes-planned}

From the original design, still the target ([web](web#roadmap) lists the order):

| Path | Purpose |
|---|---|
| `GET /map.svg` | Only the SVG map, same query string. |
| `GET /cohort/{id}`, `/entity/{id}`, `/location/{id}` | Detail pages. |
| `GET /entities`, `/locations`, `/search` | Dictionary browsers and search. |
| `GET /views/{slug}` | Saved view. |
| `GET /about` | Method, sources, licences, coverage. |
| `GET /categories`, `/admin/categories` and `POST` actions | List and edit categories. |
| `GET /connections`, `/connection/{id}`, `/admin/connection-categories` | Connection browser, detail page with the full description and effect, and the category editor (target, not fixed). |
| `GET /agents/jobs/{id}`, `POST /agents/jobs`, `POST /agents/jobs/{id}/pause\|resume\|cancel`, `POST .../results/{rid}/approve\|reject\|edit\|pick` | The Agent Console job pages. |
| `GET /admin/review`, `/admin/dictionary/merge` | Review queue and merge. |

## Query string {#query-params}

The query lives in the URL, so every view can be bookmarked and shared. Values inside one field are OR; different fields are AND.

### Stage 1 (built) {#query-stage1}

| Parameter | Meaning |
|---|---|
| `f=1` | The form was submitted. Without it every category counts as selected. With it, only the listed `cat` values are selected (none means no category). |
| `cat=<slug>` | Repeated: selected category slugs. |
| `ent=<name>` | Repeated: selected entity names. None selected means all entities. |
| `loc=<name>` | Repeated: selected place names (the cohort's place). None selected means all locations. Today the value is the place name; in the target vocabulary it becomes a dictionary id (below). |
| `from=<year>`, `to=<year>` | Year range, negative is BCE. Either may be empty (no limit). |
| `q=<text>` | Free text over title, entity, place and summary. Case-insensitive; "e with diaeresis" equals "e"; all words must match. |
| `cs=<text>`, `es=<text>`, `ls=<text>` | Search text of the category, entity and location lists. They narrow the lists only, never the map. |
| `sel=<id>` | The selected cohort or candidate. Not part of the query itself. |

Facet counts for each list ignore that list's own filter, so the other values keep meaningful numbers.

### Target vocabulary {#query-target}

| Parameter | Meaning |
|---|---|
| `decade=<bucket start>` | One time bucket instead of a range. |
| `entity=<id>[+pred+succ+parts]`, `loc=<id>[+children]` | Dictionary filters with "include related". `loc` then takes ids instead of the place names of stage 1. |
| `not.<field>=...` | Exclusion. |
| `minsig`, `minconf` | Quality thresholds. |
| `job=<id>` | Only the results of one agent run. |
| `bbox`, `near` | Geography. |
| `a.*`, `b.*` | Compare two filter sets. |
| `dim=1`, `scale=year`, `play=1` | Presentation modes. |
| `linked=<cohort id>[+depth]`, `conn=<category slug>` | Connections: cohorts connected to a cohort, to a depth, and the connection category (target, not fixed, Q21). |

## Live updates on the Map tab {#live}

With scripts on, `map.js` turns the form, marker clicks and result rows into in-place updates. It requests the same URL with the header `X-Requested-With: fetch`, parses the returned page and swaps the map column, the results list, the chips and the facet counts. The server needs no special endpoint: the page is the API. On any failure the script falls back to a normal page load. The URL is updated with `history.pushState`; the Back button reloads the page.

## Server-Sent Events {#sse}

Planned: `GET /agents/jobs/{id}/events` returns `text/event-stream` with HTML fragments, driven by `job.events` messages. Without scripts the job page uses `<meta http-equiv="refresh">`. A reverse proxy in front must disable response buffering (`X-Accel-Buffering: no`) and allow read timeouts above 60 s.

## JSON read API {#json-api}

Planned, read-only, for tooling and tests. All accept the query string above.

| Endpoint | Returns |
|---|---|
| `GET /api/v1/cohorts?...&limit=&cursor=` and `/api/v1/cohorts/{id}` | Cohorts. |
| `GET /api/v1/decades/{decade}/cohorts` | Cohorts of one bucket. |
| `GET /api/v1/entities`, `/entities/{id}`, `/locations`, `/locations/{id}` | Dictionary rows. |
| `GET /api/v1/facets` | Facet counts for the current selection. |
| `GET /api/v1/coverage` | Cohorts per time bucket (feeds the gauge density strip). |
| `GET /api/v1/categories` | Active categories. |
| `GET /api/v1/connections?cohort=&category=&direction=`, `/connections/{id}`, `/connection-categories` | Connections and their categories (target). |

## Bus API {#bus-api}

The contract between containers is the topic catalogue and envelope in [event-driven design](event-driven-design#topics). Payload structs are Go types in `internal/bus` (`messages.go`, `topics.go`). Types marked built are implemented by store and web; names follow `<noun>.<verb>.v<N>`. A command sets `reply_to` (normally `query.replies`) to get a `command.result.v1` back with the same `correlation_id`; without it the command is fire and forget.

| Type | Topic | Payload (summary) |
|---|---|---|
| `job.requested.v1` (built, 0.6, types `research_topic`, `build_connections`) | `jobs.manual`, `jobs.scheduled` | job type, parameters, options (max documents, max tokens, allowed domains, language, publish automatically, dry run). The **concierge** publishes `research_topic` (`{topic, message, conversation_id, requested_by, max_items}`) for the researcher, and `build_connections` (`{cohort_ids, all, conversation_id, requested_by, max_items}`; also via `POST /agents/connections`) for the connector. |
| `job.control.v1` | `job.control` | action = pause, resume, cancel. |
| `job.progress.v1`, `job.warning.v1`, `job.finished.v1` | `job.events` | step, message, counters, result rows. |
| `doc.fetched.v1` | `doc.fetched` | raw_document_id, url, section number, text. |
| `cohort.candidate.v1` (planned) | `cohort.candidates` | extractor JSON: entity name, what, category slug, place name, when, quote. |
| `cohort.candidates.v1` (built, 0.6) | `cohort.candidates` | the whole result of one research job: `{job_id, conversation_id, topic, model, requested_by, candidates[]}`. A candidate holds **names**: title, summary, category slug, `entity{name,kind}`, `place{name,kind,lat,lon}`, years, optional month and day, calendar, precision, `display_date`, confidence, `source_title`. The resolver consumes it. |
| `chat.message.v1` (built, 0.6) | `chat.messages` | one line of a conversation: `conversation_id`, `sender_kind` (`user` or `agent`), `sender` (person id or agent name), `recipient`, `kind` (`message`, `handoff`, `llm_call`, `error`), `content` (no length limit), `job_id`, and for `llm_call` the `model`, `prompt_tokens`, `completion_tokens`, `latency_ms`; `data` is free JSON. The envelope `message_id` is the idempotency key of the stored row. |
| `agent.log.v1` (built, 0.6) | `agent.log` | one log line of an agent: `level` (`debug`, `info`, `warn`, `error`), `agent`, `instance`, `event` (a short machine name such as `llm.error`), `message`, `conversation_id`, `job_id`, `data`. Never carries the API key or the text of a person. |
| `raw_document.save.v1`, `entity.upsert.v1`, `location.upsert.v1`, `cohort.upsert.v1`, `review.decide.v1`, `category.edit.v1` (built) | `store.commands` | the data to write. The four upserts accept `edited_by` (0.5): the command is then a manual edit, the store tags the row with the user id and the time and answers `conflict` instead of merging ([rules](data-model#manual-edit)). Details: `category.edit` has an action (create, update, archive, restore, merge); `entity.upsert` and `location.upsert` match an existing row by id, authority id or name; `cohort.upsert` applies the publish policy when no status is given; `review.decide` targets `cohort`, `connection` or `cohorts_above` with approve or reject (and, since 0.7, `replace` or `merge` for a candidate that repeats a published cohort, whose `duplicate_of` the `candidates` query returns); `raw_document.save` checks that the id is the sha256 of the body. |
| `command.result.v1` (built) | `query.replies` | the store's answer to a command: ok, code (`invalid`, `not_found`, `conflict`, `duplicate`, `internal`), created id, ids or count. |
| `connection.upsert.v1` (built), `connection.category.new.v1` (built, 0.7), `connection.category.edit.v1` (planned) | `store.commands` | a connection: two cohort ids, direction, category slug, description, effect (and the reverse effect for a two-way link), evidence, confidence; or adding/editing a connection category. |
| `entity.delete.v1`, `location.delete.v1`, `cohort.delete.v1`, `connection.delete.v1` (built, 0.5) | `store.commands` | `{id, edited_by, with_connections?}`: remove a row on the request of a person; refused with `conflict` while something points at it ([rules](data-model#manual-edit)). |
| `snapshot.save.v1` (built, 0.7) | `store.commands` | web saves the filters of the Map tab: `{name?, description?, filters: {key: [values]}, created_by}`. An empty name becomes the timestamp. The answer carries the new id ([store](store#snapshots)). |
| `setting.set.v1` (built, 0.7) | `store.commands` | the Command Centre sets a runtime setting: `{key, value (JSON), edited_by}`. Only the key `web.edit_enabled` with a JSON `true` or `false` is accepted today (anything else is `invalid`); the store upserts the `setting` row ([command-center](command-center#settings)). |
| `agent.control.v1` (planned) | `agent.control` | an operator command from the [command-center](command-center#settings). |
| `query.run.v1` (built, fixed kinds) | `query.requests` | kind `ping`, `categories`, `cohorts`, `candidates`, `cohort` or `connections`, typed params, offset and limit. Added in 0.7: `snapshots` (every snapshot, newest first). Added in 0.5: `cohorts_all` (every status, also without a place), `entities` and `locations` (every row with the number of cohorts that use it), `connection_categories`, and `usage` (params `{target, id}`: what still points at a row). Added in 0.6: `conversation` (params `{id, limit}`: the last `limit` messages of one conversation, oldest first; default 200, at most 1000). Added in 0.7: `connections_all` (every connection of every status), `dialogs` (no params: the completed conversations that have messages, newest completion first, with id, who started and completed it, times, message count and the start of the first message), and for the Agents tab of the Command Centre `conversations`, `conversation_messages`, `agent_logs` (no params: the newest 200 rows of the table of that name, newest first), `agent_usage` (no params: tokens per agent) and `settings` (no params: every row of the `setting` table with key, JSON value, time and who; read by web and the Command Centre for `web.edit_enabled`). `cohort` (one id) also returns every entity and location link with its role; `connections` includes both titles and every status unless `published_only`. The AST form is planned. |
| `conversation.complete.v1` (built, 0.7) | `store.commands` | `{conversation_id, completed_by}`: the person completes a dialog. The store marks the conversation (it creates the row when no message has arrived yet, so a message still in flight is not lost) and keeps the first completion; completing twice changes nothing. `completed_by` is required. |
| `query.reply.v1` (built) | `query.replies` | kind, ok, offset, next (0 on the last page), total, items. Coverage and facets are planned. |
| `lookup.run.v1` / `lookup.reply.v1` | `lookup.*` | dictionary or authority lookup. |
| `cohort.published.v1`, `dictionary.changed.v1` (built) | events | the changed row id and the kind of change (`created`, `updated`, `reviewed`, `deleted`) and, for a manual edit, `edited_by`; sent from the outbox. |
| `connection.changed.v1` (built) | `cohort.published` | a connection was created, reviewed or changed; a variant of `cohort.published`. |
| `agent.heartbeat.v1` (built, 0.6) | `agent.heartbeat` | `agent_id` (the instance), `types` (the agents it runs), `started_at`, `model`, `tokens_today`. Every 30 s. |

The extractor payload (what an agent publishes on `cohort.candidates`) is, per candidate:

```
{
  "entity":   {"name": "Leonardo da Vinci", "kind": "person", "wikidata": "Q762"},
  "what":     "the statement, no length limit (D22)",
  "category": "art",
  "place":    {"name": "Milan", "lat": null, "lon": null},
  "when":     {"year_from": 1495, "year_to": 1498, "month_from": null, "day_from": null,
               "month_to": null, "day_to": null, "calendar": "julian | gregorian | null",
               "precision": "year", "as_written": "c. 1495-1498"},
  "quote":    "exact supporting sentence from the source"
}
```

The LLM produces names, never ids. Ids are added by the [Resolver](agents#resolver).

## Health and metrics {#health}

| Container | Endpoint | Meaning |
|---|---|---|
| web | `GET /healthz` returns `ok`. The binary also answers `web -healthcheck` (exit code 0 or 1) because the image has no shell or curl. | Built. |
| kafka-companion | `GET /actuator/health` | Built. |
| kafka | Docker: `nc -z 127.0.0.1:9092`; Kubernetes: `kafka-broker-api-versions.sh --bootstrap-server localhost:9092` | Built. |
| store | `/healthz` on `HEALTH_ADDR` (default `:8081`, internal): 200 when the database and Kafka answer, else 503. The binary also answers `store -healthcheck`. | Built. |
| db | `pg_isready -U chronomap -d chronomap` | Built. |
| db-companion | `GET /misc/ping` (pgAdmin) | Built. |
| agents | `/healthz` on `HEALTH_ADDR` (default `:8082`, internal, not published): 200 when Kafka answers. The binary also answers `agents -healthcheck`. | Built (0.6). |
| `/metrics` of store and agents | Prometheus text format | Planned. |
| web (planned) | `/healthz` also reports Kafka reachability and the age of the last query reply; `/metrics` | Planned. |

## Security headers {#headers}

Every response from web carries:

| Header | Value |
|---|---|
| Content-Security-Policy | `default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'; form-action 'self'` |
| X-Content-Type-Options | `nosniff` |
| Referrer-Policy | `same-origin` |

No inline script and no third-party host is allowed. The favicon is a data URI so the browser does not ask for `/favicon.ico`. POST bodies are limited to 8 KB.
