package bus

import (
	"encoding/json"
	"time"
)

// ---------------------------------------------------------------------------
// Commands on store.commands. Every command may set Envelope.ReplyTo (normally
// query.replies); the store then answers with command.result.v1 carrying the
// same correlation id. Without ReplyTo the command is fire and forget.
//
// Optional fields are pointers or nil slices: nil means "leave unchanged" on an
// update. Descriptions have no length limit (D22).
// ---------------------------------------------------------------------------

// CategoryEdit creates or changes a category (data model, 7).
//
//	Action  create   Slug, Name required; the rest defaulted
//	        update   change the given fields of Slug (rename, recolour, reorder)
//	        archive  hide from pickers; cohorts keep it
//	        restore  undo archive
//	        merge    move the cohorts of Slug to MergeInto and archive Slug
//	        delete   remove Slug for good (v0.7); refused while a cohort uses it
//	"other" can be neither archived, merged away nor deleted.
type CategoryEdit struct {
	Action      string  `json:"action"`
	Slug        string  `json:"slug"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Colour      *string `json:"colour,omitempty"` // #rrggbb
	Glyph       *string `json:"glyph,omitempty"`
	SortOrder   *int    `json:"sort_order,omitempty"`
	MergeInto   string  `json:"merge_into,omitempty"`
}

// ConnCategoryNew adds a connection category (v0.7). The slug is stable and used by the
// connection builder; the description is shown to it in its prompt.
type ConnCategoryNew struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Colour      string `json:"colour,omitempty"` // #rrggbb, default grey
	IsDirected  bool   `json:"is_directed,omitempty"`
}

// NameVariant is an alternative name with a validity period (D5).
type NameVariant struct {
	Name      string `json:"name"`
	Lang      string `json:"lang,omitempty"`
	ValidFrom *int   `json:"valid_from_year,omitempty"`
	ValidTo   *int   `json:"valid_to_year,omitempty"`
	Primary   bool   `json:"is_primary,omitempty"`
}

// Manual edits (v0.5). EditedBy on EntityUpsert, LocationUpsert, CohortUpsert
// and ConnectionUpsert marks the command as typed by a person and carries that
// person's id. The store then
//
//   - stamps the row with edited_by and edited_at (agents never set them);
//   - refuses a create that matches an existing row (conflict) instead of
//     merging into it: a person who asks for a new row wants a new row;
//   - on an update by ID replaces the fields of the Edit tab form (so an empty
//     optional field is cleared) and leaves every other column as it is.
//
// EntityUpsert creates or updates an entity row. It is matched by ID, then by
// WikidataID, then by Kind plus case-insensitive Name (plus StartYear when both
// rows have one). The result carries the id.
type EntityUpsert struct {
	ID             int64         `json:"id,omitempty"`
	Kind           string        `json:"kind"`
	Name           string        `json:"name"`
	Description    *string       `json:"description,omitempty"`
	WikidataID     *string       `json:"wikidata_id,omitempty"`
	WikipediaURL   *string       `json:"wikipedia_url,omitempty"`
	ImageURL       *string       `json:"image_url,omitempty"`
	StartYear      *int          `json:"start_year,omitempty"`
	EndYear        *int          `json:"end_year,omitempty"`
	HomeLocationID *int64        `json:"home_location_id,omitempty"`
	Significance   *int          `json:"significance,omitempty"`
	Status         string        `json:"status,omitempty"` // verified | auto | disputed
	Names          []NameVariant `json:"names,omitempty"`
	EditedBy       string        `json:"edited_by,omitempty"` // manual edit by this person (v0.5), see EditedBy below
}

// LocationUpsert creates or updates a location row, matched by ID, then by an
// authority id, then by Kind plus case-insensitive Name. A Lon/Lat pair sets a
// point geometry.
type LocationUpsert struct {
	ID           int64         `json:"id,omitempty"`
	Kind         string        `json:"kind"`
	Name         string        `json:"name"`
	Lon          *float64      `json:"lon,omitempty"`
	Lat          *float64      `json:"lat,omitempty"`
	Precision    string        `json:"precision,omitempty"` // exact | approximate | area
	ParentID     *int64        `json:"parent_id,omitempty"`
	GeonamesID   *int64        `json:"geonames_id,omitempty"`
	PleiadesID   *string       `json:"pleiades_id,omitempty"`
	WikidataID   *string       `json:"wikidata_id,omitempty"`
	Significance *int          `json:"significance,omitempty"`
	Status       string        `json:"status,omitempty"`
	Names        []NameVariant `json:"names,omitempty"`
	EditedBy     string        `json:"edited_by,omitempty"` // manual edit by this person (v0.5)
}

// EntityRef and LocationRef attach dictionary rows to a cohort (D1: ids only).
type EntityRef struct {
	ID   int64  `json:"id"`
	Role string `json:"role,omitempty"` // actor (default) | target | ruler | author | participant
}

// LocationRef is the "where" of a cohort.
type LocationRef struct {
	ID   int64  `json:"id"`
	Role string `json:"role,omitempty"` // where (default) | from | to | via | area
}

// SourceRef is the evidence of a cohort or a connection. A source is matched by
// URL.
type SourceRef struct {
	URL           string `json:"url"`
	Title         string `json:"title,omitempty"`
	Publisher     string `json:"publisher,omitempty"`
	License       string `json:"license,omitempty"`
	Quote         string `json:"quote,omitempty"`
	RawDocumentID string `json:"raw_document_id,omitempty"`
}

// CohortUpsert creates, merges or updates a cohort. With ID it updates that
// row. Without ID a near-duplicate (same title ignoring case, year within 1) is
// merged into: sources are unioned and the higher confidence wins.
//
// A new cohort needs at least one entity, one location and one source. On an
// update a nil slice leaves the links unchanged.
//
// Status empty applies the publish policy (agents, 4): confidence below 0.5 is
// rejected, otherwise needs_review; a cohort is published only when AutoPublish
// is set and confidence is at least 0.8 with two or more sources.
type CohortUpsert struct {
	ID               int64         `json:"id,omitempty"`
	Title            string        `json:"title"`
	Summary          string        `json:"summary"`
	Category         string        `json:"category"` // slug; unknown slugs are stored as "other"
	Tags             []string      `json:"tags,omitempty"`
	YearFrom         int           `json:"year_from"`
	YearTo           int           `json:"year_to"`
	MonthFrom        *int          `json:"month_from,omitempty"`
	DayFrom          *int          `json:"day_from,omitempty"`
	MonthTo          *int          `json:"month_to,omitempty"`
	DayTo            *int          `json:"day_to,omitempty"`
	Calendar         string        `json:"calendar,omitempty"` // gregorian | julian
	CalendarInferred bool          `json:"calendar_inferred,omitempty"`
	PrecisionFrom    string        `json:"precision_from,omitempty"`
	PrecisionTo      string        `json:"precision_to,omitempty"`
	DisplayDate      string        `json:"display_date,omitempty"`
	Significance     *int          `json:"significance,omitempty"`
	Confidence       float64       `json:"confidence"`
	Status           string        `json:"status,omitempty"` // draft | published | rejected | needs_review
	AutoPublish      bool          `json:"auto_publish,omitempty"`
	Generated        bool          `json:"generated,omitempty"` // proposed by an agent
	Entities         []EntityRef   `json:"entities,omitempty"`
	Locations        []LocationRef `json:"locations,omitempty"`
	Sources          []SourceRef   `json:"sources,omitempty"`
	EditedBy         string        `json:"edited_by,omitempty"` // manual edit by this person (v0.5)
}

// ConnectionUpsert creates or updates a connection between two cohorts (data
// model, 5). A two-way link is stored once with the lower id as from. The same
// pair and category exists once. A connection is published only when both ends
// are published.
type ConnectionUpsert struct {
	ID            int64       `json:"id,omitempty"`
	FromCohortID  int64       `json:"from_cohort_id"`
	ToCohortID    int64       `json:"to_cohort_id"`
	Direction     string      `json:"direction,omitempty"` // forward (default) | both
	Category      string      `json:"category"`            // connection_category slug
	Description   string      `json:"description"`
	Effect        string      `json:"effect"`
	EffectReverse *string     `json:"effect_reverse,omitempty"` // both only
	Status        string      `json:"status,omitempty"`         // default needs_review
	Confidence    float64     `json:"confidence,omitempty"`
	Generated     bool        `json:"generated,omitempty"`
	Sources       []SourceRef `json:"sources,omitempty"`
	EditedBy      string      `json:"edited_by,omitempty"` // manual edit by this person (v0.5)
}

// Review targets and decisions of review.decide.v1.
const (
	TargetCohort        = "cohort"
	TargetConnection    = "connection"
	TargetCohortsAbove  = "cohorts_above" // batch: every pending generated cohort with confidence >= MinConfidence
	DecisionApprove     = "approve"
	DecisionReject      = "reject"
	DecisionReplace     = "replace" // a candidate that repeats a cohort: its content replaces the existing cohort's (v0.7)
	DecisionMerge       = "merge"   // ... or its links and sources are added to the existing cohort, which keeps its text (v0.7)
	ActionCreate        = "create"
	ActionUpdate        = "update"
	ActionArchive       = "archive"
	ActionRestore       = "restore"
	ActionMerge         = "merge"
	ActionDelete        = "delete"
	StatusPublished     = "published"
	StatusNeedsReview   = "needs_review"
	StatusRejected      = "rejected"
	StatusDraft         = "draft"
	DirectionForward    = "forward"
	DirectionBoth       = "both"
	CandidatePending    = "pending"
	CandidateApproved   = "approved"
	CandidateRejected   = "rejected"
	ResultCodeInvalid   = "invalid"
	ResultCodeNotFound  = "not_found"
	ResultCodeConflict  = "conflict"
	ResultCodeDuplicate = "duplicate"
	ResultCodeInternal  = "internal"
)

// ReviewDecide approves or rejects a cohort or a connection, or approves a
// batch. Approved cohorts become published. Replace and merge apply to one
// candidate cohort that repeats an existing cohort (CohortView.DuplicateOf):
// either way the candidate is removed and the existing cohort keeps its id,
// status and connections.
type ReviewDecide struct {
	Target        string   `json:"target"`
	ID            int64    `json:"id,omitempty"`
	Decision      string   `json:"decision"`
	MinConfidence *float64 `json:"min_confidence,omitempty"` // cohorts_above
	Note          string   `json:"note,omitempty"`
}

// RowDelete is the payload of entity.delete, location.delete, cohort.delete and
// connection.delete (v0.5): remove one row on the request of a person.
//
// The store checks what still points at the row and refuses with "conflict"
// when something does: an entity or a location that cohorts use, a location
// with child places, a cohort that has connections. WithConnections lets a
// cohort delete take its connections along; it has no effect on the others.
type RowDelete struct {
	ID              int64  `json:"id"`
	EditedBy        string `json:"edited_by"`
	WithConnections bool   `json:"with_connections,omitempty"`
}

// ConversationComplete is the payload of conversation.complete.v1 (v0.7): the
// person finishes the dialog. The messages stay in conversation_message; the
// conversation is marked completed and web continues with a new conversation id.
// Completing twice changes nothing.
type ConversationComplete struct {
	ConversationID string `json:"conversation_id"`
	CompletedBy    string `json:"completed_by"`
}

// RawDocumentSave stores a cleaned document under its sha256 id; no effect if
// it exists. The store checks that ID is the sha256 of Body.
type RawDocumentSave struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Body        string `json:"body"`
	ContentType string `json:"content_type,omitempty"`
	HTTPStatus  int    `json:"http_status,omitempty"`
}

// CommandResult answers a command that set reply_to.
type CommandResult struct {
	OK        bool    `json:"ok"`
	Code      string  `json:"code,omitempty"`  // see ResultCode*
	Error     string  `json:"error,omitempty"` // human text when !OK
	Duplicate bool    `json:"duplicate,omitempty"`
	ID        int64   `json:"id,omitempty"`    // row created or changed
	IDs       []int64 `json:"ids,omitempty"`   // batch decisions
	Count     int     `json:"count,omitempty"` // rows affected by a batch
	Created   bool    `json:"created,omitempty"`
	// DuplicateOf is set when a created cohort repeats a cohort that is already
	// published: it waits for review beside it (v0.7).
	DuplicateOf int64 `json:"duplicate_of,omitempty"`
}

// ---------------------------------------------------------------------------
// Queries: query.run.v1 on query.requests, query.reply.v1 on query.replies.
// ---------------------------------------------------------------------------

// QueryRun asks the store to read. It is never SQL (G12): Kind selects a
// compiled query and Params are its typed arguments.
//
//	ping         no params; the hello round trip
//	categories   active categories, ordered
//	cohorts      published cohorts that have a place on the map
//	candidates   cohorts proposed by agents (pending, approved, rejected)
//	cohort       params {"id": n}, one cohort of any status
//	connections  params {"cohort_id": n, "published_only": bool}
//	entities     every entity row that has not been merged away (v0.5)
//	locations    every location row that has not been merged away (v0.5)
//	connection_categories  active connection categories (v0.5)
//	usage        params {"target": "entity|location|cohort|connection", "id": n}:
//	             what still points at a row, to check before a delete (v0.5)
//	conversation params {"id": "...", "limit": n}: the messages of one conversation (v0.6)
//	dialogs      no params; the completed dialogs, newest first (v0.7)
type QueryRun struct {
	Kind   string          `json:"kind"`
	Params json.RawMessage `json:"params,omitempty"`
	Offset int             `json:"offset,omitempty"` // first row of the page
	Limit  int             `json:"limit,omitempty"`  // default and cap 5000
}

// IDParams are the params of the cohort query.
type IDParams struct {
	ID int64 `json:"id"`
}

// ConnectionsParams are the params of the connections query.
type ConnectionsParams struct {
	CohortID      int64 `json:"cohort_id"`
	PublishedOnly bool  `json:"published_only,omitempty"`
}

// QueryReply is one page of an answer. A page is cut when it would exceed the
// 900 KB budget of a Kafka message (event-driven design, 5), so it may hold
// fewer rows than Limit; Next is the Offset of the following page, 0 when this
// was the last one.
type QueryReply struct {
	Kind   string          `json:"kind"`
	OK     bool            `json:"ok"`
	Code   string          `json:"code,omitempty"`
	Error  string          `json:"error,omitempty"`
	Offset int             `json:"offset"`
	Next   int             `json:"next,omitempty"`
	Total  int             `json:"total"`
	Items  json.RawMessage `json:"items,omitempty"`
}

// Row types carried in QueryReply.Items.

// CategoryView is one category.
type CategoryView struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Colour      string `json:"colour"`
	Glyph       string `json:"glyph"`
	Description string `json:"description,omitempty"` // v0.7
	SortOrder   int    `json:"sort_order,omitempty"`  // v0.7
}

// SettingEditEnabled is the key of the switch that allows editing in web
// (Command Centre, Controls tab). A missing row means on.
const SettingEditEnabled = "web.edit_enabled"

// SettingSet sets a runtime setting (v0.7). Value is any JSON value.
type SettingSet struct {
	Key      string          `json:"key"`
	Value    json.RawMessage `json:"value"`
	EditedBy string          `json:"edited_by"`
}

// SettingView is one row of the settings query.
type SettingView struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updated_at"`
	UpdatedBy string          `json:"updated_by,omitempty"`
}

