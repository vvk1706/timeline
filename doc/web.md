# Web application

`cmd/web` + `internal/web` + `internal/remote` + `internal/mapsvg`. The `web` container is the presentation layer: it renders HTML
on the server, draws the map as inline SVG, and talks to the rest of the system only through the `Backend` interface.

## Start-up

`cmd/web/main.go`:

1. `HTTP_ADDR` (default `:8080`). With `-healthcheck` the binary probes `http://127.0.0.1:<port>/healthz` and exits 0 or 1 (the image is distroless, so
   the container health check runs the binary itself).
2. `KAFKA_BROKERS` set -> `remote.Start` (Kafka-backed backend, logs `backend: store over kafka`). Not set -> `mock.New()`
   (in-memory, logs `backend: in-memory mock`).
3. `web.New(backend, naturalearth.Countries)` builds the base map path from the embedded GeoJSON and parses the templates.
4. HTTP server timeouts: read header 5 s, read 10 s, write 20 s, idle 60 s. Graceful shutdown 5 s on SIGINT/SIGTERM.

`remote.Start` returns at once. It opens a producer, a `Listener` on `query.replies`, a `Listener` on `cohort.published`, a `Listener`
on `dictionary.changed`, and starts `warm`, which pings the store every 2 s until it answers so that the reply listener owns its partitions before the first
page needs data. **`web` serves pages even when Kafka or the store is down**; failed fetches return the last good data.

## Routes

| Method and path | Handler | Description |
|---|---|---|
| `GET /` | redirect | 303 to `/map` |
| `GET /map` | `mapPage` | Map tab: query panel, map, result list, selected cohort |
| `POST /agents/complete` | `completeDialog` | Complete dialog (v0.7): `Backend.CompleteDialog(conversation, editor)`; on success the cookie gets a new conversation id. Redirects to `/agents?dnotice=...#chat-end` |
| `GET /agents` | `agentsPage` | Agents tab: map with published cohorts, pending cohort candidates and pending connections, chat, unified review list |
| `POST /agents/chat` | `chat` | Sends the user's text to the agents (`Backend.Say(conversation, editor, text)`), sets the conversation cookie if missing, redirects to `/agents#chat-end`. Body limit 8 KB |
| `POST /agents/connections` | `findConnections` | Find connections (v0.7, interim): `cohort` (repeated, at least two) or `all=1`. Calls `Backend.FindConnections`, which publishes a `build_connections` job on `jobs.manual` and a hand-off line in the dialog |
| `POST /agents/connection-review` | `reviewConnection` | `id` and `action` = `approve` or `reject` of a connection candidate (`Backend.ReviewConnection`; the store refuses to accept while a cohort is not published, and the notice says so). Bad id or action gives 400. Redirects to `/agents?cnotice=...#review` |
| `POST /agents/connection-category` | `connCategory` | `slug`, `name`, `description`, `colour`, `directed`: adds a connection category (`Backend.SaveConnCategory`), redirects to `/agents#review` |
| `POST /agents/review` | `review` | `action` = `approve` (button Accept), `reject`, `delete`, `replace` or `merge` (all with `id` and `kind` = `cohort` or `connection`) or `approve_all` (with `min`, approves both cohort and connection candidates). `delete` calls `Backend.Delete(editor, target, id, true)` (`target` = `"cohort"` or `"connection"`). `replace` and `merge` (v0.7) call `Backend.ResolveDuplicate(id, replace)` for a cohort candidate that repeats a cohort; the store refuses `approve` for such a candidate. A bad id or unknown action gives 400. Redirects to `/agents#review` with a notice. Body limit 8 KB |
| `GET /map/edit` | `mapEditForm` | Edit window of the Map tab (v0.7, replaces `/edit`): the form of one row, `kind` = `category`, `entity`, `location`, `cohort` or `connection` (+ `sel` = cohort), `id` (slug for a category). 403 while editing is off |
| `POST /map/edit/{kind}/save` | `mapEditSave` | Saves what the window posted: 204 done, 422 the window again with the reason, 403 editing off; `category` calls `Backend.SaveCategory` |
| `POST /map/edit/{kind}/delete` | `mapEditDelete` | Deletes the row of the window: 204 done, 409 with the store's reason, 403 editing off; `category` calls `Backend.DeleteCategory` |
| `GET /map/snapshot/save` | `snapshotForm` | Save Snapshot window (v0.7): a form with the name (default: the UTC timestamp) and an optional description, plus the current filters. A request with header `X-Requested-With: fetch` gets only the dialog content, otherwise a full page |
| `POST /map/snapshot/save` | `snapshotSave` | Saves the snapshot (`Backend.SaveSnapshot`): 204 for the script, a redirect to the map for a plain form, 422 with the reason when the store refuses |
| `GET /map/snapshot/load` | `snapshotLoad` | Load Snapshot window: the list of saved snapshots (`Backend.Snapshots`), newest first; each row is a link to `/map?` plus its filters |
| `GET /healthz` | inline | `200 ok` (does **not** check Kafka or the store) |
| `GET /static/...` | file server | Embedded `app.js`, `map.js`, `gauge.js`, `style.css` |

