title: Web UI (pages, map, query panel, gauge, scripts)
group: container
order: 11
status: built Map (with edit window) and Agents tabs, query panel stage 1, gauge stage 1. Target features are marked "planned".
summary: What the user sees and how it behaves: layout, the Map tab, the query panel, the time gauge, the map interaction, the Agents tab, the legend and the rules for HTML and JavaScript. Belongs to the web container.
---
## Layout {#layout}

One page frame for the three tabs (`layout.html`):

```
+------------------------------------------------------------------------------+
| time gauge: from <earliest>                                  to <latest>      |  full width, first row
| [=====o=================================o========]  ticks: 20000 BCE ... 2025   |
+------------------------------------------------------------------------------+
| Chronomap   [ Map ] [ Agents (n) ]                                            |  header
+------------------------------------------+-----------------------------------+
|                                          |  side panel (rest of the width)     |
|   EARTH MAP (SVG)                        |  Map tab:    Query, Matching       |
|   zoom +  -  home                        |              cohorts, Connections  |
|   Candidate snippets (Agents tab)        |  Agents tab: Years, Dialog, Review |
|   Query filters (Map tab)                |              (cohorts+connections) |
+------------------------------------------+-----------------------------------+
```

- The gauge is the first row of the header and spans its whole width; the title and tabs sit below it. It exists on both tabs.
- The body is two columns: the map column and a side panel (0.7: the map is drawn 10% smaller than before and the side panel takes all the width the map leaves, about 418 px plus 10% of the map width; the results list and the editor lists are 10% taller). Both scroll on their own; the page itself does not.
- Under 900 px wide the columns stack, the page scrolls normally, and the lists get fixed maximum heights (results 50 vh, chat 320 px, candidates 480 px).
- The Agents tab shows a badge with the number of pending candidates (cohorts and connections). The tab order is Map, Agents.
- System fonts, one stylesheet, a light palette (`--accent #3b82d4`). Every colour is also carried by a glyph shape.

## Map tab {#map-tab}

Left: the map, the legend (collapsible `<details>`), and, after a click, a card with the selected cohort: title, category glyph and name, year, place, summary, entity, significance, source.