// SnapshotSave saves the filters of the Map tab as a snapshot (v0.7). Filters holds the
// query of the Map tab as URL parameters (f, cat, ent, loc, from, to, q, hall, hc); the
// store refuses any other key. An empty Name becomes the timestamp of the save.
type SnapshotSave struct {
	Name        string              `json:"name,omitempty"`
	Description string              `json:"description,omitempty"`
	Filters     map[string][]string `json:"filters"`
	CreatedBy   string              `json:"created_by"`
}

// SnapshotKeys are the filter keys a snapshot may hold.
var SnapshotKeys = []string{"f", "cat", "ent", "loc", "from", "to", "q", "hall", "hc"}

// SnapshotView is one row of the snapshots query.
type SnapshotView struct {
	ID          int64               `json:"id"`
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	Filters     map[string][]string `json:"filters"`
	CreatedBy   string              `json:"created_by,omitempty"`
	CreatedAt   time.Time           `json:"created_at"`
}

// UsageParams are the params of the usage query.
type UsageParams struct {
	Target string `json:"target"` // entity | location | cohort | connection
	ID     int64  `json:"id"`
}

// CohortView is a cohort as the map needs it: the first entity, the first
// place with its point, the first year and the first source. The query kind
// cohort (one row) also fills Entities and Locations, all links with roles.
type CohortView struct {
	ID           int64         `json:"id"`
	Title        string        `json:"title"`
	Summary      string        `json:"summary"`
	Category     string        `json:"category"`
	Entity       string        `json:"entity"`
	Place        string        `json:"place"`
	Lon          float64       `json:"lon"`
	Lat          float64       `json:"lat"`
	Year         int           `json:"year"`
	Significance int           `json:"significance"`
	Source       string        `json:"source"`
	Status       string        `json:"status"`
	Confidence   float64       `json:"confidence"`
	Generated    bool          `json:"generated"`
	YearTo       int           `json:"year_to"`
	DuplicateOf  int64         `json:"duplicate_of,omitempty"` // v0.7: the cohort this candidate repeats
	EditedBy     string        `json:"edited_by,omitempty"`
	EditedAt     *time.Time    `json:"edited_at,omitempty"`
	Entities     []EntityRef   `json:"entities,omitempty"`
	Locations    []LocationRef `json:"locations,omitempty"`
}