Every page works with plain links and forms. The scripts only enhance (rule R1 of the specification).

## Map tab (`/map`)

Query parameters (`model.ParseQuery`):

| Parameter | Meaning |
|---|---|
| `f=1` | The category list was submitted; absent means every category selected |
| `cat` (repeated) | Selected category slugs |
| `ent`, `loc` (repeated) | Selected entity / place names; none selected means no filter |
| `cs`, `es`, `ls` | Search text of the category, entity and location lists |
| `from`, `to` | Year range, signed integers |
| `q` | Free text; every word must occur in title, entity, place or summary |
| `sel` | Id of the selected cohort (shows its card) |
| `csel` | Id of the selected connection |
| `hall=1` | Hide the lines of all connections (v0.7) |
| `hc` (repeated) | Connections whose state differs from `hall`: with `hall` absent they are hidden, with `hall=1` they are shown |

Page content (`pageData`):

* **Map**: an inline SVG. Matching cohorts become markers, drawn largest significance last so small markers stay clickable.
  Each marker links to `/map?...&sel=<id>`.
* **Facet lists** for categories, entities and locations. Counts are *faceted*: each list's counts ignore that list's own filter
  (`Skip` flags), so choosing one value does not zero the others. Entities and locations are ordered by count, then name.
* **Chips** for the active filters; each is a link that removes one filter.
* **Result list**: the first 200 matches ordered by year then significance.
* **Selected card**: if `sel` is not in the matches, `Backend.Cohort(id)` looks it up whatever its status.
* **Connection lines** (v0.7): every published connection whose two cohorts are on the map is drawn as a curved line in the colour of its category, with an arrowhead in the middle when it is one-way. A click on a line selects the connection. The state "hidden" lives in the URL (`hall`, `hc`), so it works without JavaScript and survives clicks on markers and rows.
* **Connections list** (v0.7): the connections of the selected cohort, or every published connection while none is selected. Each row has a colour swatch, the category and a **Hide** / **Show** link for its line; the bar above the list has **Hide all** and **Show all** and the count of lines shown.
* **Legend**: category swatches, the connection categories as short coloured lines, plus the dashed "Candidate (awaiting review)" swatch.

## Agents tab (`/agents`)

