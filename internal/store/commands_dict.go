package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"chronomap/internal/bus"
)

var (
	colourRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	slugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	glyphs   = []string{"circle", "square", "diamond", "triangle", "cross", "star", "swords", "arrow", "book"}
)

// categoryEdit creates, changes, archives, restores or merges a category
// (data model, 7).
func (s *Store) categoryEdit(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var c bus.CategoryEdit
	if err := decode(env, &c); err != nil {
		return bus.CommandResult{}, err
	}
	if !slugRe.MatchString(c.Slug) {
		return bus.CommandResult{}, invalid("slug %q must be lower-case letters, digits, - or _", c.Slug)
	}
	if c.Colour != nil && !colourRe.MatchString(*c.Colour) {
		return bus.CommandResult{}, invalid("colour %q must be #rrggbb", *c.Colour)
	}
	if c.Glyph != nil && !has(glyphs, *c.Glyph) {
		return bus.CommandResult{}, invalid("glyph %q is not in the glyph library", *c.Glyph)
	}
	if c.Name != nil && strings.TrimSpace(*c.Name) == "" {
		return bus.CommandResult{}, invalid("name must not be empty")
	}

	id, err := findID(ctx, tx, `SELECT id FROM category WHERE slug = $1`, c.Slug)
	if err != nil {
		return bus.CommandResult{}, err
	}
	switch c.Action {
	case bus.ActionCreate:
		if id != 0 {
			return bus.CommandResult{}, conflict("category %q already exists", c.Slug)
		}
		if c.Name == nil {
			return bus.CommandResult{}, invalid("name is required to create a category")
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO category (slug, name, description, colour, glyph, sort_order)
			VALUES ($1, $2, $3, COALESCE($4, '#888888'), COALESCE($5, 'circle'), COALESCE($6, 0))
			RETURNING id`, c.Slug, *c.Name, c.Description, c.Colour, c.Glyph, c.SortOrder).Scan(&id)
		return bus.CommandResult{ID: id, Created: true}, err

	case bus.ActionUpdate:
		if id == 0 {
			return bus.CommandResult{}, notFound("category %q does not exist", c.Slug)
		}
		_, err := tx.Exec(ctx, `
			UPDATE category SET name = COALESCE($2, name), description = COALESCE($3, description),
			       colour = COALESCE($4, colour), glyph = COALESCE($5, glyph), sort_order = COALESCE($6, sort_order)
			WHERE id = $1`, id, c.Name, c.Description, c.Colour, c.Glyph, c.SortOrder)
		return bus.CommandResult{ID: id}, err

	case bus.ActionArchive, bus.ActionRestore:
		if id == 0 {
			return bus.CommandResult{}, notFound("category %q does not exist", c.Slug)
		}
		if c.Slug == "other" && c.Action == bus.ActionArchive {
			return bus.CommandResult{}, invalid(`category "other" is the fallback and cannot be archived`)
		}
		_, err := tx.Exec(ctx, `UPDATE category SET is_active = $2 WHERE id = $1`, id, c.Action == bus.ActionRestore)
		return bus.CommandResult{ID: id}, err

	case bus.ActionMerge:
		if id == 0 {
			return bus.CommandResult{}, notFound("category %q does not exist", c.Slug)
		}
		if c.Slug == "other" {
			return bus.CommandResult{}, invalid(`category "other" is the fallback and cannot be merged away`)
		}
		target, err := findID(ctx, tx, `SELECT id FROM category WHERE slug = $1 AND is_active`, c.MergeInto)
		if err != nil {
			return bus.CommandResult{}, err
		}
		if target == 0 || target == id {
			return bus.CommandResult{}, invalid("merge_into %q must be another active category", c.MergeInto)
		}
		tag, err := tx.Exec(ctx, `UPDATE cohort SET category_id = $2 WHERE category_id = $1`, id, target)
		if err != nil {
			return bus.CommandResult{}, err
		}
		_, err = tx.Exec(ctx, `UPDATE category SET is_active = false, merged_into_id = $2 WHERE id = $1`, id, target)
		return bus.CommandResult{ID: target, Count: int(tag.RowsAffected())}, err
	case bus.ActionDelete:
		if id == 0 {
			return bus.CommandResult{}, notFound("category %q does not exist", c.Slug)
		}
		if c.Slug == "other" {
			return bus.CommandResult{}, invalid(`category "other" is the fallback and cannot be deleted`)
		}
		var cohorts, others int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cohort WHERE category_id = $1`, id).Scan(&cohorts); err != nil {
			return bus.CommandResult{}, err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM category WHERE parent_id = $1 OR merged_into_id = $1`, id).Scan(&others); err != nil {
			return bus.CommandResult{}, err
		}
		if cohorts > 0 || others > 0 {
			return bus.CommandResult{}, conflict("category %q is used by %d cohorts and %d other rows: change or delete those first", c.Slug, cohorts, others)
		}
		_, err := tx.Exec(ctx, `DELETE FROM category WHERE id = $1`, id)
		return bus.CommandResult{ID: id}, err
	}
	return bus.CommandResult{}, invalid("unknown category action %q", c.Action)
}

// settingSet writes one runtime setting (v0.7). The key is checked against the
// settings the system knows, so a typo cannot create a dead row.
func (s *Store) settingSet(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var c bus.SettingSet
	if err := decode(env, &c); err != nil {
		return bus.CommandResult{}, err
	}
	if c.Key != bus.SettingEditEnabled {
		return bus.CommandResult{}, invalid("unknown setting %q", c.Key)
	}
	var on bool
	if err := json.Unmarshal(c.Value, &on); err != nil {
		return bus.CommandResult{}, invalid("setting %q must be true or false", c.Key)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO setting (key, value, updated_at, updated_by) VALUES ($1, $2::text::jsonb, now(), $3)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now(), updated_by = EXCLUDED.updated_by`,
		c.Key, string(c.Value), nilIfEmpty(strings.TrimSpace(c.EditedBy)))
	return bus.CommandResult{}, err
}

// nilIfEmpty lets an empty status mean "keep the stored one".
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func checkYear(label string, y *int) error {
	if y != nil && (*y == 0 || *y < -300000) {
		return invalid("%s %d is not a valid signed year (no year 0, not before -300000)", label, *y)
	}
	return nil
}

// stamp marks a row as edited by hand: who and when (v0.5). An empty by means
// an agent wrote the row, and the columns stay as they are. table is always a
// constant of this package.
func stamp(ctx context.Context, tx pgx.Tx, table string, id int64, by string) error {
	if by == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE `+table+` SET edited_by = $2, edited_at = now() WHERE id = $1`, id, by)
	return err
}

// replaceNames rewrites the alias rows of an entity or a location.
func replaceNames(ctx context.Context, tx pgx.Tx, table, col string, id int64, names []bus.NameVariant) error {
	if names == nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE `+col+` = $1`, id); err != nil {
		return err
	}
	for _, n := range names {
		if strings.TrimSpace(n.Name) == "" {
			return invalid("an alternative name must not be empty")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO `+table+` (`+col+`, name, lang, valid_from_year, valid_to_year, is_primary)
			VALUES ($1, $2, $3, $4, $5, $6)`, id, n.Name, nilIfEmpty(n.Lang), n.ValidFrom, n.ValidTo, n.Primary); err != nil {
			return err
		}
	}
	return nil
}

// entityUpsert creates or updates an entity (data model, 2.1). The row is found
// by id, then by Wikidata id, then by kind and name (and start year when both
// sides have one), so an agent that asks twice gets the same row (D3).
func (s *Store) entityUpsert(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var e bus.EntityUpsert
	if err := decode(env, &e); err != nil {
		return bus.CommandResult{}, err
	}
	e.Name = strings.TrimSpace(e.Name)
	e.EditedBy = strings.TrimSpace(e.EditedBy)
	manual := e.EditedBy != ""
	if e.Name == "" || e.Kind == "" {
		return bus.CommandResult{}, invalid("entity needs a kind and a name")
	}
	if e.Significance != nil && (*e.Significance < 0 || *e.Significance > 100) {
		return bus.CommandResult{}, invalid("significance must be 0..100")
	}
	for _, y := range []struct {
		l string
		v *int
	}{{"start_year", e.StartYear}, {"end_year", e.EndYear}} {
		if err := checkYear(y.l, y.v); err != nil {
			return bus.CommandResult{}, err
		}
	}

	id := e.ID
	if id != 0 {
		found, err := findID(ctx, tx, `SELECT id FROM entity WHERE id = $1`, id)
		if err != nil {
			return bus.CommandResult{}, err
		}
		if found == 0 {
			return bus.CommandResult{}, notFound("entity %d does not exist", id)
		}
	}
	if id == 0 && e.WikidataID != nil {
		var err error
		if id, err = findID(ctx, tx, `SELECT id FROM entity WHERE wikidata_id = $1`, *e.WikidataID); err != nil {
			return bus.CommandResult{}, err
		}
	}
	if id == 0 {
		var err error
		id, err = findID(ctx, tx, `SELECT id FROM entity
			WHERE kind = $1::entity_kind AND lower(name) = lower($2) AND merged_into_id IS NULL
			  AND ($3::int IS NULL OR start_year IS NULL OR start_year = $3)
			ORDER BY id LIMIT 1`, e.Kind, e.Name, e.StartYear)
		if err != nil {
			return bus.CommandResult{}, err
		}
	}

	if manual && e.ID == 0 && id != 0 {
		return bus.CommandResult{}, conflict("entity %d (%s) already exists; edit it instead of creating a second one", id, e.Name)
	}

	created := id == 0
	if created {
		err := tx.QueryRow(ctx, `
			INSERT INTO entity (kind, name, description, wikidata_id, wikipedia_url, image_url, start_year, end_year,
			                    home_location_id, significance, status)
			VALUES ($1::entity_kind, $2, $3, $4, $5, $6, $7, $8, $9, COALESCE($10, 0), COALESCE($11::dict_status, 'auto'))
			RETURNING id`, e.Kind, e.Name, e.Description, e.WikidataID, e.WikipediaURL, e.ImageURL,
			e.StartYear, e.EndYear, e.HomeLocationID, e.Significance, nilIfEmpty(e.Status)).Scan(&id)
		if err != nil {
			return bus.CommandResult{}, err
		}
	} else {
		_, err := tx.Exec(ctx, `
			UPDATE entity SET kind = $2::entity_kind, name = $3,
			       description = COALESCE($4, description), wikidata_id = COALESCE($5, wikidata_id),
			       wikipedia_url = COALESCE($6, wikipedia_url), image_url = COALESCE($7, image_url),
			       start_year = CASE WHEN $13::boolean THEN $8::int ELSE COALESCE($8, start_year) END,
			       end_year = CASE WHEN $13::boolean THEN $9::int ELSE COALESCE($9, end_year) END,
			       home_location_id = COALESCE($10, home_location_id), significance = COALESCE($11, significance),
			       status = COALESCE($12::dict_status, status)
			WHERE id = $1`, id, e.Kind, e.Name, e.Description, e.WikidataID, e.WikipediaURL, e.ImageURL,
			e.StartYear, e.EndYear, e.HomeLocationID, e.Significance, nilIfEmpty(e.Status), manual)
		if err != nil {
			return bus.CommandResult{}, err
		}
	}
	if err := replaceNames(ctx, tx, "entity_name", "entity_id", id, e.Names); err != nil {
		return bus.CommandResult{}, err
	}
	if err := stamp(ctx, tx, "entity", id, e.EditedBy); err != nil {
		return bus.CommandResult{}, err
	}
	change := "updated"
	if created {
		change = "created"
	}
	err := s.emit(ctx, tx, env, bus.TopicDictionaryChange, idStr(id), bus.TypeDictionaryChange,
		bus.DictionaryChanged{Dictionary: "entity", ID: id, Change: change, EditedBy: e.EditedBy})
	return bus.CommandResult{ID: id, Created: created}, err
}

// locationUpsert creates or updates a location (data model, 2.2).
func (s *Store) locationUpsert(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var l bus.LocationUpsert
	if err := decode(env, &l); err != nil {
		return bus.CommandResult{}, err
	}
	l.Name = strings.TrimSpace(l.Name)
	l.EditedBy = strings.TrimSpace(l.EditedBy)
	manual := l.EditedBy != ""
	if l.Name == "" || l.Kind == "" {
		return bus.CommandResult{}, invalid("location needs a kind and a name")
	}
	if (l.Lon == nil) != (l.Lat == nil) {
		return bus.CommandResult{}, invalid("lon and lat go together")
	}
	if l.Lon != nil && (*l.Lon < -180 || *l.Lon > 180 || *l.Lat < -90 || *l.Lat > 90) {
		return bus.CommandResult{}, invalid("lon/lat out of range")
	}
	if l.Precision != "" && !has([]string{"exact", "approximate", "area"}, l.Precision) {
		return bus.CommandResult{}, invalid("precision %q must be exact, approximate or area", l.Precision)
	}
	if l.Significance != nil && (*l.Significance < 0 || *l.Significance > 100) {
		return bus.CommandResult{}, invalid("significance must be 0..100")
	}

	id := l.ID
	if id != 0 {
		found, err := findID(ctx, tx, `SELECT id FROM location WHERE id = $1`, id)
		if err != nil {
			return bus.CommandResult{}, err
		}
		if found == 0 {
			return bus.CommandResult{}, notFound("location %d does not exist", id)
		}
	}
	if id == 0 && (l.WikidataID != nil || l.GeonamesID != nil || l.PleiadesID != nil) {
		var err error
		id, err = findID(ctx, tx, `SELECT id FROM location
			WHERE ($1::text IS NOT NULL AND wikidata_id = $1) OR ($2::bigint IS NOT NULL AND geonames_id = $2)
			   OR ($3::text IS NOT NULL AND pleiades_id = $3) ORDER BY id LIMIT 1`,
			l.WikidataID, l.GeonamesID, l.PleiadesID)
		if err != nil {
			return bus.CommandResult{}, err
		}
	}
	if id == 0 {
		var err error
		id, err = findID(ctx, tx, `SELECT id FROM location
			WHERE kind = $1::location_kind AND lower(name) = lower($2) AND merged_into_id IS NULL
			ORDER BY id LIMIT 1`, l.Kind, l.Name)
		if err != nil {
			return bus.CommandResult{}, err
		}
	}

	if manual && l.ID == 0 && id != 0 {
		return bus.CommandResult{}, conflict("location %d (%s) already exists; edit it instead of creating a second one", id, l.Name)
	}

	created := id == 0
	if created {
		err := tx.QueryRow(ctx, `
			INSERT INTO location (kind, name, geom, geom_type, precision, parent_id, geonames_id, pleiades_id,
			                      wikidata_id, significance, status)
			VALUES ($1::location_kind, $2,
			        CASE WHEN $3::float8 IS NULL THEN NULL ELSE ST_SetSRID(ST_MakePoint($3, $4), 4326) END,
			        CASE WHEN $3::float8 IS NULL THEN NULL ELSE 'point' END,
			        COALESCE($5, 'approximate'), $6, $7, $8, $9, COALESCE($10, 0), COALESCE($11::dict_status, 'auto'))
			RETURNING id`, l.Kind, l.Name, l.Lon, l.Lat, nilIfEmpty(l.Precision), l.ParentID, l.GeonamesID,
			l.PleiadesID, l.WikidataID, l.Significance, nilIfEmpty(l.Status)).Scan(&id)
		if err != nil {
			return bus.CommandResult{}, err
		}
	} else {
		_, err := tx.Exec(ctx, `
			UPDATE location SET kind = $2::location_kind, name = $3,
			       geom = CASE WHEN $4::float8 IS NULL THEN geom ELSE ST_SetSRID(ST_MakePoint($4, $5), 4326) END,
			       geom_type = CASE WHEN $4::float8 IS NULL THEN geom_type ELSE 'point' END,
			       precision = COALESCE($6, precision), parent_id = COALESCE($7, parent_id),
			       geonames_id = COALESCE($8, geonames_id), pleiades_id = COALESCE($9, pleiades_id),
			       wikidata_id = COALESCE($10, wikidata_id), significance = COALESCE($11, significance),
			       status = COALESCE($12::dict_status, status)
			WHERE id = $1`, id, l.Kind, l.Name, l.Lon, l.Lat, nilIfEmpty(l.Precision), l.ParentID, l.GeonamesID,
			l.PleiadesID, l.WikidataID, l.Significance, nilIfEmpty(l.Status))
		if err != nil {
			return bus.CommandResult{}, err
		}
	}
	if err := replaceNames(ctx, tx, "location_name", "location_id", id, l.Names); err != nil {
		return bus.CommandResult{}, err
	}
	if err := stamp(ctx, tx, "location", id, l.EditedBy); err != nil {
		return bus.CommandResult{}, err
	}
	change := "updated"
	if created {
		change = "created"
	}
	err := s.emit(ctx, tx, env, bus.TopicDictionaryChange, idStr(id), bus.TypeDictionaryChange,
		bus.DictionaryChanged{Dictionary: "location", ID: id, Change: change, EditedBy: l.EditedBy})
	return bus.CommandResult{ID: id, Created: created}, err
}

// rawDocumentSave stores a cleaned document under its sha256 id (data model, 8).
func (s *Store) rawDocumentSave(ctx context.Context, tx pgx.Tx, env bus.Envelope) (bus.CommandResult, error) {
	var d bus.RawDocumentSave
	if err := decode(env, &d); err != nil {
		return bus.CommandResult{}, err
	}
	sum := sha256.Sum256([]byte(d.Body))
	if want := hex.EncodeToString(sum[:]); d.ID != want {
		return bus.CommandResult{}, invalid("id %q is not the sha256 of the body (%s)", d.ID, want)
	}
	if strings.TrimSpace(d.URL) == "" {
		return bus.CommandResult{}, invalid("url is required")
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO raw_document (id, url, http_status, content_type, body, content_hash)
		VALUES ($1, $2, $3, $4, $5, $1) ON CONFLICT DO NOTHING`,
		d.ID, d.URL, nilIfZero(d.HTTPStatus), nilIfEmpty(d.ContentType), d.Body)
	return bus.CommandResult{Created: tag.RowsAffected() == 1}, err
}

func nilIfZero(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}