// EntityView is one entity row for the Edit tab. Cohorts counts the cohorts
// that use it.
type EntityView struct {
	ID           int64      `json:"id"`
	Kind         string     `json:"kind"`
	Name         string     `json:"name"`
	Description  string     `json:"description,omitempty"`
	StartYear    *int       `json:"start_year,omitempty"`
	EndYear      *int       `json:"end_year,omitempty"`
	Significance int        `json:"significance"`
	Cohorts      int        `json:"cohorts"`
	Status       string     `json:"status,omitempty"`
	EditedBy     string     `json:"edited_by,omitempty"`
	EditedAt     *time.Time `json:"edited_at,omitempty"`
}

// LocationView is one location row for the Edit tab. Lon and Lat are the point
// (or the point on the surface of an area); HasGeo is false without geometry.
type LocationView struct {
	ID           int64      `json:"id"`
	Kind         string     `json:"kind"`
	Name         string     `json:"name"`
	Lon          float64    `json:"lon"`
	Lat          float64    `json:"lat"`
	HasGeo       bool       `json:"has_geo"`
	Precision    string     `json:"precision"`
	Significance int        `json:"significance"`
	Cohorts      int        `json:"cohorts"`
	Status       string     `json:"status,omitempty"`
	EditedBy     string     `json:"edited_by,omitempty"`
	EditedAt     *time.Time `json:"edited_at,omitempty"`
}

