# Data classes

All data types of the application, grouped by layer. Go has no classes; "data class" here means a `struct`
(or a named string/int type) that carries data. Field names, JSON names and rules are taken from the source.

```mermaid
flowchart LR
  subgraph bus["internal/bus (wire format, JSON)"]
    cmds["Command payloads<br/>CategoryEdit, EntityUpsert, LocationUpsert,<br/>CohortUpsert, ConnectionUpsert,<br/>ReviewDecide, ConversationComplete,<br/>RawDocumentSave"]
    parts["Parts<br/>NameVariant, EntityRef, LocationRef, SourceRef"]
    q["Query<br/>QueryRun, IDParams, ConnectionsParams, QueryReply"]
    rows["Row types<br/>CategoryView, CohortView, ConnectionView,<br/>DialogView, ConversationRow, MessageRow,<br/>AgentLogRow, AgentUsageRow"]
    ev["Events<br/>CohortPublished, ConnectionChanged,<br/>DictionaryChanged, JobRequested"]
    env["Envelope, CommandResult"]
  end
  subgraph model["internal/model (UI domain)"]
    mdl["Category, Cohort, Candidate,<br/>ChatMsg, Query"]
  end
  subgraph web["internal/web (view models)"]
    vm["pageData, facet, entFacet, listView,<br/>chip, legendItem, cohortRow, candRow"]
  end
  subgraph cc["internal/cc (Command Centre)"]
    ccm["EventRecord, DialogRecord, DialogMessage,<br/>AgentStatus, Backend"]
  end
  cmds --> parts
  env --> cmds
  env --> q
  env --> ev
  q --> rows
  rows -->|"remote.toCohort"| mdl
  mdl --> vm
  rows --> ccm
```

## 1. Wire format: `internal/bus`

### Envelope and results

