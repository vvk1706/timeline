title: Container: web
group: container
order: 10
status: built Runs on the store over Kafka when `KAFKA_BROKERS` is set (Docker Compose does this by default), otherwise on an in-memory mock (Kubernetes today). Image chronomap-web:0.1, 11 MB.
summary: The presentation container. Server-rendered HTML pages with an inline SVG Earth map, a query panel, the Agents tab, and small optional scripts. It is the only container a user talks to. Its UI is specified in a separate document.
---
## Role {#role}

web serves the pages, renders the map, hosts the Agent Console and (later) streams job progress. It has **no database credentials** and never talks to the internet for content. To show data it sends a query request to Kafka and renders the reply (with `KAFKA_BROKERS` set; without it, the mock answers); to start work it publishes a job message ([event-driven design](event-driven-design#patterns)).

Related documents: the pages, forms and scripts are specified in [web UI](web-ui); the routes in [APIs](apis#web-routes); the bus rules in [event-driven design](event-driven-design#rules).

## Status {#status}

| Capability | State |
|---|---|
| Map tab: map, query panel, results, selected card | built |
| Agents tab: map, dialog with the agents, review (accept, reject, delete, accept all), complete dialog | built (0.6: real agents over Kafka; the mock agent without `KAFKA_BROKERS`) |
| Zoom and pan, live in-place query, hover link, time gauge | built |
| Static assets embedded in the binary, `/healthz`, health command | built |
| Security headers, request body limit, HTML escaping | built |
| Kafka client, query request/reply, reply cache (`internal/remote`): categories, published cohorts, candidates, review decisions | built (Docker Compose); Kubernetes: `web.yaml` has no `KAFKA_BROKERS` and there is no store manifest, so web there runs on the mock |
| Agents tab dialog: sends `chat.message.v1` on `chat.messages`, reads the conversation back with the `conversation` query, reloads itself while the agents work (meta refresh), conversation id in a cookie | built (0.6) |
| Edit tab: create, edit and delete cohorts, entities, locations and connections, tagged with the user id and the time (G3, D7, D27) | built (0.5) |
| Manual edit of categories and connection categories | planned (M10) |
| Query AST, facets and coverage from the store (filters still run in web over the full list) | planned (M2, M3) |
| Agent Console job pages, SSE progress | planned (M1) |
| Connections on the cohort card, connection browser, review of connection candidates | planned (after D25 is built) |
| Detail pages, dictionary browsers, categories admin, /about | planned (M2, M3) |
| CSRF tokens, gzip, ETag | planned |

## Backend seam {#backend}

D16. Handlers depend only on the interface `web.Backend`. Two types implement it: `mock.Backend` (`internal/mock`) and `remote.Backend` (`internal/remote`), chosen in `cmd/web/main.go` by `KAFKA_BROKERS`. No handler changed when the second one arrived.

| Method | Meaning | Future bus counterpart |
|---|---|---|
| `Cohorts()` | All published cohorts. | `query.requests` kind `cohorts`; cached 30 s, cleared by `cohort.published` |
| `Cohort(id)` | One cohort, for the selected card. | `query.requests` kind `cohort`, or the cached list |
| `Candidates()` | Candidates with status pending, approved or rejected. | `query.requests` kind `candidates` (job projection planned) |
| `Chat(conv)`, `Say(conv, by, text)` | The dialog of one conversation. `Say` publishes the person's message (0.6). | `chat.messages` publish (built); `Chat` is the `conversation` query plus the person's own messages that the store has not stored yet (shown for at most 10 minutes). web never creates a job: the concierge does. |
| `CompleteDialog(conv, by)` | Completes the dialog (0.7, D30). | `store.commands` `conversation.complete.v1`, with `reply_to`; the pending messages of the conversation are dropped. The mock keeps the dialog in memory and starts again with the greeting. |
| `Delete(by, "cohort", id, true)` (Delete button on a candidate, 0.7) | Removes a candidate. | `cohort.delete.v1` with `with_connections`; the mock also removes agent candidates. |
| `ResolveDuplicate(id, replace)` (0.7) | Replace or merge a candidate that repeats a cohort in the database; the candidate is removed. | `review.decide` with decision `replace` or `merge`; the cache is cleared after the answer; the mock does the same in memory |
| `Review(id, approve)`, `ApproveAbove(min)` | Decisions. | `store.commands` `review.decide.v1`, with `reply_to`; the cache is cleared after the answer |
| `Categories()` | The editable categories. | `query.requests` kind `categories`; cached 60 s |

remote.Backend keeps the last good value of each cache, so a stopped store does not blank the pages. The remote backend shows only what the database holds (today the 16 published mock cohorts of the db init scripts, each with a place); the 75 mock cohorts and the Russian category names exist only in the mock.

The mock (`internal/mock`) holds 75 cohorts, 73 entity names, 57 place names and 15 categories as seed data. The mock agent knows five topics (Silk Road, Black Death, Rome, Vikings, space), finds nothing for anything else, and answers only in English. All state is in memory and resets on restart. A mutex guards it.

## Process {#process}

`cmd/web/main.go`:

- Reads `HTTP_ADDR` (default `:8080`) and `KAFKA_BROKERS`. With the second set, it starts `remote.Start` (reply listener, event listener, warm-up ping) and serves at once, even when Kafka or the store is down. Compose sets `KAFKA_BROKERS` from `WEB_KAFKA_BROKERS` (default `kafka:9092`) and starts web after store.
- `web -healthcheck` probes `http://127.0.0.1:<port>/healthz` and exits 0 or 1. The distroless image has no shell or curl, so this is the container health check.
- Builds the server from the chosen backend and the embedded Natural Earth GeoJSON, wraps it in the security-headers handler, and serves with timeouts: read header 5 s, read 10 s, write 20 s, idle 60 s.
- Shuts down gracefully on SIGINT or SIGTERM (5 s).
- Logs with `slog`.

## Rendering {#rendering}

- Templates: `html/template`, five files (`layout.html` with the shared head, header and legend, `panel.html` with the query form and the results list that Map and Edit share, `map.html`, `edit.html`, `agents.html`), parsed from the embedded file system.
- Map: `internal/mapsvg` projects lon/lat with the Equal Earth formula into a 1000 by 487 canvas, turns the GeoJSON country layer into one path (one decimal), and draws each marker in its own `<g class="pt" data-x data-y>` at the origin so the script can keep markers a constant size while zooming. Glyphs: circle, square, diamond, triangle, cross, star. Pending candidates are hollow and dashed; the selected one gets a ring.
- Marker size follows significance: radius = 4 + significance / 25. Larger markers are drawn first so small ones stay clickable.
- Pages are `Cache-Control: no-store`. Today they are not compressed (see [quality](quality-roadmap#performance)).

## Security {#security}

D11: one local user. web listens inside its container on 8080 and is published on `127.0.0.1` only.

- Headers on every response: a strict CSP (own origin only, no inline script), `nosniff`, `Referrer-Policy: same-origin` ([APIs](apis#headers)).
- POST bodies limited to 8 KB and the mock's chat text to 500 characters; unknown actions give 400. These two are transport safeguards, not a limit on the data: the data model has no limit on description fields (D22), and the body limit must grow for the paste-text job.
- All text is escaped by `html/template`; the marker title is escaped separately for the SVG; a test posts `<script>` and checks it is escaped.
- The container runs as 65532, read-only root file system, no capabilities ([building blocks](building-blocks#hardening)).
- Manual edits (0.5): the user id comes from the environment variable `EDITOR_ID` (default `local-editor`; Compose and the Kubernetes manifest set it). It is a label for the edit tag, not a login (D27). A POST whose `Origin` differs from the host is refused (403); edit bodies are limited to 64 KB; every write goes to the store, which validates it (G12).
- Planned: CSRF tokens on POST, rate limit on job creation, a limit on concurrent manual jobs. A login (basic auth or reverse proxy) is required before any non-local deployment, and then `EDITOR_ID` is replaced by the logged-in user (Q25).

## Bus use {#bus}

| Produces | built: `store.commands` (review decisions; manual upserts and the four deletes with `edited_by`), `query.requests`, `chat.messages` (0.6; replaces the `jobs.manual` that web published before). Planned: `job.control`, category edits |
|---|---|
| Consumes | built: `query.replies`, `cohort.published` and `dictionary.changed` (cache invalidation; a manual write also clears the caches at once). Planned: `job.events` (own consumer group, for SSE), `agent.heartbeat` ("no agent online") |

Query and command timeout is 5 s (built). Planned: pages that must render when the store is slow show an HTML "data is loading" shell with a meta refresh. Query timeout 5 s, then an error page with a Retry link. A rendered-map cache keyed by (normalised query, viewport) lives in web memory and is invalidated by the two events; facet counts are cached for a short TTL (60 s).

## Configuration {#config}

See [building blocks](building-blocks#config). Built: `HTTP_ADDR`, `KAFKA_BROKERS`, `EDITOR_ID` (also the person id on chat messages). Compose adds `WEB_PORT` for the published host port.

## Build and run {#build-run}

| Task | Command |
|---|---|
| Unit tests | `go vet ./... && go test ./...` |
| Docker image and container | `docker compose up -d --build web` in `deployments/docker` |
| Kubernetes | `make image CONTEXT=<ctx>`, then `kubectl --context <ctx> -n timeline rollout restart deployment/web` |
| Local, no container | `go run ./cmd/web`, then open http://127.0.0.1:8080/ |

Dockerfile (`cmd/web/Dockerfile`): stage `golang:1.23-alpine` builds `./cmd/web` with `CGO_ENABLED=0 -trimpath -ldflags="-s -w"`; the run stage is `distroless/static-debian12:nonroot`, `USER nonroot`, `EXPOSE 8080`, entrypoint `/app/web`.

## Roadmap {#roadmap}

Order of work for this container:

1. Done: the bus-backed backend behind the seam; Docker Compose already runs web on it. Next: send the query AST instead of filtering in web, a Kubernetes manifest for the store and `KAFKA_BROKERS` in `web.yaml`, and drop the mock.
2. Agent Console: job form, job page with SSE and meta-refresh fallback, pause, resume, cancel (M1).
3. Detail pages, dictionary browsers, /about, categories admin (M2, M3).
4. Gauge stage 2, query vocabulary stage 2, gzip, ETag, CSRF (M3-M6).
