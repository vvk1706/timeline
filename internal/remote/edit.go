package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"chronomap/internal/bus"
	"chronomap/internal/model"
)

// The Edit tab (v0.5). Reads are query kinds, writes are the upsert and delete
// commands with edited_by set to the person's id; the store stamps the rows.

func at(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// AllCohorts returns the cohorts of every status, with or without a place.
func (b *Backend) AllCohorts() []model.Cohort {
	return b.allCohorts.get(cohortTTL, b.log, "all cohorts", func() ([]model.Cohort, error) {
		var rows []bus.CohortView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindCohortsAll}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Cohort, len(rows))
		for i, r := range rows {
			out[i] = toCohort(r)
		}
		return out, nil
	})
}

// Entities returns the entity rows with the number of cohorts that use each.
func (b *Backend) Entities() []model.Entity {
	return b.ents.get(cohortTTL, b.log, "entities", func() ([]model.Entity, error) {
		var rows []bus.EntityView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindEntities}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Entity, len(rows))
		for i, r := range rows {
			out[i] = model.Entity{ID: int(r.ID), Kind: r.Kind, Name: r.Name, Description: r.Description,
				StartYear: r.StartYear, EndYear: r.EndYear, Significance: r.Significance, Cohorts: r.Cohorts,
				Status: r.Status, EditedBy: r.EditedBy, EditedAt: at(r.EditedAt)}
		}
		return out, nil
	})
}

// Locations returns the location rows with the number of cohorts that use each.
func (b *Backend) Locations() []model.Location {
	return b.locs.get(cohortTTL, b.log, "locations", func() ([]model.Location, error) {
		var rows []bus.LocationView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindLocations}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Location, len(rows))
		for i, r := range rows {
			out[i] = model.Location{ID: int(r.ID), Kind: r.Kind, Name: r.Name, Lon: r.Lon, Lat: r.Lat, HasGeo: r.HasGeo,
				Precision: r.Precision, Significance: r.Significance, Cohorts: r.Cohorts,
				Status: r.Status, EditedBy: r.EditedBy, EditedAt: at(r.EditedAt)}
		}
		return out, nil
	})
}

// ConnCategories returns the active connection categories.
func (b *Backend) ConnCategories() []model.ConnCategory {
	return b.connCats.get(categoryTTL, b.log, "connection categories", func() ([]model.ConnCategory, error) {
		var rows []bus.ConnectionCategoryView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindConnCats}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.ConnCategory, len(rows))
		for i, r := range rows {
			out[i] = model.ConnCategory{Slug: r.Slug, Name: r.Name, Description: r.Description, Colour: r.Colour, Directed: r.IsDirected}
		}
		return out, nil
	})
}

func toConnection(r bus.ConnectionView) model.Connection {
	return model.Connection{ID: int(r.ID), From: int(r.FromCohortID), To: int(r.ToCohortID),
		FromTitle: r.FromTitle, ToTitle: r.ToTitle, Direction: r.Direction, Category: r.Category,
		Description: r.Description, Effect: r.Effect, EffectReverse: r.EffectReverse, Status: r.Status,
		Confidence: r.Confidence, Generated: r.Generated, DuplicateOf: int(r.DuplicateOf), EditedBy: r.EditedBy, EditedAt: at(r.EditedAt)}
}

// Connections returns every connection that touches a cohort, whatever its status.
func (b *Backend) Connections(cohortID int) []model.Connection {
	params, _ := json.Marshal(bus.ConnectionsParams{CohortID: int64(cohortID)})
	var rows []bus.ConnectionView
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindConnections, Params: params}, &rows, queryTimeout); err != nil {
		b.log.Error("query connections", "cohort", cohortID, "err", err)
		return nil
	}
	out := make([]model.Connection, len(rows))
	for i, r := range rows {
		out[i] = toConnection(r)
	}
	return out
}

// AllConnections returns every connection of every status (v0.7): the map draws the
// published ones, the Agents tab lists the ones that wait for review.
func (b *Backend) AllConnections() []model.Connection {
	return b.allConns.get(cohortTTL, b.log, "all connections", func() ([]model.Connection, error) {
		var rows []bus.ConnectionView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindConnectionsAll}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Connection, len(rows))
		for i, r := range rows {
			out[i] = toConnection(r)
		}
		return out, nil
	})
}

// ReviewConnection accepts or rejects a connection candidate through the store. The
// store refuses to accept a connection whose cohorts are not both published.
func (b *Backend) ReviewConnection(id int, approve bool) error {
	d := bus.DecisionReject
	if approve {
		d = bus.DecisionApprove
	}
	_, err := b.req.Command(context.Background(), bus.TypeReviewDecide, bus.ReviewDecide{Target: bus.TargetConnection, ID: int64(id), Decision: d}, commandTimeout)
	if err != nil {
		b.log.Warn("review.decide connection "+d, "id", id, "err", err)
		return err
	}
	b.invalidateCohorts()
	return nil
}