// ConnectionCategoryView is one connection category.
type ConnectionCategoryView struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"` // shown to the connection builder (v0.7)
	Colour      string `json:"colour"`
	IsDirected  bool   `json:"is_directed"`
}

// UsageView answers the usage query: Cohorts that use the row (entity,
// location), Connections that touch it (cohort; for an entity or a location
// those of the cohorts that use it), Children that depend on it (child places
// and entities whose home it is).
type UsageView struct {
	Cohorts     int `json:"cohorts"`
	Connections int `json:"connections"`
	Children    int `json:"children"`
}

// ConnectionView is one connection.
type ConnectionView struct {
	ID            int64      `json:"id"`
	FromCohortID  int64      `json:"from_cohort_id"`
	ToCohortID    int64      `json:"to_cohort_id"`
	FromTitle     string     `json:"from_title,omitempty"` // titles of the two ends, for lists
	ToTitle       string     `json:"to_title,omitempty"`
	Direction     string     `json:"direction"`
	Category      string     `json:"category"`
	Description   string     `json:"description"`
	Effect        string     `json:"effect"`
	EffectReverse string     `json:"effect_reverse,omitempty"`
	Status        string     `json:"status"`
	Confidence    float64    `json:"confidence"`
	Generated     bool       `json:"generated"`
	DuplicateOf   int64      `json:"duplicate_of,omitempty"`
	EditedBy      string     `json:"edited_by,omitempty"`
	EditedAt      *time.Time `json:"edited_at,omitempty"`
}

