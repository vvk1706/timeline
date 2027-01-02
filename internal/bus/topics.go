package bus

// Topic names (event-driven design, 2). They are created by kafka/create-topics.sh.
const (
	TopicJobsManual       = "jobs.manual"
	TopicJobsScheduled    = "jobs.scheduled"
	TopicJobControl       = "job.control"
	TopicStoreCommands    = "store.commands"
	TopicJobEvents        = "job.events"
	TopicCohortPublished  = "cohort.published"
	TopicDictionaryChange = "dictionary.changed"
	TopicAgentHeartbeat   = "agent.heartbeat"
	TopicQueryRequests    = "query.requests"
	TopicQueryReplies     = "query.replies"
	TopicCohortCandidates = "cohort.candidates" // researcher -> resolver: proposals by name, never ids
	TopicChatMessages     = "chat.messages"     // v0.6: the dialog between people and agents, and agent hand-offs
	TopicAgentLog         = "agent.log"         // v0.6: operational log lines of the agents
)

// Retry tiers of a consumed topic: <topic>.retry.1m|10m|1h, then <topic>.dlq.
var RetryTiers = []string{"1m", "10m", "1h"}

// RetryTopic is the topic of retry tier i (0 = 1m) of topic.
func RetryTopic(topic string, tier int) string { return topic + ".retry." + RetryTiers[tier] }

// DLQTopic is the dead-letter topic of topic.
func DLQTopic(topic string) string { return topic + ".dlq" }

// Message types, named <noun>.<verb>.v<N> (APIs, bus API).
const (
	// store.commands
	TypeCategoryEdit     = "category.edit.v1"
	TypeEntityUpsert     = "entity.upsert.v1"
	TypeLocationUpsert   = "location.upsert.v1"
	TypeCohortUpsert     = "cohort.upsert.v1"
	TypeConnectionUpsert = "connection.upsert.v1"
	TypeReviewDecide     = "review.decide.v1"
	TypeRawDocumentSave  = "raw_document.save.v1"
	TypeEntityDelete     = "entity.delete.v1"           // v0.5, manual
	TypeLocationDelete   = "location.delete.v1"         // v0.5, manual
	TypeCohortDelete     = "cohort.delete.v1"           // v0.5, manual
	TypeConnectionDelete = "connection.delete.v1"       // v0.5, manual
	TypeConversationDone = "conversation.complete.v1"   // v0.7: a person completes the dialog; web starts a new one
	TypeSettingSet       = "setting.set.v1"             // v0.7: the Command Centre sets a runtime setting (web.edit_enabled)
	TypeConnCategoryNew  = "connection.category.new.v1" // v0.7: a person adds a connection category (Agents tab)
	TypeSnapshotSave     = "snapshot.save.v1"           // v0.7: a person saves the filters of the Map tab as a snapshot

	// query.requests / query.replies
	TypeQueryRun      = "query.run.v1"
	TypeQueryReply    = "query.reply.v1"
	TypeCommandResult = "command.result.v1" // the store's answer to a command that asked for one

	// jobs.manual, job.events, agent.heartbeat
	TypeJobRequested = "job.requested.v1"
	TypeJobProgress  = "job.progress.v1"
	TypeJobWarning   = "job.warning.v1"
	TypeJobFinished  = "job.finished.v1"
	TypeHeartbeat    = "agent.heartbeat.v1"

	// chat.messages and agent.log (v0.6), both persisted by the store
	TypeChatMessage = "chat.message.v1"
	TypeAgentLog    = "agent.log.v1"

	// cohort.candidates (v0.6)
	TypeCohortCandidates = "cohort.candidates.v1"

	// events published by the store through the outbox
	TypeCohortPublished  = "cohort.published.v1"
	TypeConnectionChange = "connection.changed.v1" // travels on cohort.published
	TypeDictionaryChange = "dictionary.changed.v1"
)

// Query kinds of query.run.v1.
const (
	KindPing           = "ping"
	KindCategories     = "categories"
	KindCohorts        = "cohorts"    // published cohorts with a place, for the map
	KindCandidates     = "candidates" // cohorts waiting for review, and the decided ones
	KindCohort         = "cohort"     // one cohort of any status
	KindConnections    = "connections"
	KindCohortsAll     = "cohorts_all"           // v0.5: cohorts of every status, with or without a place
	KindEntities       = "entities"              // v0.5: dictionary rows for the Edit tab
	KindLocations      = "locations"             // v0.5
	KindConnCats       = "connection_categories" // v0.5
	KindConnectionsAll = "connections_all"       // v0.7: every connection of every status, for the map lines and the review list
	KindUsage          = "usage"                 // v0.5: what still points at a row
	KindConversation   = "conversation"          // v0.6: the messages of one conversation
	KindDialogs        = "dialogs"               // v0.7: every stored conversation, newest first (Command Centre)
	KindSettings       = "settings"              // v0.7: the setting table (web reads web.edit_enabled)
	KindConversations  = "conversations"         // v0.7: the conversation table, newest activity first (Command Centre)
	KindMessages       = "conversation_messages" // v0.7: the conversation_message table, newest first (Command Centre)
	KindAgentLogs      = "agent_logs"            // v0.7: the agent_log table, newest first (Command Centre)
	KindAgentUsage     = "agent_usage"           // v0.7: tokens consumed per agent (Command Centre)
	KindSnapshots      = "snapshots"             // v0.7: every snapshot, newest first (Map tab Load Snapshot, Command Centre Data tab)
)