* Map: published cohorts matching the year range as solid markers, pending cohort candidates as hollow dashed markers (`?sel=`), and pending connection candidates as dashed lines (`?csel=`), each linking to the review entry.
* **Candidate object snippets** (below the map, replacing the Legend): five snippets — **Category**, **Location**, **Entity**, **From**, **To** — populated when a cohort candidate or connection candidate is selected, showing **New** or **Existing** badges (and **From** / **To** cohorts for a connection candidate).
* **Years (BCE &lt; 0)**: placed at the top of the right-hand side panel directly under the time gauge; only `from`/`to` of the query are used here.
* **Chat** (v0.6): the dialog with the AI agents of the agents container. The browser's conversation id is the cookie
  `chronomap_conversation` (a uuid made by `web`, `HttpOnly`, `SameSite=Lax`, 30 days; there is no login, D11).
  `Say` publishes `chat.message.v1` on `chat.messages` (see [Kafka messages](kafka-messages.md#chatmessagev1)); the
  concierge answers, hands research requests to the researcher and resolver or `build_connections` requests to the connector (v0.7, interim), and every step is a line in the same
  conversation. `Chat` reads the history from the store (`conversation` query), so it survives restarts and is shared
  between `web` instances. Rendering: person and agent messages and errors are bubbles; hand-offs ("concierge hands
  over to researcher") and LLM calls (model, tokens, latency) are small lines.
* **No JavaScript needed (R1)**: while the agents are probably still working (the last line is the person's, a hand-off
  or an LLM call, and is less than 3 minutes old) the page carries a `<meta http-equiv="refresh">` that reloads it
  every 4 seconds and returns to `#chat-end`. The text box is a `textarea`.
* If the agents container is not running or has no Gemini key the person sees an agent error line, not silence;
  a failed publish shows an error note in the chat.
* **Review list**: unified list of cohort and connection candidates (each carrying a **Cohort** or **Connection** badge) with confidence and status. Pending ones have Accept, Reject and Delete buttons (deleting an unpublished candidate cohort also removes newly auto-created `auto` entities/locations not used by any other cohort, while keeping existing ones); a bulk form approves all pending cohort and connection candidates with confidence at least `min` (default 0.8, invalid input falls back to 0.8) and shows a notice with the count.
  A cohort or connection candidate that repeats a published row (v0.7; `0007_duplicate_connections.sql`) is marked **already existed**, has a brown dashed border and a link
  "view the existing cohort #N" / "view the existing connection #N" (on the Map tab), and offers Replace, Reject and Delete instead of Accept (the Merge button was removed; the store still accepts `merge`).
  The bulk approval skips duplicate candidates. Replace cannot be undone.
* **Connections** (v0.7, interim): connection candidates proposed by the `connector` agent (triggered from the dialog or `/agents/connections`) appear in the unified **Review results** list and are drawn on the Agents map as dashed lines between published cohorts. When the user asks for connections on a specific topic (e.g. "Elisabeth 1"), the concierge passes `topic` to `connector`, which narrows the cohorts accordingly; default max proposals per job is 25 (cap 50). Accepted connections are drawn on the Map tab; rejected ones are dropped. Below the review list, a collapsible form adds a connection category (`POST /agents/connection-category`: slug, name, description, colour, directed). Note: the connections design is flagged for redesign.
* **Complete dialog** (v0.7): a button in the dialog header. The store marks the conversation as completed (its messages
  stay in the database) and the browser starts a new, empty conversation with the greeting. A completed dialog cannot be
  reopened from `web`; it can be read on the Agents tab of the [Command Centre](command-center.md).
* The dialog box is anchored to its newest line with CSS only (`flex-direction: column-reverse`), so it opens at the end.
* A badge on the tab shows the pending count (cohorts + connections).

## Map edit window (`/map/edit`, v0.7)

Replaces the v0.5 `/edit` tab (`edit.html` and `/edit/...` routes were removed in v0.7). Double-clicking any row in the five lists on the Map tab (categories, entities, locations, cohorts, connections of the selected cohort) opens a `<dialog>` form (`GET /map/edit`, `POST /map/edit/{kind}/save`, `POST /map/edit/{kind}/delete`) when **Edit Enabled** is on in the Command Centre.

* Every write stamps `EDITOR_ID` (default `local-editor`, no login per D11).
* A refused save re-renders the window with status 422 and the store's reason; a refused delete returns 409 with the reason.
* Cross-site POSTs are refused via an `Origin` check, and request bodies are capped at 64 KB.

## Snapshots (v0.7)

A snapshot is the set of filters of the Map tab at one moment: categories, entities, places, years, free text and the hidden connection lines. The selected cohort and the list searches (`cs`, `es`, `ls`) are not part of it (`model.SnapshotOf`).

* **Snapshot** button (Map tab): opens the dialog `snapwin` with the name (default the UTC timestamp, `2027-01-02 13:17:49 UTC` style) and a description. **Save** sends `snapshot.save.v1` through the store; the store refuses an unknown filter key, a name over 200 characters or a description over 2000.
* **Load Snapshot** button: opens a pop-up with all snapshots (name, time, description, a summary of the filters). A click on a row opens the Map with those filters.
* Without JavaScript both buttons are links to the full pages (rule R1).
* Snapshots cannot be edited or deleted from the web.

## Backends

| Method | `mock.Backend` | `remote.Backend` |
|---|---|---|
| `Categories` | 12 starter + 3 Russian categories | `query.run.v1` kind `categories`, cached 60 s |
| `Cohorts` | 75 seed cohorts (60 world + 15 Russian) plus approved candidates | kind `cohorts`, cached 30 s |
| `Cohort(id)` | looks in cohorts then candidates | kind `cohort` (not cached) |
| `Candidates` | pending/approved/rejected, newest first | kind `candidates`, cached 30 s, reversed, status mapped |
| `Chat(conv)` / `Say(conv, by, text)` | `Say` runs a pretend agent: matches a topic pool and queues candidates with confidence; the history is in memory | `Say` publishes `chat.message.v1`; `Chat` queries `conversation` and adds the person's not yet stored messages for up to 10 minutes |
| `Review` | changes the candidate's status; approved ones become published cohorts | `review.decide.v1` target `cohort`; clears caches |
| `ResolveDuplicate(id, replace)` | settles a candidate that repeats a cohort: `replace` overwrites that cohort, otherwise it is merged; the candidate is removed (0.7) | `review.decide.v1` target `cohort`, decision `replace` or `merge`; clears caches; returns the store's refusal as an error |
| `EditEnabled` | the switch of the mock (on) | store query `settings`, key `web.edit_enabled`, cached 3 s; no row = on (v0.7) |
| `SaveSnapshot` / `Snapshots` | keeps the snapshots in memory, newest first | command `snapshot.save.v1`; query kind `snapshots`, cached 10 s (the cache is cleared after a save) |
| `SaveCategory` / `DeleteCategory` | changes or removes the category in memory (a used one is refused) | `category.edit.v1` action `update` / `delete`; clears the category cache |
| `ApproveAbove` | approves pending candidates `>= min` (never one that repeats a cohort) | `review.decide.v1` target `cohorts_above`; returns `count` |

### Caching in `remote.Backend`

A generic `cache[T]` holds one value with a fetch time. The mutex is held **during** the fetch, so concurrent page loads wait for a
single request. A failed fetch returns the last good value (the zero value if nothing was ever fetched) and logs an error.
Events on `cohort.published` clear the cohort and candidate caches at once; events on `dictionary.changed` clear the entity,
location and cohort caches at once. The 30 s TTL is only a safety net for lost events.
After a review or manual edit command `web` clears the relevant caches itself without waiting for the event, so the next page already shows the decision.
Categories are not cleared by events (no category event exists); they expire after 60 s.

## Map rendering (`internal/mapsvg`)

* **Projection**: Equal Earth (Savric, Patterson, Jenny 2018) computed in Go (`Project(lon, lat)`), canvas 1000 x 487 user units.
* **Base map**: `BasePath` converts the embedded Natural Earth 110m country GeoJSON into one SVG path.
* **Markers**: `Shape` draws `circle` (default), `square`, `diamond`, `triangle`, `cross`, `star`. Radius = `4 + significance/25`.
  Published markers are filled with a white outline; pending candidates are white with a dashed coloured outline; the selected one gets a ring.
  The glyph names `swords`, `arrow` and `book` are allowed by the store but fall back to a circle.
* **Lines** (v0.7): `RenderLines` draws each connection as a quadratic arc bent by 18% of its length (so two lines between the same pair do not hide each other) with `vector-effect: non-scaling-stroke`, a wide transparent path as the click target, dashes while the connection waits for review, and a width of 3.5 when selected. A one-way line has an arrowhead, `<g class="pt arrow">`, which the script keeps the same size while zooming. Lines are drawn under the markers.
* Each marker is a `<g class="pt" data-x data-y transform=translate(...)>` so the script can keep it a constant size while zooming.
  The map has an `aria-label` and per-marker `<title>` tooltips.

## Front-end scripts (`internal/web/static`)

| File | Lines | Role |
|---|---|---|
| `app.js` | 62 | Live filtering of the three lists while typing (same folding rule as `model.Fold`); without it the **Find** button filters on the server |
| `map.js` | 225 | Wheel and button zoom (max 12x), drag to pan, double-click zoom, in-place page updates (fetch + swap) so the view survives filtering, hover highlighting between marker and row, zoom to a chosen row, `popstate` reload |
| `gauge.js` | 132 | Two-thumb **time gauge** in the header that mirrors the `from`/`to` boxes in both directions. Piecewise-linear scale from 20000 BCE to 2025: segments 20000-3000 BCE (step 100), 3000 BCE-1 (step 10), 1-1500 (step 5), 1500-2025 (step 1) so recent history is not crushed |

`style.css` is the single stylesheet. Note: `.js .query .actions { display: none; }` hides only the query panel's "Show me" button
when scripts run. Templates: `layout.html` (head, legend, foot), `panel.html`
(query panel), `map.html`, `agents.html`.

## Security headers

Set on every response by `Server.Handler`:

```text
Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'; form-action 'self'
X-Content-Type-Options: nosniff
Referrer-Policy: same-origin
Cache-Control: no-store            (only for /map, /agents and /edit*)
```

No inline scripts or styles are used, which the CSP requires. Templates use `html/template` (contextual escaping); the SVG and swatches
are built by `mapsvg`, which escapes titles and hrefs with `html.EscapeString`.

## Accessibility

Forms use real labels (`sr` class for screen-reader-only labels), lists are `fieldset`/`legend`, the map has an accessible name, the tab bar uses
`aria-current="page"`, and live regions mark the selected-cohort card. Everything is usable without a pointer-only gesture because markers are links.