// ---------------------------------------------------------------------------
// Events published by the store through the outbox.
// ---------------------------------------------------------------------------

// CohortPublished is the payload of cohort.published.v1 (key = cohort id).
type CohortPublished struct {
	CohortID int64  `json:"cohort_id"`
	Status   string `json:"status"`
	Change   string `json:"change"`              // created | updated | reviewed | deleted
	EditedBy string `json:"edited_by,omitempty"` // the person, for a manual change
}

// ConnectionChanged is the payload of connection.changed.v1 (on cohort.published).
type ConnectionChanged struct {
	ConnectionID int64  `json:"connection_id"`
	FromCohortID int64  `json:"from_cohort_id"`
	ToCohortID   int64  `json:"to_cohort_id"`
	Status       string `json:"status"`
	Change       string `json:"change"` // created | updated | reviewed | deleted
	EditedBy     string `json:"edited_by,omitempty"`
}

// DictionaryChanged is the payload of dictionary.changed.v1 (key = row id).
type DictionaryChanged struct {
	Dictionary string `json:"dictionary"` // entity | location
	ID         int64  `json:"id"`
	Change     string `json:"change"` // created | updated | deleted
	EditedBy   string `json:"edited_by,omitempty"`
}

// JobRequested is the payload of job.requested.v1 on jobs.manual.
type JobRequested struct {
	Type   string          `json:"type"` // research_topic, ...
	Params json.RawMessage `json:"params,omitempty"`
	Origin string          `json:"origin"` // manual | scheduled | follow_up
}

