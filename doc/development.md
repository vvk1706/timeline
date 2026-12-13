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

`web` logs which backend it chose. With the mock, the chat on the Agents tab simulates an agent (keywords such as "Silk Road", "Black Death", "Roman Empire").
With Kafka, the chat only publishes a job.

## Tests

```bash
go test ./...                         # unit tests, no external services
TEST_DB_URL=postgres://chronomap@127.0.0.1:5432/chronomap go test ./internal/store   # adds the database tests
```

Last run on this repository state: all packages pass (`bus`, `mapsvg`, `model`, `remote`, `store`, `web`); `cmd/*`, `data/naturalearth`
and `mock` have no tests.

| Package | Test functions | What they cover |
|---|---|---|
| `internal/bus` | 11 | UUID, envelope round trip and `Reply`, `ParseEnvelope` rejections, retry topic names, `Requester.Query` paging and non-advancing `next`, error replies, command results, timeouts and waiter cleanup, publish errors |
| `internal/model` | 13 | Query parsing, filtering, facets/skip, folding (`ё`), URL round trip |
| `internal/mapsvg` | 5 | Projection, base path, marker rendering |
| `internal/remote` | 7 | Query-reply mapping, candidate status mapping and order, cache until event, last good value on failure, review commands, `Say` publishing a job |
| `internal/store` | 5 unit + 8 database | Time bucket edges, bucket lists, error classification; database tests (skipped without `TEST_DB_URL`): entity/location matching, cohort create/merge/buckets, validation, connection rules, review batch, category edit, raw document, queries |
| `internal/web` | 32 | Redirects, both tabs, query panel, facets, chips, review and chat forms, security headers, healthz |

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
| Map and Agents tabs, query panel, time gauge, zoom and pan | done |
| Kafka message set for the store (7 commands, 6 queries, 3 event types) | done |
| Store: idempotency, outbox, retry tiers, dead letters, pruning, health | done |
| Web over Kafka with caching and event invalidation | done |
| Database schema, roles, mock data, pgAdmin | done |
| Docker Compose stack | done |
| Kubernetes: Kafka, web, Kafka UI, database | done; **store missing** |
| Connections: command, query, review | done in the store; **no UI** |
| Entity and location dictionaries: commands | done in the store; **no UI, no query kinds** |
| Agents (research, extraction, connection builder) | not started |
| Job, job event, agent status projections | tables only |
| `migrate` container | not started; schema applied by init scripts |
| Authentication and authorisation | none (single local user, ports bound to loopback) |
| Settings and saved views | tables only |

## Known gaps and observations

These come from reading the code; they are not necessarily bugs, but anyone extending the system should know them.

1. **Kubernetes web has no store.** `deployments/k8s/web.yaml` sets no `KAFKA_BROKERS` and no store manifest exists, so a cluster web runs on the mock.
2. **`dictionary.changed` compaction key.** The key is the row id only. Entity 7 and location 7 share key `7`, so compaction keeps only the newer of the two.
   Nothing consumes the topic yet; include the dictionary name in the key before adding a consumer that relies on compaction.
3. **`cohort.published` is not only for publications.** It is emitted for every created, updated or reviewed cohort in any status, and shares its topic
   with `connection.changed.v1`. Consumers must read `status` and `change`.
4. **Queries are not retried.** `query.requests` has no retry topics. If the database fails while answering, the query is dropped and the web caller times out after 5 s
   (web then shows its last good data).
5. **Category changes emit no event.** `web` learns of a category edit only when its 60 s cache expires.
6. **Glyph mismatch.** The store accepts `swords`, `arrow` and `book` for categories (and the database seeds them), but `mapsvg.Shape` draws only
   `circle square diamond triangle cross star`; the others render as circles. The in-memory starter categories use different colours and glyphs from the database seed.
7. **The UI shows one entity and one place per cohort.** Cohorts may have several; `CohortView` carries the first only. Cohorts without any located place never appear on the map.
8. **Chat is not persistent.** The dialog lives in `web` memory; with several `web` instances each has its own.
9. **Unused fields.** `ReviewDecide.Note` is accepted and ignored; `created_by_run`, `extraction_run_id` and `created_by_job` are never written;
   the result code `duplicate` and `internal` are defined but unused (duplicates use the `duplicate` flag).
10. **Review of an already-decided cohort.** Approving a published cohort (or rejecting a rejected one) changes nothing and returns `count: 0`; `web` then reports
    nothing special to the user.
11. **Unsent outbox rows are never pruned**, by design; a permanently failing publish blocks every later row (order is preserved).
12. **No bus security.** Kafka uses `PLAINTEXT` inside the internal network; any container on `busnet` can publish commands.
13. **Topics without constants.** `doc.fetched`, `cohort.candidates`, `lookup.requests` and `lookup.replies` are created by the script but have no Go constant or payload yet.
14. **Two mock data sets.** `internal/mock` (75 cohorts, no database) and the SQL mock data (18 cohorts, 16 published) differ; the web UI shows whichever backend is active.

## Conventions used in the code

* Comments cite the specification: `G12` (only the store touches the database), `D22` (no length limits on descriptions), "data model, 7", "event-driven design, 5".
  The specification is in `projects/` (hub: `projects/specifications.html`).
* Optional input is a pointer or a nil slice; nil means "unchanged".
* A command that is wrong on its merits returns a `cmdError` (answered, never retried); only infrastructure failures return a plain error (retried).
* SQL uses bound parameters; enum columns are cast from text (`$1::cohort_status`).
* Years are signed integers without year 0.
