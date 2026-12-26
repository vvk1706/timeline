# Development and status

## Prerequisites

* Go (module `chronomap`, `go 1.22` in `go.mod`; the images build with Go 1.23).
* Docker with Compose for the full stack. A local PostGIS database for the database tests.
* No front-end toolchain: JavaScript and CSS are plain files embedded into the binary with `go:embed`.

## Build and run

```bash
# web on the in-memory mock, no Kafka, no database
go run ./cmd/web                      # http://127.0.0.1:8080

# web and store against a running stack (see Deployment)
KAFKA_BROKERS=127.0.0.1:9094 go run ./cmd/web                       # needs `make debug`
KAFKA_BROKERS=127.0.0.1:9094 DB_URL=postgres://... go run ./cmd/store

go build ./...
```

```bash
# agents against a running stack (see Deployment); the key file is optional
KAFKA_BROKERS=127.0.0.1:9094 LLM_API_KEY_FILE=./gemini_api_key go run ./cmd/agents
# LLM_BASE_URL=http://127.0.0.1:9999 points the agents at a fake Gemini server for tests
```

`web` logs which backend it chose. With the mock, the chat on the Agents tab simulates an agent (keywords such as "Silk Road", "Black Death", "Roman Empire").
With Kafka, the chat talks to the real agents (concierge, researcher, resolver) of the agents container; without a Gemini key they answer that the LLM is not configured.

## Tests

```bash
go test ./...                         # unit tests, no external services
TEST_DB_URL=postgres://chronomap@127.0.0.1:5432/chronomap go test ./internal/store   # adds the database tests
```

Last recorded run in v0.5 (see `reports/day-05-report.txt`): all unit test packages pass (`bus`, `mapsvg`, `mock`, `model`, `remote`, `store`, `web`). v0.6 adds `llm` and `agents` and was re-run with the database tests against a throwaway PostGIS container (migrations 0001-0003, connection categories `cause` and `parallel`);
`cmd/*` and `data/naturalearth` have no tests. Database tests (`store_db_test.go`, `store_manual_test.go`) require `TEST_DB_URL` and skip without it.

| Package | Coverage |
|---|---|
| `internal/bus` | UUID, envelope round trip and `Reply`, `ParseEnvelope` rejections, retry topic names, `Requester.Query` paging and non-advancing `next`, error replies, command results, timeouts and waiter cleanup, publish errors |
| `internal/model` | Query parsing, filtering, facets/skip, folding (`ё`), URL round trip, `LinkTo` |
| `internal/llm` | Gemini client against a fake API server: request shape (`x-goog-api-key`, `responseJsonSchema`), token counts, errors, no key = not configured, daily budget |
| `internal/agents` | Concierge (answer, hand-off, stale message skipped, LLM not configured), researcher (candidate cleaning, failures), resolver (name to id resolution, upserts, `needs_review`, summary), roster and log (Kafka with stderr fallback), all with a fake LLM and fake bus |
| `internal/mapsvg` | Projection, base path, marker rendering |
| `internal/mock` | Manual editing rules (`edit_test.go`): cohort, connection, entity and location CRUD and delete usage checks |
| `internal/remote` | Query-reply mapping, candidate status mapping and order, cache until event, last good value on failure, review commands, `Say` publishing `chat.message.v1`, `Chat` merging stored and pending messages, manual save/delete commands |
| `internal/store` | Unit tests (time bucket edges, bucket lists, error classification); database tests (`store_db_test.go`, `store_manual_test.go`, skipped without `TEST_DB_URL`): entity/location matching, cohort create/merge/buckets, validation, connection rules, review batch, category edit, raw document, queries, manual edit tags and delete conflict checks; `conversation_test.go`: chat validation and, with a database, idempotent chat and agent log rows and the `conversation` query |
| `internal/web` | Map/Agents tabs, query panel, facets, chips, review and chat forms (conversation cookie, auto-refresh while the agents work), security headers, healthz, plus `edit_test.go` (Edit tab CRUD, duplicate refusal, delete checks, `EDITOR_ID`, cross-site `Origin` refusal) |

The database tests run each case inside a transaction through `Store.apply` and roll it back, so they leave no data behind.

## Rebuilding this documentation

The Markdown files in `doc/` are the source. The HTML in `doc/html/` is generated.

```bash
python3 doc/build.py            # needs: python3 + the "markdown" package, Google Chrome or Chromium, mermaid.min.js
```

What the script does:

