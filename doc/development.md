# Development and status

## Prerequisites

* Go (module `chronomap`, `go 1.22` in `go.mod`; the images build with Go 1.23, the Command Centre image with Go 1.24).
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

# Command Centre: mock backend without Kafka, or against a running stack
go run ./cmd/command-center                                          # http://127.0.0.1:8080
KAFKA_BROKERS=127.0.0.1:9094 HTTP_ADDR=:8087 go run ./cmd/command-center
```

`web` logs which backend it chose. With the mock, the chat on the Agents tab simulates an agent (keywords such as "Silk Road", "Black Death", "Roman Empire").
With Kafka, the chat talks to the real agents (concierge, researcher, resolver, connector) of the agents container; without a Gemini key they answer that the LLM is not configured.

## Tests

```bash
go test ./...                         # unit tests, no external services
TEST_DB_URL=postgres://chronomap@127.0.0.1:5432/chronomap go test ./internal/store   # adds the database tests
```

Last recorded run in v0.7: `go test ./...` passes for every package (`agents`, `bus`, `cc`, `llm`, `mapsvg`, `mock`, `model`, `remote`, `store`, `web`). The database tests need `TEST_DB_URL` and skip without it; they were run in v0.7 against a throwaway PostGIS database (see `reports/day-07-report.txt`). On day 9 the new `TestDBSnapshotSaveAndQuery` passed there, but three older database tests failed (`TestDBRepeatingCandidateIsNotAcceptedButCanBeRejected`, `TestDBConnectionRules`, `TestDBCandidateDeleteCleansUpOnlyNewUnusedDictionaryRows`); they belong to the duplicate-connection, duplicate-candidate and delete work that was uncommitted before the snapshots (migration `0007`); the committed `HEAD` passes all store database tests on migrations 0001 to 0006, and none of the three touches the snapshot code (see `reports/day-09-report.txt`).
`cmd/*` and `data/naturalearth` have no tests. Database tests (`store_db_test.go`, `store_manual_test.go`, `commands_duplicate_test.go`, `conversation_test.go`) expect a database **without** the mock cohorts (`31-mock-cohorts.sql`) and with the connection categories; the older ones fail on a database that has the mock cohorts loaded.

| Package | Coverage |
|---|---|
| `internal/bus` | UUID, envelope round trip and `Reply`, `ParseEnvelope` rejections, retry topic names, `Requester.Query` paging and non-advancing `next`, error replies, command results, timeouts and waiter cleanup, publish errors |
| `internal/model` | Query parsing, filtering, facets/skip, folding (`ё`), URL round trip, `LinkTo` |
| `internal/llm` | Gemini client against a fake API server: request shape (`x-goog-api-key`, `responseJsonSchema`), token counts, errors, no key = not configured, daily budget |
| `internal/agents` | Concierge (answer, research hand-off, connect hand-off, stale message skipped, LLM not configured), researcher (candidate cleaning, failures), resolver (name to id resolution, upserts, `needs_review`, summary), connector (connection proposals, windowing, filtering, `needs_review`), roster and log (Kafka with stderr fallback), all with a fake LLM and fake bus |
| `internal/mapsvg` | Projection, base path, marker rendering |
| `internal/mock` | Manual editing rules (`edit_test.go`): cohort, connection, entity and location CRUD and delete usage checks |
| `internal/remote` | Snapshots (`SaveSnapshot` sends `snapshot.save.v1`, `Snapshots` reads kind `snapshots`), query-reply mapping, candidate status mapping and order (with `DuplicateOf`), cache until event, last good value on failure, review commands, `ResolveDuplicate`, `CompleteDialog` (sends the command, drops pending messages, refusal is an error), `Say` publishing `chat.message.v1`, `Chat` merging stored and pending messages, manual save/delete commands |
| `internal/cc` | `backend_test.go`: agent indicators join the heartbeat and the token usage (newest beat wins, an old beat is Offline, no beat is Offline). `server_test.go`: every route, the Dialogs table and a selected dialog, the three database tables below it, the Snapshots table |
| `internal/store` | Unit tests (time bucket edges, bucket lists, error classification); database tests (`store_db_test.go`, `store_manual_test.go`, skipped without `TEST_DB_URL`): entity/location matching, cohort create/merge/buckets, validation, connection rules, review batch, category edit, raw document, queries, manual edit tags and delete conflict checks; `conversation_test.go`: chat validation and, with a database, idempotent chat and agent log rows, the `conversation` query and completed dialogs (listed with messages, an open or empty one not, completing twice, a late message does not reopen it); `commands_duplicate_test.go` (database): a repeat becomes a candidate with `duplicate_of`, Accept is refused and the batch skips it, Replace and Merge settle it, deleting the cohort makes the candidate ordinary |
| `internal/web` | Map/Agents tabs, query panel, facets, chips, unified review and chat forms (conversation cookie, auto-refresh while the agents work), Accept/Reject/Delete, "already existed" with Replace, Complete dialog (new conversation cookie), connection lines on map, connection review and category creation (`connections_test.go`), Map edit window (`GET /map/edit`, `POST /map/edit/...`, Edit Enabled gating), snapshot save and load windows (`snapshot_test.go`), security headers, healthz |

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
| Map (with edit window) and Agents tabs, query panel, time gauge, zoom and pan | done (Edit tab removed in v0.7) |
| Kafka message set for the store (15 commands, 20 query kinds, 3 event types) | done |
| Store: idempotency, outbox, retry tiers, dead letters, pruning, health, manual edit & delete rules | done |
| Web over Kafka with caching and event invalidation (`cohort.published`, `dictionary.changed`) | done |
| Database schema (`0001_init.sql` to `0008_snapshots.sql`), roles, mock data, pgAdmin | done |
| Docker Compose stack | done (web, store, agents, command-center) |
| Kubernetes: Kafka, web (with `KAFKA_BROKERS`), store, agents, command-center, Kafka UI, database, `make db-migrate` | done |
| Connections: command, delete, query, review, map lines, category creation | done (map visualization, unified review, `connection.category.new.v1`; connector design flagged as interim and to be re-thought) |
| Entity, location and category editing | done (Map tab double-click edit window `/map/edit`, gated by Edit Enabled) |
| Agents | partly done: concierge, researcher, resolver and connector (interim) call Gemini (checked live on Docker and Kubernetes in v0.7; candidates come back in the language of the person's message with at least 100 words); extraction and scheduler not started; the connection builder (v0.7, interim) proposes connections via dialog hand-off or `/agents/connections` |
| Duplicate candidates (v0.7) | done: a proposal that repeats a published cohort becomes a candidate with `duplicate_of`; Replace, Reject, Delete in the review list (Merge button removed; store still accepts `merge`) |
| Complete dialog (v0.7) | done: `conversation.complete.v1`, `conversation.completed_at`, Dialogs table in the Command Centre |
| Command Centre (v0.7) | Data, Events and Agents tabs done (listener on ten topics, agent health, dialogs and database tables); Controls tab has the working **Edit Enabled** switch (`setting.set.v1`), rest is mock. See [Command Centre](command-center.md) |
| Conversation and agent log | done (v0.6): Kafka topics `chat.messages`, `agent.log`, tables `conversation`, `conversation_message`, `agent_log` |
| Job, job event, agent status projections | tables only |
| `migrate` container | not started; schema applied by init scripts / `make db-migrate` |
| Authentication and authorisation | none (single local user, `EDITOR_ID` label, ports bound to loopback) |
| Settings | done for one key (v0.7): `setting.set.v1` writes `web.edit_enabled`, query `settings` reads it |
| Saved views | table only (unused) |
| Snapshots (v0.7) | done: **Snapshot** and **Load Snapshot** on the Map tab, table `snapshot` (`0008_snapshots.sql`), `snapshot.save.v1`, query kind `snapshots`, list in the Data tab of the Command Centre. No edit or delete |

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
7. **One conversation per browser.** The conversation id is a cookie; there is no login (D11), so anyone with the cookie sees the dialog, and clearing cookies starts a new one. `web` shows only the current conversation. A completed dialog cannot be reopened; it can only be read on the Agents tab of the Command Centre.
8. **Unused fields.** `ReviewDecide.Note` is accepted and ignored; `created_by_run`, `extraction_run_id` and `created_by_job` are never written;
   the result code `duplicate` and `internal` are defined but unused (duplicates use the `duplicate` flag).
9. **Review of an already-decided cohort.** Approving a published cohort (or rejecting a rejected one) changes nothing and returns `count: 0`; `web` then reports
   nothing special to the user.
10. **Unsent outbox rows are never pruned**, by design; a permanently failing publish blocks every later row (order is preserved).
11. **No bus security.** Kafka uses `PLAINTEXT` inside the internal network; any container on `busnet` can publish commands.
12. **Topics without constants.** `doc.fetched`, `lookup.requests` and `lookup.replies` are created by the script but have no Go constant or payload yet.
13. **Two mock data sets.** `internal/mock` (75 cohorts, no database) and the SQL mock data (18 cohorts, 16 published) differ; the web UI shows whichever backend is active.
14. **Replace and Merge are not undoable.** The candidate is removed and the old text of a replaced cohort is gone. The mock backend does not relink a replaced cohort's connections or places the way the store does; the store is the reference.
15. **Duplicates are matched by title and year only** (same title ignoring case, start year within 1). A translated title (Russian against English) stays an ordinary candidate beside the existing cohort.
16. **Delete asks for no confirmation** in the review list: one click removes the candidate and its connections.
17. **Command Centre limits.** Its tables show the newest 200 rows with no paging or filter (the Dialogs table is not paged, store limit 5000). Agent health is held in memory, so after a restart of the Command Centre every agent is Offline for up to 30 s, and an agent that never called the model (the resolver) shows 0 tokens. Connections are fetched with one query per cohort.
18. **Gemini failures.** A `429 RESOURCE_EXHAUSTED` (quota) can stop a research job, and the concierge JSON is occasionally cut off at the token limit; the person then sees "the language model did not answer" and asks again.
19. **Image tag reuse.** Rebuilt images keep the tag `0.7`; Kubernetes (`imagePullPolicy: IfNotPresent`) needs a manual `kubectl rollout restart`. The k8s Makefile default `CONTEXT=orbstack` may not exist; pass `CONTEXT=kind-mk` or your own.
20. **Controls are mostly not wired.** Only **Edit Enabled** works (v0.7, setting `web.edit_enabled`). The rest of the Controls tab of the Command Centre is a mock; agent controls (`agent.control`), other settings, the `settings.changed` topic and DLQ inspection and replay are planned. Web sees a change of the switch within about 3 s (its cache), not at once.

## Conventions used in the code

* Comments cite the specification: `G12` (only the store touches the database), `D22` (no length limits on descriptions), "data model, 7", "event-driven design, 5".
  The specification is in `projects/` (hub: `projects/specifications.html`).
* Optional input is a pointer or a nil slice; nil means "unchanged".
* A command that is wrong on its merits returns a `cmdError` (answered, never retried); only infrastructure failures return a plain error (retried).
* SQL uses bound parameters; enum columns are cast from text (`$1::cohort_status`).
* Years are signed integers without year 0.