Right: the [query panel](web-ui#query-panel) and the list **Matching cohorts (N)**: a list sorted by year then significance, each row with glyph, title and year, linking to the cohort. It is as tall as its rows when there are few and is capped (about 190 to 340 px, following the window height) with its own scroll when there are many. The first 200 rows are shown; a note says so when more match. An empty result says "Nothing matches this selection" and links to the Agents tab.

## Query panel {#query-panel}

D19: stage 1 vocabulary. Top to bottom:

1. **Header** "Query" with a "Clear all" link.
2. **Years (BCE < 0)**: two number boxes, from and to, placeholders "from -3000" and "to 2025". First, because the gauge edits them. Empty means no limit.
3. **Chips** of active filters (categories, entities, locations, years, text); each chip has a link that removes that one filter.
4. **Categories** list: "N of M selected", a search box, "Select all shown" / "Clear shown", and a scrolling list of rows (checkbox, glyph, name, count).
5. **Entities** list: same pattern with a neutral dot instead of a glyph. None selected means all entities. Sorted by count, then name.
6. **Locations** list: the places of the cohorts (the `Place` field today, dictionary locations later), same pattern and same row layout as Entities. None selected means all locations. Sorted by count, then name.
7. **Text** box: free text over title, entity, place and summary.
8. **Show me** button. When scripts run this button is hidden, because every control already applies itself; without scripts it is the only way to apply the form.

Behaviour:

- Values inside one list are OR; different fields are AND.
- The three lists (categories, entities, locations) show the same fixed, scrollable height and the same row layout.
- Counts of each list ignore that list's own filter (faceted counts).
- Search in a list only shrinks the list. With scripts it shrinks while you type; without, the Find button searches on the server. Selections hidden by a search stay selected (kept as hidden inputs). The script does not send the search text, so the page does not reload pre-cut.
- Search folds case and "e with diaeresis" to "e"; Cyrillic works in all three lists and in the text box. There is no transliteration.
- The whole state is the URL ([query string](apis#query-params)), so views can be bookmarked.

Target (planned): dictionary picker with "Research this name", include-related switches, time bucket control, quality thresholds, geography filters, exclusions, compare, saved views, text query language.

## Time gauge {#gauge}

D18: stage 1. A two-thumb range slider that mirrors the Years boxes in both directions. It is built by `gauge.js` only when the boxes exist, so it appears on both tabs and the boxes work alone without it.

| Aspect | Behaviour |
|---|---|
| Position | Full-width first row of the header. |
| Reading | Above the rail: "from earliest" / "to latest", or "from 1500", "to 20 BCE" and so on. |
| Rail | A track with a filled part between the thumbs, 16 px thumbs, labelled ticks below: 20000 BCE, 3000 BCE, 1, 1500, 2025. |
| Scale | Piecewise linear over positions 0 to 1000, because the data runs from 17000 BCE and most of it is recent. Nodes: position 0 = 20000 BCE, 120 = 3000 BCE, 280 = year 1, 560 = 1500, 1000 = 2025. |
| Rounding | Coarse where the data is old, exact where it is recent: 100 years before 3000 BCE, 10 years to year 1, 5 years to 1500, 1 year after. There is no year 0. |
| Ends | The lowest position means "no lower limit" and the highest "no upper limit": the box is emptied, so the URL carries no `from` or `to`. |
| Thumbs | Cannot cross: moving one past the other drags it along. |
| Boxes to gauge | Typing a year, or opening a URL with `from` and `to`, moves the thumb. An empty or invalid box returns it to its end stop. |
| Gauge to boxes | Moving a thumb writes the box and fires the same `input` event typing would. |
| Map tab | `map.js` hears that event and re-runs the query after 250 ms, replacing map, list, chips and counts in place. |
| Agents tab | The page has no in-place update. Releasing a thumb, or committing a box, submits the small Years form and reloads the page with the new years; the map narrows to them. The Show button there is hidden when scripts run. |
| Accessibility | Each slider has `aria-label` ("Years from", "Years to") and `aria-valuetext`; the group is labelled "Time range". |
| Narrow screens | Same row, full width. |

Not built (target of the original design): the bucket ruler over about 700 buckets, density strip per query, jump buttons, play mode, "Go to year", year strip, era bands, shaded range, View Transitions. See [quality and roadmap](quality-roadmap#roadmap).

## Map interaction {#map-interaction}

By `map.js` on both tabs. Without scripts every marker and link is a plain link.

| Action | Result |
|---|---|
| Mouse wheel | Zoom toward the cursor, up to 12 times. |
| Double-click | Zoom in; with Shift zoom out. |
| Drag (when zoomed) | Pan; the view is kept inside the map. A drag that ends on a marker does not follow its link. |
| Buttons + , - , home | Zoom in, zoom out, reset. |
| Marker or result-row click (Map tab) | Select without a page load; a row also zooms to its marker (at least 4 times, centred). |
| Hover | A marker highlights its row and the row highlights its marker. |
| Zoom survives updates | The view stays when the query re-runs. Markers keep their screen size; borders stay thin. |

Markers: one glyph per category, colour from the category, size from significance. Candidates on the Agents tab are hollow and dashed. The selected marker has a ring.

## Snapshots {#snapshots}

(0.7, built.) A **snapshot** is the set of filters applied on the Map tab at one moment. Two buttons sit under the *Query* heading of the query panel, **Snapshot** and **Load Snapshot**, with a status line that says "Snapshot saved." after a save. Snapshots are stored in the database ([data model](data-model#snapshots)) and are listed in the Data tab of the [command-center](command-center).

- **Snapshot** opens the *Save snapshot* window (a `<dialog id="snapwin">`). It shows the filters in words ("categories: war · time: 500 BCE - 200 · text: silk") and two fields: **Name**, filled with the time of the save (`2027-01-02 13:41:07`, UTC) and free to change, and an optional **Description**. **Save** stores the snapshot; **Cancel** closes the window. The filters are those on the screen when the button is pressed: `map.js` reads the query form, not the address of the page, so a change that has not been run yet is still included. A name left empty is saved as the timestamp. A refusal (a name over 200 characters, a description over 2000) shows the window again with what was typed and the reason.
- **Load Snapshot** opens the *Load snapshot* window: the saved snapshots, newest first, each with its name, description, the filters in words, when and by whom it was saved, and a **Load** button. **Load** is a link to `/map?...` with the saved filters, so the Map tab comes back exactly as it was saved: the chips, the three lists, the years, the text search and the hidden connection lines. An empty list says so. **Close** closes the window.
- **What is in a snapshot:** the category, entity and location selections, the years, the text search and the connection lines that are hidden or shown. **What is not:** the text typed into the list searches, the selected cohort and the selected connection.
- **Without JavaScript** the two buttons are links to `/map/snapshot/save` and `/map/snapshot/load`, which render the same windows as pages (R1); a save redirects back to the Map tab with a note. The windows are fragments only when the request carries `X-Requested-With: fetch`.
- **Editing switch:** saving and loading a snapshot are not editing of the data and are not governed by Edit Enabled. Like the edit window, a save checks the `Origin` header (D11: no login).

## Edit tab (removed in 0.7) {#edit-tab}

> **Removed in 0.7:** The separate `/edit` tab (`edit.html`, `edit.go`, `/edit/...` routes) was removed in favour of the [edit window of the Map tab](web-ui#map-edit) (`GET /map/edit`, `POST /map/edit/{kind}/save|delete`). The section below is kept as history for 0.5-0.6.

The Edit tab has **the same layout as the Map tab**: the map and legend on the left, the [query panel](web-ui#query-panel) and the list **Matching cohorts (N)** on the right, the same filters and the same URL parameters. What differs:

- **The list and the map hold every cohort**, whatever its status, also one without a place on the map. A cohort that is not published carries its status (`needs review`, `draft`, `rejected`) in the list and a dashed marker. A pencil marks a row that a person edited.
- **Clicking a marker or a row selects the cohort** and opens its form in the **editor**, a panel under the map. A click is a normal page load (the script that updates the Map tab in place stands aside where the editor exists); the query in the URL is kept.
- **Editing as ...** in the editor header names the configured user id that will be stamped on every change (D27).

The editor has four sub-tabs, `Cohort`, `New cohort`, `Entities` and `Locations`; connections are edited from their cohort.

| Part | What the person can do |
|---|---|
| **Cohort** | Change title, summary, category, year, optional end year, significance, add a source URL, the main entity and main location (select lists), more entities and locations (check boxes) and link to create a missing entity or location first. The tag line reads "Last edited by hand: <id> at <time>" or "Not edited by hand". |
| **Connections** of the cohort | The list shows both ends, category, status and the edit tag; "Add a connection" opens the connection form. |
| **Connection** form | This cohort is the `from` or the `to` end; the other cohort (select list, rejected cohorts left out); direction (one way, both ways); category; description; effect; effect in the other direction (both ways only). A two-way link is stored once with the lower id first. Delete with a confirmation box. |
| **New cohort** | The same form, empty. Needs a title, summary, year, source URL, one entity and one location. It is published at once. |
| **Entities**, **Locations** | A searchable list (name, kind, number of cohorts, pencil and id of the last editor) and a form: name, kind, description (entity), start and end year (entity), longitude, latitude and precision (location), significance. Delete with a confirmation box. |

Rules of the forms:

- **Every form works without scripts** (R1): a plain `POST`, then a `303` back to the Edit tab with a green notice ("Saved cohort X (by local-editor)"). The query and the selection are carried in a hidden `back` field so the person returns to the same view.
- **A refusal is shown, not lost.** When the store answers `invalid`, `conflict` or `not_found`, the page is re-rendered with status 422 (409 for a delete), a red "Not saved: ..." line with the store's words, and the values the person typed. Examples: "cohort 7 already has this title and year; edit it instead of creating a second one", "entity 12 is used by 3 cohorts and 0 other rows; change or delete those first".
- **Delete asks twice.** The confirmation box must be ticked. A cohort with connections shows how many and offers a second box, "Delete its N connections too"; without it the store refuses. An entity or location that is in use shows the counts and **no delete button** (the count comes from the `usage` query; the store checks again).
- **Tag everywhere.** The tag (user id and UTC time) is on the cohort form, the connection form and list, the entity and location lists, and, as "Edited by ... at ..." on the Map tab card.
- **Scripts:** the Edit tab loads the same three scripts and adds none. `gauge.js` and `app.js` work as on the Map tab (list search, time gauge); `map.js` still gives zoom, pan, hover and the live query form, and leaves clicks to the page load.
- **Not here (planned, M10):** editing the category lists, merging rows, undoing a delete, a history of edits, picking a location by clicking the map (type longitude and latitude).

## Edit window of the Map tab {#map-edit}

(0.7, built.) On the Map tab a **double-click on any line** of the five lists opens a pop-up window that edits that row:

| List | Opens | Every field of the row |
|---|---|---|
| Categories | category | name, description, colour, glyph, order (the slug is fixed) |
| Entities | entity | name, kind, description, start year, end year, significance |
| Locations | location | name, kind, longitude, latitude, precision, significance |
| Cohorts | cohort | title, summary, category, year, to year, significance, source URL, main and further entities, main and further locations |
| Connections (of the selected cohort) | connection | which end the cohort is, direction, other cohort, category, description, effect, reverse effect |

The window has **three options**: *Save* (writes the row and reloads the page), *Cancel* (closes it, nothing changes) and *Delete* (asks "Delete ...?", then removes the row). A refused save comes back as the same window with what was typed and the reason in red; a refused delete shows the reason in the window. The rules are the store's, the same as on the Edit tab: a cohort with connections is deleted with them (the question names the number), an entity or a location that cohorts use is refused, a category that cohorts use is refused, and the category `other` cannot be deleted. Every change is stamped with the configured editor id ([D11](principles-goals#decisions)).

How it works: each list line carries `data-edit` (kind) and `data-key` (id, or slug for a category); an entity or location name without a dictionary row has no hook. `map.js` listens for `dblclick`, fetches `GET /map/edit?kind=...&id=...` (and `sel=<cohort>` for a connection) and shows the returned form in a `<dialog>`; Save posts to `POST /map/edit/{kind}/save` (`204` = done, `422` = the window again), Delete to `POST /map/edit/{kind}/delete` (`204` or `409` with the reason). Both posts have a 64 KB limit and the `Origin` check. Without scripts a double-click does nothing. The rows are loaded fresh on every window, so it never shows stale data.

**Edit Enabled.** The window and every write are governed by the switch on the Controls tab of the [command-center](command-center#settings). Off: the Map page carries no `data-edit` and no `<dialog>`, `GET /map/edit` and all `POST /map/edit/...` answer 403. Web asks the store for the setting (cached 3 s).

## Agents tab {#agent-console}

Today this tab is a stand-in for the Agent Console. With the store behind web, the candidates and the review decisions are real (stored in the database, `review.decide` commands), and since 0.6 the dialog talks to the real [agents](agents#roster) (concierge, researcher, resolver) over Kafka. Without `KAFKA_BROKERS` the mock agent answers. It already has the final structure:

- **Map**: published cohorts solid, pending cohort candidates dashed markers, pending connection candidates dashed lines; clicking a candidate marker, line, or review item selects it (`?sel=` for cohorts, `?csel=` for connections). There is no Legend on the Agents tab; instead, below the map sit five object snippets (**Category**, **Location**, **Entity**, **From**, **To**). Selecting a candidate populates the relevant snippets with **New** or **Existing** badges (and **From**/**To** cohorts for a connection candidate). At the top of the right-hand column, directly under the time gauge, the Years form (boxes plus the gauge above) narrows the map. The review list is not filtered by years.
- **Dialog with the AI agents** (0.6): a conversation per browser. The text box takes a question, a research request, or a request to find connections with no length limit (D22). A message goes to the topic `chat.messages`; the **concierge** answers it, hands a research job to the researcher, or (0.7, interim) hands a `build_connections` job to the connector. The list shows, in order: your messages (right, blue), each agent's words under its name (concierge, researcher, resolver, connector), **hand-offs** in a dashed grey line ("concierge -> researcher, Research Silk Road"), **model calls** in a dashed grey line ("asked gemini-3.5-flash-lite: researching Silk Road, 1 204 tokens, 3 200 ms") and **errors** in red (for example "no LLM API key is configured"). While the last line is yours, a hand-off or a model call, and is younger than 3 minutes, the page reloads itself every 4 s with `<meta http-equiv="refresh">` and says so; it needs no script (R1). The result of a research or connection job appears in the review list on the right as pending candidates. The conversation belongs to the browser through the cookie `chronomap_conversation` (a random id; HttpOnly, SameSite=Lax); it is stored by the store and survives a restart of web, so the dialog is still there afterwards. A message that could not be sent is shown as an error and not as sent. The list always ends on the **last record**: the box opens scrolled to the bottom and stays there as lines arrive. This is done in CSS (`.chatscroll` is a `column-reverse` flex box whose single child is the list), so it works without a script (R1). The button **Complete dialog** (D30) in the head of the panel posts to `/agents/complete`: the store marks the conversation completed (the messages stay in the database), web gives the browser a new conversation id in the cookie, and the dialog starts again with the greeting and a notice. If the store refuses, the old dialog stays and the notice says why. On the mock backend (no `KAFKA_BROKERS`) one canned agent answers and the conversation id is ignored.
- **Review results (N pending)**: unified list of cohort and connection candidates (each marked with a **Cohort** or **Connection** badge). A cohort candidate shows category, year, place, entity, job, summary, source and a confidence percentage; a connection candidate shows both cohort titles with an arrow (`->` or `<->`), category, description, effect and confidence. Pending items have three buttons: **Accept** (publishes it on the map), **Reject** (keeps the row with status `rejected`) and **Delete** (D30: removes the cohort or connection from the database for good, and for an unpublished generated cohort also cleans up any newly auto-created `auto` entities/locations not used by any other cohort while keeping existing ones; a notice says so); decided ones show their state. A cohort or connection candidate that repeats a published row already in the database (0.7; migration `0007_duplicate_connections.sql` for connections) is marked **already existed** with a link "view the existing cohort #N" or "view the existing connection #N" (on the Map tab); instead of Accept it has **Replace** (the existing row takes the candidate's content), besides Reject and Delete; the candidate is removed by Replace, and a notice says what happened. There is no Merge button (the store still accepts the `merge` decision). "Approve all" with a confidence threshold (90, 80, 70 or 50 percent) approves both cohort and connection candidates in bulk and shows a notice; it leaves duplicate candidates alone. Below the review list, a collapsible **Add a connection category** form posts to `/agents/connection-category`. Approved candidates appear on the Map tab.
- Posts redirect (303) back to the anchor of the chat or review; "Complete dialog" returns to `#chat-end`.

Target (planned): the full console of the original design (agent switches, budgets and the kill switch are not here but in the [command-center](command-center)): a job form with request types (research entity, location, decade, topic; fetch URL; paste text; fill gaps; re-check), common options, live progress through SSE with a meta-refresh fallback, pause, resume, cancel, review with edit and "pick candidate" for ambiguous matches, and "show on map" for one job's results.

## Legend {#legend}

A collapsible block under the map listing every category with its glyph, plus the entry for a candidate (hollow, dashed). It is generated from the active category list.

## Rules for HTML and JavaScript {#rules}

- **R1.** Every feature must work with JavaScript off, using links, forms, SVG and CSS. Scripts may only enhance. (Verified for the query panel with scripts disabled.)
- **R2.** (changed by D17) A few small plain scripts from our own origin, no framework, no build step, no inline script, no third-party code. Each has a size budget:

| Script | Purpose | Size | Budget |
|---|---|---|---|
| `app.js` | Live search in the three lists; drops the search text on submit; marks the page with the class `js`. | 2.4 KB | 3 KB (a test enforces it) |
| `map.js` | Zoom and pan, live query, selection, hover link; the edit window (double-click, 0.7). On the Edit tab it leaves clicks on markers and rows to the page load. | 13.7 KB | 14 KB |
| `gauge.js` | Time gauge. | 5.0 KB | 6 KB |

- **R3.** No third-party scripts or CDNs. System font stack.
- **R4.** Prefer platform features: `<details>`, `<dialog>`, `:has()`, CSS animations, SVG `<title>`, `loading="lazy"`.
- **R5.** htmx stays an option, deferred until measured.
- **R6.** A typical page under 300 KB gzip and the SVG map under 150 KB. **Today** the Map page is 234 KB and uncompressed, and the SVG is 148 KB, so this limit is reached ([quality](quality-roadmap#performance)).
- **R7.** The three scripts are loaded with `defer` on every page. Each script tests for the elements it needs and does nothing otherwise, so one `<script>` set serves both tabs.
- **R8.** CSS that hides a control because a script replaces it must be keyed to a class that the script itself sets, so the control stays when scripts are off. On the Map tab this is the class `js` on `<html>`, set by `app.js`. `app.js` returns early where the query form does not exist, so the class is **not** set on the Agents tab; there `gauge.js` sets `live` on the Years form, and `.timefilter.live .btn` hides its Show button.

## Assets {#assets}

Embedded in the binary from `internal/web/static/`: `style.css` (11 KB), `app.js`, `map.js`, `gauge.js`. Served from `/static/`. The favicon is a data URI.

## Presentation target (planned) {#target}

From the original design, still the direction: connections between cohorts (a list on the cohort card with the full description and effect on a detail page, one-way links with an arrowhead, two-way links without; [connections](data-model#connection-ui)), a historical-territories layer from `location_control`, routes as arcs, clustering, entity trace, wide-bucket markers drawn dashed with a "c." label, cohort and entity pages with mini-maps, a "decade summary" side panel, glyph library with swords, arrow and book, a category editor with a contrast check, WCAG 2.1 AA, internationalisation.