1. Converts every `doc/*.md` to `doc/html/<name>.html` with a shared navigation bar and stylesheet; `.md` links become `.html` links.
2. Renders every ```` ```mermaid ```` block to an inline SVG by loading Mermaid in headless Chrome, so the pages work offline without JavaScript.
3. Checks every relative link and heading anchor and fails on a broken one.

Environment: `MERMAID_JS` (path to `mermaid.min.js`, default: looked up in `doc/.cache/` and downloaded from the npm registry on first use) and
`CHROME` (browser binary, default: `google-chrome`, `chromium`, `chromium-browser`).

## Implementation status

| Area | Status |
|---|---|
| Map, Agents and Edit tabs, query panel, time gauge, zoom and pan | done |
| Kafka message set for the store (11 commands, 11 queries, 3 event types) | done |
| Store: idempotency, outbox, retry tiers, dead letters, pruning, health, manual edit & delete rules | done |
| Web over Kafka with caching and event invalidation (`cohort.published`, `dictionary.changed`) | done |
| Database schema (`0001_init.sql`, `0002_manual_edit.sql`), roles, mock data, pgAdmin | done |
| Docker Compose stack | done |
| Kubernetes: Kafka, web (with `KAFKA_BROKERS`), store, Kafka UI, database | done |
| Connections: command, delete, query, review, Edit tab UI | done; no map visualization or connection-category UI |
| Entity and location dictionaries: commands, deletes, queries, Edit tab UI | done |
| Categories & connection categories: Edit tab forms | not started (command only) |
| Agents | partly done (v0.6): concierge, researcher and resolver call Gemini; extraction, connection builder and scheduler not started. Real Gemini calls unverified (no key was available) |
| Conversation and agent log | done (v0.6): Kafka topics `chat.messages`, `agent.log`, tables `conversation`, `conversation_message`, `agent_log` |
| Job, job event, agent status projections | tables only |
| `migrate` container | not started; schema applied by init scripts / `make db-migrate` |
| Authentication and authorisation | none (single local user, `EDITOR_ID` label, ports bound to loopback) |
| Settings and saved views | tables only |

## Known gaps and observations

These come from reading the code; they are not necessarily bugs, but anyone extending the system should know them.

1. **`dictionary.changed` compaction key.** The key is the row id only. Entity 7 and location 7 share key `7`, so compaction keeps only the newer of the two.
   `web` already listens on `dictionary.changed` to invalidate its caches (so cache clearing works), but include the dictionary name in the key before adding a consumer that relies on compaction.
2. **`cohort.published` is not only for publications.** It is emitted for every created, updated, reviewed or deleted cohort in any status, and shares its topic
   with `connection.changed.v1`. Consumers must read `status` and `change`.
3. **Queries are not retried.** `query.requests` has no retry topics. If the database fails while answering, the query is dropped and the web caller times out after 5 s
   (web then shows its last good data).
4. **Category changes emit no event.** `web` learns of a category edit only when its 60 s cache expires.
5. **Glyph mismatch.** The store accepts `swords`, `arrow` and `book` for categories (and the database seeds them), but `mapsvg.Shape` draws only
   `circle square diamond triangle cross star`; the others render as circles. The in-memory starter categories use different colours and glyphs from the database seed.
6. **The map shows one entity and one place per cohort.** Cohorts may have several; `CohortView` carries the first only (the single-row `cohort` query now includes all `entities` and `locations` with roles for the Edit tab). Cohorts without any located place never appear on the map.
7. **One conversation per browser.** The conversation id is a cookie; there is no login (D11), so anyone with the cookie sees the dialog, and clearing cookies starts a new one. Old conversations stay in the database but the UI shows only the current one.
8. **Unused fields.** `ReviewDecide.Note` is accepted and ignored; `created_by_run`, `extraction_run_id` and `created_by_job` are never written;
   the result code `duplicate` and `internal` are defined but unused (duplicates use the `duplicate` flag).
9. **Review of an already-decided cohort.** Approving a published cohort (or rejecting a rejected one) changes nothing and returns `count: 0`; `web` then reports
   nothing special to the user.
10. **Unsent outbox rows are never pruned**, by design; a permanently failing publish blocks every later row (order is preserved).
11. **No bus security.** Kafka uses `PLAINTEXT` inside the internal network; any container on `busnet` can publish commands.
12. **Topics without constants.** `doc.fetched`, `lookup.requests` and `lookup.replies` are created by the script but have no Go constant or payload yet.
13. **Two mock data sets.** `internal/mock` (75 cohorts, no database) and the SQL mock data (18 cohorts, 16 published) differ; the web UI shows whichever backend is active.

## Conventions used in the code

* Comments cite the specification: `G12` (only the store touches the database), `D22` (no length limits on descriptions), "data model, 7", "event-driven design, 5".
  The specification is in `projects/` (hub: `projects/specifications.html`).
* Optional input is a pointer or a nil slice; nil means "unchanged".
* A command that is wrong on its merits returns a `cmdError` (answered, never retried); only infrastructure failures return a plain error (retried).
* SQL uses bound parameters; enum columns are cast from text (`$1::cohort_status`).
* Years are signed integers without year 0.