| Type | File | Fields |
|---|---|---|
| `Envelope` | `envelope.go` | `MessageID`, `CorrelationID`, `CausationID`, `Type`, `SchemaVersion`, `CreatedAt`, `Producer`, `JobID`, `ReplyTo`, `Payload` (`json.RawMessage`). Full table in [Kafka messages](kafka-messages.md#envelope) |
| `CommandResult` | `messages.go` | `OK`, `Code`, `Error`, `Duplicate`, `ID`, `IDs`, `Count`, `Created`, `DuplicateOf` |
| `Producer` | `kafka.go` | Wraps a franz-go client; `Publish` blocks until acknowledged |
| `Consumer`, `ConsumerConfig` | `kafka.go` | Group consumer with retry/DLQ moves; config has `Brokers`, `Group`, `Topics`, `Retry`, `Handler`, `Mover`, `Logger` |
| `Listener` | `kafka.go` | Group-less reader that starts at the end of a topic |
| `Requester` | `request.go` | Request/reply helper with a map of waiters keyed by correlation id |

### Building blocks shared by commands

```go
type NameVariant struct {            // alternative name with a validity period
    Name      string `json:"name"`
    Lang      string `json:"lang,omitempty"`
    ValidFrom *int   `json:"valid_from_year,omitempty"`
    ValidTo   *int   `json:"valid_to_year,omitempty"`
    Primary   bool   `json:"is_primary,omitempty"`
}
type EntityRef   struct { ID int64; Role string }   // actor (default) | target | ruler | author | participant
type LocationRef struct { ID int64; Role string }   // where (default) | from | to | via | area
type SourceRef struct {
    URL, Title, Publisher, License, Quote, RawDocumentID string  // matched by URL
}
```

### Command payloads

| Struct | Message type | Key fields | Details |
|---|---|---|---|
| `CategoryEdit` | `category.edit.v1` | `Action`, `Slug`, `Name*`, `Description*`, `Colour*`, `Glyph*`, `SortOrder*`, `MergeInto` | [section](kafka-messages.md#categoryeditv1) |
| `EntityUpsert` | `entity.upsert.v1` | `ID`, `Kind`, `Name`, `Description*`, `WikidataID*`, `WikipediaURL*`, `ImageURL*`, `StartYear*`, `EndYear*`, `HomeLocationID*`, `Significance*`, `Status`, `Names[]`, `EditedBy` | [section](kafka-messages.md#entityupsertv1) |
| `LocationUpsert` | `location.upsert.v1` | `ID`, `Kind`, `Name`, `Lon*`, `Lat*`, `Precision`, `ParentID*`, `GeonamesID*`, `PleiadesID*`, `WikidataID*`, `Significance*`, `Status`, `Names[]`, `EditedBy` | [section](kafka-messages.md#locationupsertv1) |
| `CohortUpsert` | `cohort.upsert.v1` | `ID`, `Title`, `Summary`, `Category`, `Tags`, `YearFrom`, `YearTo`, month/day pointers, `Calendar`, `CalendarInferred`, `PrecisionFrom/To`, `DisplayDate`, `Significance*`, `Confidence`, `Status`, `AutoPublish`, `Generated`, `Entities[]`, `Locations[]`, `Sources[]`, `EditedBy` | [section](kafka-messages.md#cohortupsertv1) |
| `ConnectionUpsert` | `connection.upsert.v1` | `ID`, `FromCohortID`, `ToCohortID`, `Direction`, `Category`, `Description`, `Effect`, `EffectReverse*`, `Status`, `Confidence`, `Generated`, `Sources[]`, `EditedBy` | [section](kafka-messages.md#connectionupsertv1) |
| `RowDelete` | `*.delete.v1` | `ID`, `EditedBy`, `WithConnections` | [section](kafka-messages.md#entitydeletev1-locationdeletev1-cohortdeletev1-connectiondeletev1) |
| `ReviewDecide` | `review.decide.v1` | `Target`, `ID`, `Decision`, `MinConfidence*`, `Note` | [section](kafka-messages.md#reviewdecidev1) |
| `ConversationComplete` | `conversation.complete.v1` | `ConversationID`, `CompletedBy` (v0.7) | [section](kafka-messages.md#conversationcompletev1) |
| `RawDocumentSave` | `raw_document.save.v1` | `ID` (sha256), `URL`, `Body`, `ContentType`, `HTTPStatus` | [section](kafka-messages.md#raw_documentsavev1) |

`*` marks a pointer: `nil` means "leave unchanged" on an update.

Class diagram of the cohort command and its parts:

```mermaid
classDiagram
  class CohortUpsert {
    int64 ID
    string Title
    string Summary
    string Category
    string[] Tags
    int YearFrom
    int YearTo
    int* MonthFrom
    int* DayFrom
    int* MonthTo
    int* DayTo
    string Calendar
    bool CalendarInferred
    string PrecisionFrom
    string PrecisionTo
    string DisplayDate
    int* Significance
    float64 Confidence
    string Status
    bool AutoPublish
    bool Generated
  }
  class EntityRef {
    int64 ID
    string Role
  }
  class LocationRef {
    int64 ID
    string Role
  }
  class SourceRef {
    string URL
    string Title
    string Publisher
    string License
    string Quote
    string RawDocumentID
  }
  class EntityUpsert {
    int64 ID
    string Kind
    string Name
    string Status
  }
  class LocationUpsert {
    int64 ID
    string Kind
    string Name
    float64* Lon
    float64* Lat
    string Precision
  }
  class NameVariant {
    string Name
    string Lang
    int* ValidFrom
    int* ValidTo
    bool Primary
  }
  class ConnectionUpsert {
    int64 FromCohortID
    int64 ToCohortID
    string Direction
    string Category
    string Description
    string Effect
    string* EffectReverse
  }
  CohortUpsert "1" o-- "0..*" EntityRef
  CohortUpsert "1" o-- "0..*" LocationRef
  CohortUpsert "1" o-- "0..*" SourceRef
  ConnectionUpsert "1" o-- "0..*" SourceRef
  EntityUpsert "1" o-- "0..*" NameVariant
  LocationUpsert "1" o-- "0..*" NameVariant
  EntityRef ..> EntityUpsert : id refers to
  LocationRef ..> LocationUpsert : id refers to
```

### Query types

| Struct | Fields | Used for |
|---|---|---|
| `QueryRun` | `Kind`, `Params` (raw JSON), `Offset`, `Limit` | Request body of `query.run.v1` |
| `IDParams` | `ID` | Params of kind `cohort` |
| `ConnectionsParams` | `CohortID`, `PublishedOnly` | Params of kind `connections` |
| `UsageParams` | `Target`, `ID` | Params of kind `usage` (v0.5) |
| `QueryReply` | `Kind`, `OK`, `Code`, `Error`, `Offset`, `Next`, `Total`, `Items` (raw JSON) | Reply page |

### Row types (`QueryReply.Items`)

```go
type CategoryView struct { Slug, Name, Colour, Glyph string }

type CohortView struct {
    ID           int64
    Title        string
    Summary      string
    Category     string   // slug
    Entity       string   // first entity by ordinal
    Place        string   // first place that has a point
    Lon, Lat     float64  // ST_PointOnSurface of that place, 0 when none
    Year         int      // year_from
    Significance int
    Source       string   // title (or URL) of the first source
    Status       string
    Confidence   float64
    Generated    bool
    DuplicateOf  int64    // v0.7: the published cohort this candidate repeats, 0 = none
}

type ConnectionView struct {
    ID, FromCohortID, ToCohortID int64
    FromTitle, ToTitle string // end titles, for lists (v0.5)
    Direction     string   // forward | both
    Category      string   // slug
    Description, Effect string
    EffectReverse string   // omitted when empty
    Status        string
    Confidence    float64
    Generated     bool
    EditedBy      string
    EditedAt      *time.Time
}
```

Added in v0.5 for the Edit tab:

* `EntityView`: `ID`, `Kind`, `Name`, `Description`, `StartYear*`, `EndYear*`, `Significance`, `Cohorts`, `EditedBy`, `EditedAt*`
* `LocationView`: `ID`, `Kind`, `Name`, `Lon`, `Lat`, `HasGeo`, `Precision`, `Significance`, `Cohorts`, `EditedBy`, `EditedAt*`
* `ConnectionCategoryView`: `Slug`, `Name`, `Colour`, `IsDirected`
* `UsageView`: `Cohorts`, `Connections`, `Children`
* `CohortView` also carries `YearTo`, `EditedBy`, `EditedAt*`, `Entities[]` and `Locations[]` (the full link slices are populated on the single-row `cohort` query).

`CohortView` is deliberately flat: it holds what the map needs, not the full cohort. The store builds it with the
`cohortSelect` SQL (first entity, first located place, first year, first source).

Added in v0.7 for the dialogs and the Command Centre (all in `messages.go`):

| Struct | Fields | Query kind |
|---|---|---|
| `DialogView` | `ID`, `StartedBy`, `CreatedAt`, `CompletedAt`, `CompletedBy`, `Messages`, `First` | `dialogs` |
| `ConversationRow` | `ID`, `StartedBy`, `CreatedAt`, `LastMessageAt`, `CompletedAt*`, `CompletedBy` | `conversations` |
| `MessageRow` | `ID`, `MessageID`, `ConversationID`, `At`, `SenderKind`, `Sender`, `Recipient`, `Kind`, `Content`, `JobID`, `Model`, `PromptTokens`, `CompletionTokens`, `LatencyMS`, `Data` (`Content` and `Data` cut at 500 characters) | `conversation_messages` |
| `AgentLogRow` | `ID`, `MessageID`, `At`, `Level`, `Agent`, `Instance`, `Event`, `Message`, `ConversationID`, `JobID`, `Data` (`Message` and `Data` cut at 500 characters) | `agent_logs` |
| `AgentUsageRow` | `Agent`, `Tokens`, `TokensToday` | `agent_usage` |

### Event payloads

| Struct | Fields | Type | Topic |
|---|---|---|---|
| `CohortPublished` | `CohortID`, `Status`, `Change` | `cohort.published.v1` | `cohort.published` |
| `ConnectionChanged` | `ConnectionID`, `FromCohortID`, `ToCohortID`, `Status`, `Change` | `connection.changed.v1` | `cohort.published` |
| `DictionaryChanged` | `Dictionary`, `ID`, `Change` | `dictionary.changed.v1` | `dictionary.changed` |
| `JobRequested` | `Type`, `Params`, `Origin` | `job.requested.v1` | `jobs.manual` |

`CommandResult` also carries `DuplicateOf` (v0.7): the id of the published cohort that a newly created candidate repeats.

### Conversation, agent and research payloads (v0.6)

| Struct | Fields | Type | Topic |
|---|---|---|---|
| `ChatMessage` | `ConversationID`, `SenderKind`, `Sender`, `Recipient`, `Kind`, `Content`, `JobID`, `Model`, `PromptTokens`, `CompletionTokens`, `LatencyMS`, `Data` | `chat.message.v1` | `chat.messages` |
| `AgentLog` | `Level`, `Agent`, `Instance`, `Event`, `Message`, `ConversationID`, `JobID`, `Data` | `agent.log.v1` | `agent.log` |
| `AgentHeartbeat` | `AgentID`, `Types`, `StartedAt`, `Model`, `TokensToday` | `agent.heartbeat.v1` | `agent.heartbeat` |
| `ResearchParams` | `Topic`, `Message`, `ConversationID`, `RequestedBy`, `MaxItems` | in `JobRequested.Params` | `jobs.manual` |
| `JobEvent` | `Level`, `Step`, `Message`, `Status`, `Data` | `job.progress/warning/finished.v1` | `job.events` |
| `CohortCandidates` | `JobID`, `ConversationID`, `Topic`, `Model`, `RequestedBy`, `Candidates[]` | `cohort.candidates.v1` | `cohort.candidates` |
| `CandidateCohort` | `Title`, `Summary`, `Category`, `Entity`, `Place`, years, optional month/day, `Calendar`, `Precision`, `DisplayDate`, `Confidence`, `SourceTitle` | element of `Candidates` | |
| `CandidateEntity`, `CandidatePlace` | `Name`, `Kind` (place: optional `Lat`, `Lon`) | names, never ids | |
| `ConversationParams` | `ID`, `Limit` | params of query `conversation` | `query.requests` |
| `ConversationMessageView` | `MessageID`, `At`, `SenderKind`, `Sender`, `Recipient`, `Kind`, `Content`, `JobID`, `Model`, tokens, `LatencyMS` | item of the reply | `query.replies` |

### Agent runtime types: `internal/agents`, `internal/llm`

| Type | Purpose |
|---|---|
| `llm.Client` | Interface: one structured call to a model, returns text plus token counts |
| `llm.Gemini` (`GeminiConfig`) | `Client` for the Gemini REST API (`generateContent`, `x-goog-api-key`, `responseJsonSchema`) |
| `llm.Budget` | Daily token budget; a call over budget fails before it is sent |
| `agents.Env` | What every agent shares: publisher, requester to the store, LLM client, token budget, log, instance name |
| `agents.Agent` | `Name`, `Topic`, `Retry`, `Handle`: one consumer of the roster |
| `agents.Runtime` | Starts one consumer group per agent (plus retry tiers) and the heartbeat |
| `agents.Log` | Publishes `agent.log.v1`; falls back to stderr when Kafka is unreachable |

### Command Centre types: `internal/cc` (v0.7)

| Type | Purpose |
|---|---|
| `Backend` | Interface of the pages: `Entities`, `Locations`, `Cohorts`, `Connections`, `Events`, `Dialogs`, `Dialog(id)`, `Agents`, `Conversations`, `Messages`, `AgentLogs` |
| `EventRecord` | One Kafka message seen by the listener: `ID`, `Topic`, `Producer`, `Type`, `Timestamp`, `Payload` (indented JSON text) |
| `DialogRecord` | One completed dialog: `ID`, `StartedBy`, `CreatedAt`, `CompletedAt`, `CompletedBy`, `Messages`, `First` |
| `DialogMessage` | One line of a dialog: `At`, `SenderKind`, `Sender`, `Recipient`, `Kind`, `Content`, `Model`, `Tokens`, `LatencyMS` |
| `AgentStatus` | One agent indicator: `Name`, `Online`, `LastSeen`, `Instance`, `Model`, `Tokens`, `TokensToday` |
| `RemoteBackend`, `MockBackend` | The Kafka-backed and the in-memory `Backend`. See [Command Centre](command-center.md) |

### Constants (`messages.go`, `topics.go`)

| Group | Values |
|---|---|
| Review targets | `cohort`, `connection`, `cohorts_above` |
| Decisions | `approve`, `reject`, `replace`, `merge` (the last two v0.7, for a candidate that repeats a cohort) |
| Category actions | `create`, `update`, `archive`, `restore`, `merge` |
| Statuses | `published`, `needs_review`, `rejected`, `draft` |
| Directions | `forward`, `both` |
| Candidate states (UI) | `pending`, `approved`, `rejected` |
| Result codes | `invalid`, `not_found`, `conflict`, `duplicate`, `internal` |
| Query kinds | `ping`, `categories`, `cohorts`, `cohorts_all`, `candidates`, `cohort`, `connections`, `entities`, `locations`, `connection_categories`, `usage`, `conversation`, `dialogs`, `conversations`, `conversation_messages`, `agent_logs`, `agent_usage` |
| Chat (v0.6) | sender kinds `user`, `agent`; message kinds `message`, `handoff`, `llm_call`, `error`; log levels `debug`, `info`, `warn`, `error` |
| Retry tiers | `1m`, `10m`, `1h` (delays 1 minute, 10 minutes, 1 hour) |

---

## 2. UI domain: `internal/model`

These are the types the pages work with. They are smaller than the bus rows and use plain Go `int` ids.

### `Category`

| Field | Type | Meaning |
|---|---|---|
| `Slug` | string | Stable id used in URLs |
| `Name` | string | Display name |
| `Colour` | string | `#rrggbb` |
| `Glyph` | string | `circle square diamond triangle cross star` are drawn by `mapsvg`; the database also allows `swords arrow book`, which `mapsvg.Shape` draws as a circle |

`StarterCategories()` returns 12: politics, war, science, technology, art, religion, economy, exploration, migration,
disaster, society, other. (The database seeds the same slugs with slightly different colours and glyphs.)

### `Cohort`

| Field | Type | Meaning |
|---|---|---|
| `ID` | int | |
| `Title` | string | |
| `Entity` | string | Name of the first entity (the *who*) |
| `Place` | string | Name of the first place (the *where*) |
| `Summary` | string | |
| `Category` | string | Category slug |
| `Lon`, `Lat` | float64 | Marker position, degrees |
| `Year` | int | Signed; `FormatYear(-44)` = `"44 BCE"` |
| `Significance` | int | 0..100, drives marker size (`4 + significance/25`) |
| `Source` | string | Name of the first source |

### Edit-tab domain types (v0.5)

Added in `internal/model`: `Ref` (`ID`, `Role`), `Entity`, `Location`, `Connection`, `ConnCategory`, `Usage`, and kind/precision
lists (`EntityKinds`, `LocationKinds`, `Precisions`). `Cohort` also gained `YearTo`, `Status`, `EditedBy`, `EditedAt`, `Entities[]`
and `Locations[]`.

### `Candidate`

`Cohort` (embedded) + `Confidence float64`, `Status string` (`pending`, `approved`, `rejected`), `Job int`,
`DuplicateOf int` (v0.7: id of the cohort this candidate repeats, 0 = none).
`remote.Backend` maps database statuses: `published` -> `approved`, `rejected` -> `rejected`, everything else
(`needs_review`, `draft`) -> `pending`. `Job` is only filled by the mock.

### `ChatMsg`

`From` (`user` or `agent`), `Text`, `At time.Time`, `Job int` (0 = none: the mock only). Since v0.6 the chat is
**no longer kept in `web`**: `remote.Backend.Chat` reads it from the store (`conversation` query) and shows the
person's own not yet stored messages for up to 10 minutes. Fields filled from the agents container: `Agent`
(`concierge`, `researcher`, `resolver`), `Kind` (`message`, `handoff`, `llm_call`, `error`), `To` (hand-off target),
`JobID`, `Model`, `Tokens` and `LatencyMS` (LLM calls).

### `Query`

The state of the query panel. It lives in the URL, so every view is a link.

| Field | URL parameter | Meaning |
|---|---|---|
| `Submitted` | `f=1` | False = panel untouched = every category selected |
| `Cats` | `cat` (repeated) | Selected category slugs, used when `Submitted` |
| `Ents` | `ent` (repeated) | Selected entity names; empty = no filter |
| `Locs` | `loc` (repeated) | Selected place names; empty = no filter |
| `CatSearch`, `EntSearch`, `LocSearch` | `cs`, `es`, `ls` | Text typed into the list searches |
| `From`, `To`, `HasFrom`, `HasTo` | `from`, `to` | Year range; absent = no limit |
| `Text` | `q` | Free text, every word must occur |

Methods: `ParseQuery(url.Values)`, `Values()`, `Link(sel)`, `Clone()`, `Active()`, `CatSelected/EntSelected/LocSelected`,
`Match(cohort, skip)`, `Filter(all)`.

Matching rules (`Match`): values inside one field are OR, fields are AND. Free text and list searches use `Fold`: lower
case and `ё` = `е`, so "Петр" finds "Пётр". `Skip` flags (`SkipCats`, `SkipEnts`, `SkipLocs`) leave one filter out, which
the facet counts need: a list's counts must ignore that list's own filter. `Filter` orders results by year, then by
significance descending.

---

## 3. Web view models: `internal/web`

Unexported structs that the templates render.

| Struct | Purpose |
|---|---|
| `pageData` | Everything a template may use: tab, map SVG, `Query`, facets, lists, chips, rows, selected cohort, legend, chat, candidates, pending count, notice |
| `facet` | One category row: `Category`, `Count`, `Checked`, `Swatch` (inline SVG) |
| `entFacet` | One entity or place row: `Name`, `Count`, `Checked` |
| `listView` | State of a query list: `Search`, `Shown`, `Total`, `Selected`, `AllHref`, `NoneHref` |
| `chip` | An active-filter chip: `Label`, `Href` that removes the filter |
| `legendItem` | `Name`, `Swatch` |
| `cohortRow` | `Cohort` + `CatName`, `Swatch`, `Href`, `Sel` |
| `candRow` | `Candidate` + `CatName`, `Swatch`, `Href`, `Sel` |

`mapsvg.Marker`: `Lon`, `Lat`, `Colour`, `Glyph`, `Title` (tooltip), `Href`, `Pending` (hollow, dashed outline),
`Selected` (ring), `Size` (radius, 0 = 5).

---

## 4. Mapping between layers

```mermaid
flowchart LR
  db[("SQL rows")] -->|"store.queryCohorts"| cv["bus.CohortView"]
  cv -->|"remote.toCohort"| c["model.Cohort"]
  cv -->|"status mapping"| cand["model.Candidate"]
  c -->|"web.marker"| mk["mapsvg.Marker"]
  c -->|"web.mapPage"| row["cohortRow"]
  cand --> crow["candRow"]
```

| From | To | Where | Loss |
|---|---|---|---|
| `CohortView` | `model.Cohort` | `remote.toCohort` | Drops `Status`, `Confidence`, `Generated` (kept separately for candidates); `ID` narrowed to `int` |
| `CohortView` | `model.Candidate` | `remote.Candidates` | Status mapped to pending/approved/rejected; list is reversed (newest id first) |
| `CategoryView` | `model.Category` | `remote.Categories` | none |
| `CohortUpsert` | database rows | `store.cohortUpsert` | `AutoPublish` is not stored; `Status` may be replaced by the publish policy |

Fields that exist in the database or in command payloads but are **not** visible to the UI today: tags, month/day,
calendar, precision, display date, multiple entities/locations/sources per cohort, entity and location details, and
connections (the `connections` query exists and is tested but no page shows connections yet).