// ---------------------------------------------------------------------------
// Conversation log and agent log (v0.6). Both travel as envelopes on their own
// topic and are persisted by the store (tables conversation_message and
// agent_log). The Kafka topic is the log; the database is its queryable copy.
// ---------------------------------------------------------------------------

// Sender kinds and message kinds of chat.message.v1.
const (
	SenderUser  = "user"
	SenderAgent = "agent"

	ChatMessageKind = "message" // said to the other side; shown as a bubble
	ChatHandoff     = "handoff" // one agent passes work to another
	ChatLLMCall     = "llm_call"
	ChatError       = "error" // an agent could not do what was asked; shown as a bubble

	LogDebug = "debug"
	LogInfo  = "info"
	LogWarn  = "warn"
	LogError = "error"
)

// ChatMessage is the payload of chat.message.v1 on chat.messages (key =
// conversation id). The envelope message_id is the idempotency key of the row.
// Content has no length limit (D22).
type ChatMessage struct {
	ConversationID   string          `json:"conversation_id"`
	SenderKind       string          `json:"sender_kind"`         // user | agent
	Sender           string          `json:"sender"`              // person id, or agent name such as "concierge"
	Recipient        string          `json:"recipient,omitempty"` // addressed party, empty = the other side of the dialog
	Kind             string          `json:"kind"`                // message | handoff | llm_call | error
	Content          string          `json:"content"`
	JobID            string          `json:"job_id,omitempty"`
	Model            string          `json:"model,omitempty"` // llm_call: the model that answered
	PromptTokens     int             `json:"prompt_tokens,omitempty"`
	CompletionTokens int             `json:"completion_tokens,omitempty"`
	LatencyMS        int             `json:"latency_ms,omitempty"`
	Data             json.RawMessage `json:"data,omitempty"`
}

// AgentLog is the payload of agent.log.v1 on agent.log (key = agent name).
type AgentLog struct {
	Level          string          `json:"level"` // debug | info | warn | error
	Agent          string          `json:"agent"` // concierge, researcher, runtime, ...
	Instance       string          `json:"instance,omitempty"`
	Event          string          `json:"event"` // short machine name: started, job.failed, llm.error
	Message        string          `json:"message"`
	ConversationID string          `json:"conversation_id,omitempty"`
	JobID          string          `json:"job_id,omitempty"`
	Data           json.RawMessage `json:"data,omitempty"`
}

