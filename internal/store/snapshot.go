package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"chronomap/internal/bus"
)

// snapshotSave stores the filters of the Map tab under a name (v0.7). An empty
// name becomes the timestamp of the save. Only the known filter keys are kept
// out of the text the person typed; an unknown key is refused.
func (s *Store) snapshotSave(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var c bus.SnapshotSave
	if err := decode(env, &c); err != nil {
		return bus.CommandResult{}, err
	}
	c.Name = strings.TrimSpace(c.Name)
	c.Description = strings.TrimSpace(c.Description)
	if c.Name == "" {
		c.Name = time.Now().UTC().Format("2006-01-02 15:04:05")
	}
	if utf8.RuneCountInString(c.Name) > 200 {
		return bus.CommandResult{}, invalid("the snapshot name is longer than 200 characters")
	}
	if utf8.RuneCountInString(c.Description) > 2000 {
		return bus.CommandResult{}, invalid("the snapshot description is longer than 2000 characters")
	}
	for k := range c.Filters {
		if !has(bus.SnapshotKeys, k) {
			return bus.CommandResult{}, invalid("unknown snapshot filter %q", k)
		}
	}
	if c.Filters == nil {
		c.Filters = map[string][]string{}
	}
	filters, err := json.Marshal(c.Filters)
	if err != nil {
		return bus.CommandResult{}, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO snapshot (name, description, filters, created_by) VALUES ($1, $2, $3::text::jsonb, $4) RETURNING id`,
		c.Name, c.Description, string(filters), nilIfEmpty(strings.TrimSpace(c.CreatedBy))).Scan(&id)
	return bus.CommandResult{ID: id}, err
}

// querySnapshots lists every snapshot, newest first.
func (s *Store) querySnapshots(ctx context.Context, offset, limit int) (int, []json.RawMessage, error) {
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM snapshot`).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT id, name, description, filters::text, COALESCE(created_by, ''), created_at
		FROM snapshot ORDER BY created_at DESC, id DESC OFFSET $1 LIMIT $2`, offset, limit)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var v bus.SnapshotView
		var filters string
		if err := rows.Scan(&v.ID, &v.Name, &v.Description, &filters, &v.CreatedBy, &v.CreatedAt); err != nil {
			return 0, nil, err
		}
		if err := json.Unmarshal([]byte(filters), &v.Filters); err != nil {
			return 0, nil, err
		}
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	return total, out, rows.Err()
}
