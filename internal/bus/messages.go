package bus

import "encoding/json"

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
//	"other" can be neither archived nor merged away.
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

// NameVariant is an alternative name with a validity period (D5).
type NameVariant struct {
	Name      string `json:"name"`
	Lang      string `json:"lang,omitempty"`
	ValidFrom *int   `json:"valid_from_year,omitempty"`
	ValidTo   *int   `json:"valid_to_year,omitempty"`
	Primary   bool   `json:"is_primary,omitempty"`
}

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
}

// Review targets and decisions of review.decide.v1.
const (
	TargetCohort        = "cohort"
	TargetConnection    = "connection"
	TargetCohortsAbove  = "cohorts_above" // batch: every pending generated cohort with confidence >= MinConfidence
	DecisionApprove     = "approve"
	DecisionReject      = "reject"
	ActionCreate        = "create"
	ActionUpdate        = "update"
	ActionArchive       = "archive"
	ActionRestore       = "restore"
	ActionMerge         = "merge"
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
// batch. Approved cohorts become published.
type ReviewDecide struct {
	Target        string   `json:"target"`
	ID            int64    `json:"id,omitempty"`
	Decision      string   `json:"decision"`
	MinConfidence *float64 `json:"min_confidence,omitempty"` // cohorts_above
	Note          string   `json:"note,omitempty"`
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
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Colour string `json:"colour"`
	Glyph  string `json:"glyph"`
}

// CohortView is a cohort as the map needs it: the first entity, the first
// place with its point, the first year and the first source.
type CohortView struct {
	ID           int64   `json:"id"`
	Title        string  `json:"title"`
	Summary      string  `json:"summary"`
	Category     string  `json:"category"`
	Entity       string  `json:"entity"`
	Place        string  `json:"place"`
	Lon          float64 `json:"lon"`
	Lat          float64 `json:"lat"`
	Year         int     `json:"year"`
	Significance int     `json:"significance"`
	Source       string  `json:"source"`
	Status       string  `json:"status"`
	Confidence   float64 `json:"confidence"`
	Generated    bool    `json:"generated"`
}

// ConnectionView is one connection.
type ConnectionView struct {
	ID            int64   `json:"id"`
	FromCohortID  int64   `json:"from_cohort_id"`
	ToCohortID    int64   `json:"to_cohort_id"`
	Direction     string  `json:"direction"`
	Category      string  `json:"category"`
	Description   string  `json:"description"`
	Effect        string  `json:"effect"`
	EffectReverse string  `json:"effect_reverse,omitempty"`
	Status        string  `json:"status"`
	Confidence    float64 `json:"confidence"`
	Generated     bool    `json:"generated"`
}

// ---------------------------------------------------------------------------
// Events published by the store through the outbox.
// ---------------------------------------------------------------------------

// CohortPublished is the payload of cohort.published.v1 (key = cohort id).
type CohortPublished struct {
	CohortID int64  `json:"cohort_id"`
	Status   string `json:"status"`
	Change   string `json:"change"` // created | updated | reviewed
}

// ConnectionChanged is the payload of connection.changed.v1 (on cohort.published).
type ConnectionChanged struct {
	ConnectionID int64  `json:"connection_id"`
	FromCohortID int64  `json:"from_cohort_id"`
	ToCohortID   int64  `json:"to_cohort_id"`
	Status       string `json:"status"`
	Change       string `json:"change"`
}

// DictionaryChanged is the payload of dictionary.changed.v1 (key = row id).
type DictionaryChanged struct {
	Dictionary string `json:"dictionary"` // entity | location
	ID         int64  `json:"id"`
	Change     string `json:"change"` // created | updated
}

// JobRequested is the payload of job.requested.v1 on jobs.manual.
type JobRequested struct {
	Type   string          `json:"type"` // research_topic, ...
	Params json.RawMessage `json:"params,omitempty"`
	Origin string          `json:"origin"` // manual | scheduled | follow_up
}