// FindConnections asks the connection builder agent to look for connections between the
// cohorts in ids, or between all published cohorts, and to propose them as candidates.
// The job goes on jobs.manual; the agent reports in conversation conv.
func (b *Backend) FindConnections(conv, by string, ids []int, all bool) error {
	p := bus.ConnectionParams{All: all, ConversationID: conv, RequestedBy: by}
	for _, id := range ids {
		p.CohortIDs = append(p.CohortIDs, int64(id))
	}
	params, _ := json.Marshal(p)
	job, err := bus.NewEnvelope(b.name, bus.TypeJobRequested, bus.JobRequested{Type: bus.JobBuildConnections, Params: params, Origin: "manual"})
	if err != nil {
		return err
	}
	job.CorrelationID = job.MessageID
	job.JobID = job.MessageID
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	if err := b.pub.Publish(ctx, bus.TopicJobsManual, job.JobID, job); err != nil {
		b.log.Error("publish build_connections job", "err", err)
		return err
	}
	// the dialog shows the hand-over, and the Agents page keeps reloading while the agent works
	what := "all cohorts on the map"
	if !all {
		what = fmt.Sprintf("%d chosen cohorts", len(ids))
	}
	msg, err := bus.NewEnvelope(b.name, bus.TypeChatMessage, bus.ChatMessage{
		ConversationID: conv, SenderKind: bus.SenderAgent, Sender: b.name, Recipient: "connector", Kind: bus.ChatHandoff,
		JobID: job.JobID, Content: "Find connections among " + what,
	})
	if err == nil {
		ctx2, cancel2 := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel2()
		if err := b.pub.Publish(ctx2, bus.TopicChatMessages, conv, msg); err != nil {
			b.log.Warn("publish connections hand-over", "err", err)
		}
	}
	return nil
}

// SaveConnCategory adds a connection category.
func (b *Backend) SaveConnCategory(by string, c model.ConnCategory) error {
	_, err := b.command(bus.TypeConnCategoryNew, bus.ConnCategoryNew{Slug: c.Slug, Name: c.Name,
		Description: c.Description, Colour: c.Colour, IsDirected: c.Directed})
	b.connCats.clear()
	return err
}

// Usage asks the store what still points at a row.
func (b *Backend) Usage(target string, id int) model.Usage {
	params, _ := json.Marshal(bus.UsageParams{Target: target, ID: int64(id)})
	var rows []bus.UsageView
	if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindUsage, Params: params}, &rows, queryTimeout); err != nil || len(rows) == 0 {
		b.log.Error("query usage", "target", target, "id", id, "err", err)
		return model.Usage{}
	}
	return model.Usage{Cohorts: rows[0].Cohorts, Connections: rows[0].Connections, Children: rows[0].Children}
}

// command sends a write and returns the id of the row. The store's own words
// are returned as the error, so the page can tell the person why it was refused.
func (b *Backend) command(typ string, payload any) (int, error) {
	res, err := b.req.Command(context.Background(), typ, payload, commandTimeout)
	if err != nil {
		if res.Error != "" {
			err = errors.New(res.Error)
		}
		b.log.Warn("manual edit refused", "type", typ, "err", err)
		return 0, err
	}
	b.invalidateDictionary() // the next page must show the change, not wait for the event
	return int(res.ID), nil
}

// SaveEntity creates (ID 0) or updates an entity as the person by.
func (b *Backend) SaveEntity(by string, e model.Entity) (int, error) {
	u := bus.EntityUpsert{ID: int64(e.ID), Kind: e.Kind, Name: e.Name, Description: &e.Description,
		StartYear: e.StartYear, EndYear: e.EndYear, Significance: &e.Significance, EditedBy: by}
	return b.command(bus.TypeEntityUpsert, u)
}

// SaveLocation creates (ID 0) or updates a location as the person by.
func (b *Backend) SaveLocation(by string, l model.Location) (int, error) {
	u := bus.LocationUpsert{ID: int64(l.ID), Kind: l.Kind, Name: l.Name, Precision: l.Precision,
		Significance: &l.Significance, EditedBy: by}
	if l.HasGeo {
		u.Lon, u.Lat = &l.Lon, &l.Lat
	}
	return b.command(bus.TypeLocationUpsert, u)
}