// AgentHeartbeat is the payload of agent.heartbeat.v1.
type AgentHeartbeat struct {
	AgentID     string    `json:"agent_id"`
	Types       []string  `json:"types"`
	StartedAt   time.Time `json:"started_at"`
	Model       string    `json:"model,omitempty"`
	TokensToday int       `json:"tokens_today"`
}

// ConversationParams are the params of the conversation query: the last Limit
// messages of conversation ID, oldest first (Limit 0 = 200, at most 1000).
type ConversationParams struct {
	ID    string `json:"id"`
	Limit int    `json:"limit,omitempty"`
}

// ConversationMessageView is one stored message of a conversation, oldest first.
type ConversationMessageView struct {
	MessageID        string    `json:"message_id"`
	At               time.Time `json:"at"`
	SenderKind       string    `json:"sender_kind"`
	Sender           string    `json:"sender"`
	Recipient        string    `json:"recipient,omitempty"`
	Kind             string    `json:"kind"`
	Content          string    `json:"content"`
	JobID            string    `json:"job_id,omitempty"`
	Model            string    `json:"model,omitempty"`
	PromptTokens     int       `json:"prompt_tokens,omitempty"`
	CompletionTokens int       `json:"completion_tokens,omitempty"`
	LatencyMS        int       `json:"latency_ms,omitempty"`
}

// DialogView is one completed dialog in the list of the dialogs query (v0.7),
// newest completion first. Its messages are read with the conversation query.
type DialogView struct {
	ID          string    `json:"id"`
	StartedBy   string    `json:"started_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	CompletedAt time.Time `json:"completed_at"`
	CompletedBy string    `json:"completed_by,omitempty"`
	Messages    int       `json:"messages"`
	First       string    `json:"first,omitempty"` // start of the first message of the person
}

// ConversationRow is one row of the conversation table (query conversations, v0.7);
// CompletedAt is nil while the conversation is open.
type ConversationRow struct {
	ID            string     `json:"id"`
	StartedBy     string     `json:"started_by,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	LastMessageAt time.Time  `json:"last_message_at"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"`
	CompletedBy   string     `json:"completed_by,omitempty"`
}

// MessageRow is one row of the conversation_message table (query
// conversation_messages, v0.7). Content and Data are cut at 500 characters.
type MessageRow struct {
	ID               int64     `json:"id"`
	MessageID        string    `json:"message_id"`
	ConversationID   string    `json:"conversation_id"`
	At               time.Time `json:"at"`
	SenderKind       string    `json:"sender_kind"`
	Sender           string    `json:"sender"`
	Recipient        string    `json:"recipient,omitempty"`
	Kind             string    `json:"kind"`
	Content          string    `json:"content"`
	JobID            string    `json:"job_id,omitempty"`
	Model            string    `json:"model,omitempty"`
	PromptTokens     int       `json:"prompt_tokens,omitempty"`
	CompletionTokens int       `json:"completion_tokens,omitempty"`
	LatencyMS        int       `json:"latency_ms,omitempty"`
	Data             string    `json:"data,omitempty"`
}

// AgentLogRow is one row of the agent_log table (query agent_logs, v0.7). Message
// and Data are cut at 500 characters.
type AgentLogRow struct {
	ID             int64     `json:"id"`
	MessageID      string    `json:"message_id"`
	At             time.Time `json:"at"`
	Level          string    `json:"level"`
	Agent          string    `json:"agent"`
	Instance       string    `json:"instance,omitempty"`
	Event          string    `json:"event"`
	Message        string    `json:"message"`
	ConversationID string    `json:"conversation_id,omitempty"`
	JobID          string    `json:"job_id,omitempty"`
	Data           string    `json:"data,omitempty"`
}

// AgentUsageRow is the tokens one agent has consumed (query agent_usage, v0.7):
// all time, and since 00:00 UTC today.
type AgentUsageRow struct {
	Agent       string `json:"agent"`
	Tokens      int    `json:"tokens"`
	TokensToday int    `json:"tokens_today"`
}

// ---------------------------------------------------------------------------
// Research pipeline messages of the agents container (v0.6).
// ---------------------------------------------------------------------------

// JobResearchTopic is the JobRequested.Type the researcher agent handles.
const JobResearchTopic = "research_topic"

// ResearchParams are the Params of a job.requested.v1 of type research_topic.
type ResearchParams struct {
	Topic          string `json:"topic"`
	Message        string `json:"message,omitempty"`         // the person's own message; the proposals are written in its language
	ConversationID string `json:"conversation_id,omitempty"` // where the agents report back
	RequestedBy    string `json:"requested_by,omitempty"`
	MaxItems       int    `json:"max_items,omitempty"` // 0 = the researcher's default
}

// JobBuildConnections is the JobRequested.Type the connection builder agent handles (v0.7).
const JobBuildConnections = "build_connections"

// ConnectionParams are the Params of a job.requested.v1 of type build_connections: find
// connections between the cohorts in CohortIDs, or between all cohorts when All is set.
type ConnectionParams struct {
	CohortIDs      []int64 `json:"cohort_ids,omitempty"`
	All            bool    `json:"all,omitempty"`
	Topic          string  `json:"topic,omitempty"`           // optional user topic/filter to narrow cohorts
	ConversationID string  `json:"conversation_id,omitempty"` // where the agents report back
	RequestedBy    string  `json:"requested_by,omitempty"`
	MaxItems       int     `json:"max_items,omitempty"` // most connections proposed by the job; 0 = the agent's default
}

// JobEvent is the payload of job.progress.v1, job.warning.v1 and
// job.finished.v1 on job.events (key = job id).
type JobEvent struct {
	Level   string          `json:"level,omitempty"` // info | warn | error
	Step    string          `json:"step,omitempty"`  // research | resolve | ...
	Message string          `json:"message"`
	Status  string          `json:"status,omitempty"` // job.finished only: done | failed
	Data    json.RawMessage `json:"data,omitempty"`
}

// CandidatePlace is the "where" of a candidate: a name, and coordinates only
// when the model knows them.
type CandidatePlace struct {
	Name string   `json:"name"`
	Kind string   `json:"kind,omitempty"` // location_kind
	Lat  *float64 `json:"lat,omitempty"`
	Lon  *float64 `json:"lon,omitempty"`
}

// CandidateEntity is the "who" of a candidate.
type CandidateEntity struct {
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"` // entity_kind
}