// SaveCohort creates (ID 0) or updates a cohort as the person by. c.Source is
// the URL of a source to add.
func (b *Backend) SaveCohort(by string, c model.Cohort) (int, error) {
	yearTo := c.YearTo
	if yearTo == 0 {
		yearTo = c.Year
	}
	u := bus.CohortUpsert{ID: int64(c.ID), Title: c.Title, Summary: c.Summary, Category: c.Category,
		YearFrom: c.Year, YearTo: yearTo, Significance: &c.Significance, Confidence: 1, EditedBy: by}
	for _, e := range c.Entities {
		u.Entities = append(u.Entities, bus.EntityRef{ID: int64(e.ID), Role: e.Role})
	}
	for _, l := range c.Locations {
		u.Locations = append(u.Locations, bus.LocationRef{ID: int64(l.ID), Role: l.Role})
	}
	if c.Source != "" {
		u.Sources = []bus.SourceRef{{URL: c.Source}}
	}
	return b.command(bus.TypeCohortUpsert, u)
}

// SaveConnection creates (ID 0) or updates a connection as the person by.
func (b *Backend) SaveConnection(by string, k model.Connection) (int, error) {
	u := bus.ConnectionUpsert{ID: int64(k.ID), FromCohortID: int64(k.From), ToCohortID: int64(k.To), Direction: k.Direction,
		Category: k.Category, Description: k.Description, Effect: k.Effect, EditedBy: by}
	if k.Direction == bus.DirectionBoth && k.EffectReverse != "" {
		u.EffectReverse = &k.EffectReverse
	}
	return b.command(bus.TypeConnectionUpsert, u)
}

// Delete removes a row as the person by. target is entity, location, cohort or
// connection. withConnections only matters for a cohort.
func (b *Backend) Delete(by, target string, id int, withConnections bool) error {
	typ := map[string]string{"entity": bus.TypeEntityDelete, "location": bus.TypeLocationDelete,
		"cohort": bus.TypeCohortDelete, "connection": bus.TypeConnectionDelete}[target]
	if typ == "" {
		return errors.New("unknown row kind " + target)
	}
	_, err := b.command(typ, bus.RowDelete{ID: int64(id), EditedBy: by, WithConnections: withConnections})
	return err
}

// EditEnabled reports whether editing is switched on in the Command Centre
// (setting web.edit_enabled; no row means on). When the store cannot be asked,
// the last known answer stands.
func (b *Backend) EditEnabled() bool {
	return !b.editOff.get(settingTTL, b.log, "settings", func() (bool, error) {
		var rows []bus.SettingView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindSettings}, &rows, queryTimeout); err != nil {
			return false, err
		}
		for _, r := range rows {
			var on bool
			if r.Key == bus.SettingEditEnabled && json.Unmarshal(r.Value, &on) == nil {
				return !on, nil
			}
		}
		return false, nil
	})
}

// SaveCategory changes the name, description, colour, glyph and order of a category as the person by.
func (b *Backend) SaveCategory(by string, c model.Category) error {
	u := bus.CategoryEdit{Action: bus.ActionUpdate, Slug: c.Slug, Name: &c.Name, Description: &c.Description,
		Colour: &c.Colour, Glyph: &c.Glyph, SortOrder: &c.SortOrder}
	_, err := b.command(bus.TypeCategoryEdit, u)
	b.cats.clear()
	return err
}

// DeleteCategory removes a category that no cohort uses.
func (b *Backend) DeleteCategory(by, slug string) error {
	_, err := b.command(bus.TypeCategoryEdit, bus.CategoryEdit{Action: bus.ActionDelete, Slug: slug})
	b.cats.clear()
	return err
}

// SaveSnapshot stores the filters q as a snapshot as the person by (v0.7). An empty
// name becomes the timestamp of the save; the store does that.
func (b *Backend) SaveSnapshot(by, name, description string, q model.Query) (int, error) {
	s := model.SnapshotOf(q, name, description, by)
	id, err := b.command(bus.TypeSnapshotSave, bus.SnapshotSave{Name: s.Name, Description: s.Description, Filters: s.Filters, CreatedBy: by})
	b.snaps.clear()
	return id, err
}

// Snapshots lists every snapshot, newest first.
func (b *Backend) Snapshots() []model.Snapshot {
	return b.snaps.get(snapshotTTL, b.log, "snapshots", func() ([]model.Snapshot, error) {
		var rows []bus.SnapshotView
		if _, err := b.req.Query(context.Background(), bus.QueryRun{Kind: bus.KindSnapshots}, &rows, queryTimeout); err != nil {
			return nil, err
		}
		out := make([]model.Snapshot, len(rows))
		for i, r := range rows {
			out[i] = model.Snapshot{ID: int(r.ID), Name: r.Name, Description: r.Description,
				Filters: url.Values(r.Filters), CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}
		}
		return out, nil
	})
}