// CandidateCohort is one proposal of the researcher. It carries names, never
// ids: the resolver turns them into dictionary ids through the store (agents,
// "The LLM produces names, never ids").
type CandidateCohort struct {
	Title       string          `json:"title"`
	Summary     string          `json:"summary"`
	Category    string          `json:"category"`
	Entity      CandidateEntity `json:"entity"`
	Place       CandidatePlace  `json:"place"`
	YearFrom    int             `json:"year_from"`
	YearTo      int             `json:"year_to"`
	MonthFrom   *int            `json:"month_from,omitempty"`
	DayFrom     *int            `json:"day_from,omitempty"`
	MonthTo     *int            `json:"month_to,omitempty"`
	DayTo       *int            `json:"day_to,omitempty"`
	Calendar    string          `json:"calendar,omitempty"` // julian | gregorian | "" (silent)
	Precision   string          `json:"precision,omitempty"`
	DisplayDate string          `json:"display_date,omitempty"` // as the model wrote it
	Confidence  float64         `json:"confidence"`
	SourceTitle string          `json:"source_title,omitempty"` // suggested reading, e.g. a Wikipedia article title
}

// CohortCandidates is the payload of cohort.candidates.v1 (key = job id): the
// whole result of one research job, so the resolver reports once.
type CohortCandidates struct {
	JobID          string            `json:"job_id"`
	ConversationID string            `json:"conversation_id,omitempty"`
	Topic          string            `json:"topic"`
	Model          string            `json:"model"`
	RequestedBy    string            `json:"requested_by,omitempty"`
	Candidates     []CandidateCohort `json:"candidates"`
}
