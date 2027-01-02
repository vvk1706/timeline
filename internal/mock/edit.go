package mock

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"chronomap/internal/model"
)

// The Edit tab on the mock. It follows the rules of the store (spec: manual
// editing): a create never merges into an existing row, a delete is refused
// while something points at the row, every change is tagged with the person
// and the time.

// initDictionary derives the entity and location rows from the seed cohorts and
// links each cohort to them by id.
func (b *Backend) initDictionary() {
	for i := range b.cohorts {
		b.linkByName(&b.cohorts[i])
	}
	b.conCats = []model.ConnCategory{
		{Slug: "cause", Name: "Cause", Colour: "#d62728", Directed: true,
			Description: "The from-cohort is a reason the to-cohort happened."},
		{Slug: "response", Name: "Response", Colour: "#17a2a2", Directed: true,
			Description: "The to-cohort is a reaction to the from-cohort."},
		{Slug: "influence", Name: "Influence", Colour: "#1f77b4", Directed: true,
			Description: "The from-cohort shaped ideas or work in the to-cohort."},
		{Slug: "following", Name: "Following", Colour: "#8d6e63", Directed: true,
			Description: "The to-cohort follows the from-cohort on the same path."},
		{Slug: "parallel", Name: "Parallel", Colour: "#2ca02c", Directed: false,
			Description: "Two cohorts that belong together or happened side by side."},
	}
}

// AllConnections returns every connection of every status.
func (b *Backend) AllConnections() []model.Connection {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]model.Connection(nil), b.conns...)
}

// ReviewConnection accepts or rejects a connection candidate. Like the store, it
// accepts only when both cohorts are published.
func (b *Backend) ReviewConnection(id int, approve bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.conns {
		if b.conns[i].ID != id {
			continue
		}
		if approve {
			if b.cohortIdx(b.conns[i].From) < 0 || b.cohortIdx(b.conns[i].To) < 0 {
				return errors.New("a connection is published only when both cohorts are published")
			}
			b.conns[i].Status = "published"
		} else {
			b.conns[i].Status = "rejected"
		}
		return nil
	}
	return fmt.Errorf("connection %d does not exist", id)
}

// FindConnections stands in for the connection builder agent: it proposes one
// "following" candidate between each two neighbours in time of the chosen cohorts
// (all cohorts when all is set), skipping pairs that already have a connection.
func (b *Backend) FindConnections(_, by string, ids []int, all bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	var pick []model.Cohort
	for _, c := range b.cohorts {
		if all {
			pick = append(pick, c)
			continue
		}
		for _, id := range ids {
			if c.ID == id {
				pick = append(pick, c)
			}
		}
	}
	if len(pick) < 2 {
		return errors.New("choose at least two cohorts on the map, or all of them")
	}
	sort.SliceStable(pick, func(i, j int) bool { return pick[i].Year < pick[j].Year })
	if len(pick) > 11 {
		pick = pick[:11]
	}
	for i := 0; i+1 < len(pick); i++ {
		from, to := pick[i], pick[i+1]
		exists := false
		for _, k := range b.conns {
			exists = exists || (k.From == from.ID && k.To == to.ID) || (k.From == to.ID && k.To == from.ID)
		}
		if exists {
			continue
		}
		b.nextConn++
		b.conns = append(b.conns, model.Connection{ID: b.nextConn, From: from.ID, To: to.ID, FromTitle: from.Title, ToTitle: to.Title,
			Direction: "forward", Category: "following", Status: "needs_review", Generated: true, Confidence: 0.6,
			Description: from.Title + " comes before " + to.Title + " on the same path of history.",
			Effect:      "What happened in " + from.Title + " set the stage for " + to.Title + "."})
	}
	return nil
}

// SaveConnCategory adds a connection category.
func (b *Backend) SaveConnCategory(_ string, c model.ConnCategory) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if strings.TrimSpace(c.Slug) == "" || strings.TrimSpace(c.Name) == "" {
		return errors.New("a category needs a slug and a name")
	}
	for _, o := range b.conCats {
		if o.Slug == c.Slug {
			return fmt.Errorf("connection category %q already exists", c.Slug)
		}
	}
	if c.Colour == "" {
		c.Colour = "#888888"
	}
	b.conCats = append(b.conCats, c)
	return nil
}

// linkByName links a cohort that only has an entity and a place name (seed
// data, an approved candidate) to dictionary rows, adding the rows it lacks.
// The caller holds the lock.
func (b *Backend) linkByName(c *model.Cohort) {
	ent, loc := 0, 0
	for _, e := range b.ents {
		if e.Name == c.Entity {
			ent = e.ID
		}
	}
	for _, l := range b.locs {
		if l.Name == c.Place {
			loc = l.ID
		}
	}
	if ent == 0 {
		b.nextEnt++
		ent = b.nextEnt
		b.ents = append(b.ents, model.Entity{ID: ent, Kind: "other", Name: c.Entity})
	}
	if loc == 0 {
		b.nextLoc++
		loc = b.nextLoc
		b.locs = append(b.locs, model.Location{ID: loc, Kind: "other", Name: c.Place,
			Lon: c.Lon, Lat: c.Lat, HasGeo: true, Precision: "approximate"})
	}
	c.Entities = []model.Ref{{ID: ent}}
	c.Locations = []model.Ref{{ID: loc}}
}

func (b *Backend) entIdx(id int) int {
	for i := range b.ents {
		if b.ents[i].ID == id {
			return i
		}
	}
	return -1
}

func (b *Backend) locIdx(id int) int {
	for i := range b.locs {
		if b.locs[i].ID == id {
			return i
		}
	}
	return -1
}

func (b *Backend) cohortIdx(id int) int {
	for i := range b.cohorts {
		if b.cohorts[i].ID == id {
			return i
		}
	}
	return -1
}

func (b *Backend) cohortCount(refs func(model.Cohort) []model.Ref, id int) int {
	n := 0
	for _, c := range b.cohorts {
		for _, r := range refs(c) {
			if r.ID == id {
				n++
				break
			}
		}
	}
	return n
}

func entRefs(c model.Cohort) []model.Ref { return c.Entities }
func locRefs(c model.Cohort) []model.Ref { return c.Locations }

func (b *Backend) connCount(cohortID int) int {
	n := 0
	for _, k := range b.conns {
		if k.From == cohortID || k.To == cohortID {
			n++
		}
	}
	return n
}

// AllCohorts returns the cohorts of every status.
func (b *Backend) AllCohorts() []model.Cohort {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := append([]model.Cohort(nil), b.cohorts...)
	for _, c := range b.cands {
		if c.Status == "approved" {
			continue
		}
		cc := c.Cohort
		cc.Status = map[string]string{"pending": "needs_review", "rejected": "rejected"}[c.Status]
		out = append(out, cc)
	}
	return out
}

// Entities returns the entity rows, with how many cohorts use each.
func (b *Backend) Entities() []model.Entity {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := append([]model.Entity(nil), b.ents...)
	for i := range out {
		out[i].Cohorts = b.cohortCount(entRefs, out[i].ID)
	}
	sort.SliceStable(out, func(i, j int) bool { return model.Fold(out[i].Name) < model.Fold(out[j].Name) })
	return out
}

// Locations returns the location rows, with how many cohorts use each.
func (b *Backend) Locations() []model.Location {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := append([]model.Location(nil), b.locs...)
	for i := range out {
		out[i].Cohorts = b.cohortCount(locRefs, out[i].ID)
	}
	sort.SliceStable(out, func(i, j int) bool { return model.Fold(out[i].Name) < model.Fold(out[j].Name) })
	return out
}

// ConnCategories returns the connection categories.
func (b *Backend) ConnCategories() []model.ConnCategory {
	return append([]model.ConnCategory(nil), b.conCats...)
}

// Connections returns the connections that touch a cohort.
func (b *Backend) Connections(cohortID int) []model.Connection {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []model.Connection
	for _, k := range b.conns {
		if k.From == cohortID || k.To == cohortID {
			out = append(out, k)
		}
	}
	return out
}

// Usage counts what still points at a row.
func (b *Backend) Usage(target string, id int) model.Usage {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch target {
	case "entity":
		return model.Usage{Cohorts: b.cohortCount(entRefs, id)}
	case "location":
		return model.Usage{Cohorts: b.cohortCount(locRefs, id)}
	case "cohort":
		return model.Usage{Connections: b.connCount(id)}
	}
	return model.Usage{}
}

func tag(by string) (string, time.Time) { return by, time.Now() }

// SaveEntity creates (ID 0) or updates an entity as the person by.
func (b *Backend) SaveEntity(by string, e model.Entity) (int, error) {
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" || e.Kind == "" {
		return 0, errors.New("entity needs a kind and a name")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.entIdx(e.ID)
	if e.ID != 0 && i < 0 {
		return 0, fmt.Errorf("entity %d does not exist", e.ID)
	}
	for _, o := range b.ents {
		if o.ID != e.ID && o.Kind == e.Kind && strings.EqualFold(o.Name, e.Name) {
			return 0, fmt.Errorf("entity %d (%s) already exists; edit it instead of creating a second one", o.ID, o.Name)
		}
	}
	e.EditedBy, e.EditedAt = tag(by)
	if i < 0 {
		b.nextEnt++
		e.ID = b.nextEnt
		b.ents = append(b.ents, e)
		return e.ID, nil
	}
	b.ents[i] = e
	for k := range b.cohorts { // the map and lists show the first entity by name
		if len(b.cohorts[k].Entities) > 0 && b.cohorts[k].Entities[0].ID == e.ID {
			b.cohorts[k].Entity = e.Name
		}
	}
	return e.ID, nil
}

// SaveLocation creates (ID 0) or updates a location as the person by.
func (b *Backend) SaveLocation(by string, l model.Location) (int, error) {
	l.Name = strings.TrimSpace(l.Name)
	if l.Name == "" || l.Kind == "" {
		return 0, errors.New("location needs a kind and a name")
	}
	if l.HasGeo && (l.Lon < -180 || l.Lon > 180 || l.Lat < -90 || l.Lat > 90) {
		return 0, errors.New("lon/lat out of range")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.locIdx(l.ID)
	if l.ID != 0 && i < 0 {
		return 0, fmt.Errorf("location %d does not exist", l.ID)
	}
	for _, o := range b.locs {
		if o.ID != l.ID && o.Kind == l.Kind && strings.EqualFold(o.Name, l.Name) {
			return 0, fmt.Errorf("location %d (%s) already exists; edit it instead of creating a second one", o.ID, o.Name)
		}
	}
	l.EditedBy, l.EditedAt = tag(by)
	if i < 0 {
		b.nextLoc++
		l.ID = b.nextLoc
		b.locs = append(b.locs, l)
		return l.ID, nil
	}
	b.locs[i] = l
	for k := range b.cohorts {
		b.placeCohort(&b.cohorts[k])
	}
	return l.ID, nil
}

// placeCohort sets the first entity name and the first place with a point,
// which is what the map and the lists show.
func (b *Backend) placeCohort(c *model.Cohort) {
	c.Entity, c.Place, c.Lon, c.Lat = "", "", 0, 0
	if len(c.Entities) > 0 {
		if i := b.entIdx(c.Entities[0].ID); i >= 0 {
			c.Entity = b.ents[i].Name
		}
	}
	for _, r := range c.Locations {
		if i := b.locIdx(r.ID); i >= 0 && b.locs[i].HasGeo {
			c.Place, c.Lon, c.Lat = b.locs[i].Name, b.locs[i].Lon, b.locs[i].Lat
			return
		}
	}
}

// SaveCohort creates (ID 0) or updates a cohort as the person by.
func (b *Backend) SaveCohort(by string, c model.Cohort) (int, error) {
	c.Title, c.Summary = strings.TrimSpace(c.Title), strings.TrimSpace(c.Summary)
	if c.Title == "" || c.Summary == "" {
		return 0, errors.New("a cohort needs a title and a summary")
	}
	if c.YearTo == 0 {
		c.YearTo = c.Year
	}
	if c.Year == 0 || c.Year > c.YearTo {
		return 0, fmt.Errorf("years %d..%d are not valid (signed, no year 0, from <= to)", c.Year, c.YearTo)
	}
	if c.Significance < 0 || c.Significance > 100 {
		return 0, errors.New("significance must be 0..100")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.cohortIdx(c.ID)
	if c.ID == 0 {
		if len(c.Entities) == 0 || len(c.Locations) == 0 || c.Source == "" {
			return 0, errors.New("a new cohort needs at least one entity, one location and one source")
		}
		for _, o := range b.cohorts {
			if strings.EqualFold(o.Title, c.Title) && o.Year >= c.Year-1 && o.Year <= c.Year+1 {
				return 0, fmt.Errorf("cohort %d already has this title and year; edit it instead of creating a second one", o.ID)
			}
		}
	} else if i < 0 {
		return 0, fmt.Errorf("cohort %d does not exist", c.ID)
	}
	for _, r := range c.Entities {
		if b.entIdx(r.ID) < 0 {
			return 0, fmt.Errorf("entity %d does not exist", r.ID)
		}
	}
	for _, r := range c.Locations {
		if b.locIdx(r.ID) < 0 {
			return 0, fmt.Errorf("location %d does not exist", r.ID)
		}
	}
	c.Status = "published"
	c.EditedBy, c.EditedAt = tag(by)
	if i >= 0 {
		old := b.cohorts[i]
		if c.Source == "" {
			c.Source = old.Source
		}
		c.Lon, c.Lat = old.Lon, old.Lat
		b.placeCohort(&c)
		b.cohorts[i] = c
		return c.ID, nil
	}
	b.nextID++
	c.ID = b.nextID
	b.placeCohort(&c)
	b.cohorts = append(b.cohorts, c)
	return c.ID, nil
}

// SaveConnection creates (ID 0) or updates a connection as the person by.
func (b *Backend) SaveConnection(by string, k model.Connection) (int, error) {
	if k.Direction == "" {
		k.Direction = "forward"
	}
	if k.From == k.To {
		return 0, errors.New("a connection never connects a cohort to itself")
	}
	if strings.TrimSpace(k.Description) == "" || strings.TrimSpace(k.Effect) == "" {
		return 0, errors.New("a connection needs a description and an effect")
	}
	if k.Direction != "both" {
		k.EffectReverse = ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	known := false
	for _, c := range b.conCats {
		known = known || c.Slug == k.Category
	}
	if !known {
		return 0, fmt.Errorf("connection category %q does not exist", k.Category)
	}
	fi, ti := b.cohortIdx(k.From), b.cohortIdx(k.To)
	if fi < 0 || ti < 0 {
		return 0, errors.New("both ends must be published cohorts")
	}
	if k.Direction == "both" && k.From > k.To {
		k.From, k.To = k.To, k.From
	}
	k.FromTitle, k.ToTitle = b.cohorts[b.cohortIdx(k.From)].Title, b.cohorts[b.cohortIdx(k.To)].Title
	k.Status = "published"
	k.EditedBy, k.EditedAt = tag(by)
	at := -1
	for j, o := range b.conns {
		if o.ID == k.ID && k.ID != 0 {
			at = j
		} else if o.From == k.From && o.To == k.To && o.Category == k.Category {
			return 0, fmt.Errorf("connection %d already links these cohorts in this category; edit it instead of creating a second one", o.ID)
		}
	}
	if k.ID != 0 && at < 0 {
		return 0, fmt.Errorf("connection %d does not exist", k.ID)
	}
	if at >= 0 {
		b.conns[at] = k
		return k.ID, nil
	}
	b.nextConn++
	k.ID = b.nextConn
	b.conns = append(b.conns, k)
	return k.ID, nil
}

// Delete removes a row as the person by (spec: the delete checks).
func (b *Backend) Delete(by, target string, id int, withConnections bool) error {
	if by == "" {
		return errors.New("a delete needs the person who makes it")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch target {
	case "entity":
		i := b.entIdx(id)
		if i < 0 {
			return fmt.Errorf("entity %d does not exist", id)
		}
		if n := b.cohortCount(entRefs, id); n > 0 {
			return fmt.Errorf("entity %d is used by %d cohorts and 0 other rows; change or delete those first", id, n)
		}
		b.ents = append(b.ents[:i], b.ents[i+1:]...)
	case "location":
		i := b.locIdx(id)
		if i < 0 {
			return fmt.Errorf("location %d does not exist", id)
		}
		if n := b.cohortCount(locRefs, id); n > 0 {
			return fmt.Errorf("location %d is used by %d cohorts and 0 other rows; change or delete those first", id, n)
		}
		b.locs = append(b.locs[:i], b.locs[i+1:]...)
	case "cohort":
		i := b.cohortIdx(id)
		if i < 0 {
			for j, c := range b.cands { // an agent's candidate
				if c.ID == id {
					b.cands = append(b.cands[:j], b.cands[j+1:]...)
					b.cleanupMockCandidateDict(c.Cohort)
					return nil
				}
			}
			return fmt.Errorf("cohort %d does not exist", id)
		}
		if n := b.connCount(id); n > 0 {
			if !withConnections {
				return fmt.Errorf("cohort %d has %d connections; delete them first or confirm deleting them with the cohort", id, n)
			}
			kept := b.conns[:0]
			for _, k := range b.conns {
				if k.From != id && k.To != id {
					kept = append(kept, k)
				}
			}
			b.conns = kept
		}
		b.cohorts = append(b.cohorts[:i], b.cohorts[i+1:]...)
	case "connection":
		for j, k := range b.conns {
			if k.ID == id {
				b.conns = append(b.conns[:j], b.conns[j+1:]...)
				return nil
			}
		}
		return fmt.Errorf("connection %d does not exist", id)
	default:
		return errors.New("unknown row kind " + target)
	}
	return nil
}

func (b *Backend) cleanupMockCandidateDict(c model.Cohort) {
	for _, ref := range c.Entities {
		i := b.entIdx(ref.ID)
		if i >= 0 && (b.ents[i].Status == "" || b.ents[i].Status == "auto") && b.ents[i].EditedBy == "" &&
			b.cohortCount(entRefs, ref.ID) == 0 && !b.candUsesEnt(ref.ID) {
			b.ents = append(b.ents[:i], b.ents[i+1:]...)
		}
	}
	for _, ref := range c.Locations {
		i := b.locIdx(ref.ID)
		if i >= 0 && (b.locs[i].Status == "" || b.locs[i].Status == "auto") && b.locs[i].EditedBy == "" &&
			b.cohortCount(locRefs, ref.ID) == 0 && !b.candUsesLoc(ref.ID) {
			b.locs = append(b.locs[:i], b.locs[i+1:]...)
		}
	}
}

func (b *Backend) candUsesEnt(id int) bool {
	for _, c := range b.cands {
		for _, r := range c.Entities {
			if r.ID == id {
				return true
			}
		}
	}
	return false
}

func (b *Backend) candUsesLoc(id int) bool {
	for _, c := range b.cands {
		for _, r := range c.Locations {
			if r.ID == id {
				return true
			}
		}
	}
	return false
}

// EditEnabled reports whether editing is switched on (v0.7).
func (b *Backend) EditEnabled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.editOff
}

// SetEditEnabled switches editing on or off (the Command Centre does it on the real system).
func (b *Backend) SetEditEnabled(on bool) {
	b.mu.Lock()
	b.editOff = !on
	b.mu.Unlock()
}

// SaveCategory changes the name, description, colour, glyph and order of a category (v0.7).
func (b *Backend) SaveCategory(by string, c model.Category) error {
	if by == "" {
		return errors.New("a change needs the person who makes it")
	}
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("name must not be empty")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.cats {
		if b.cats[i].Slug == c.Slug {
			b.cats[i] = c
			return nil
		}
	}
	return fmt.Errorf("category %q does not exist", c.Slug)
}

// DeleteCategory removes a category that no cohort uses (v0.7).
func (b *Backend) DeleteCategory(by, slug string) error {
	if by == "" {
		return errors.New("a delete needs the person who makes it")
	}
	if slug == "other" {
		return errors.New(`category "other" is the fallback and cannot be deleted`)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.cohorts {
		if c.Category == slug {
			return fmt.Errorf("category %q is used by cohorts: change or delete those first", slug)
		}
	}
	for i := range b.cats {
		if b.cats[i].Slug == slug {
			b.cats = append(b.cats[:i], b.cats[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("category %q does not exist", slug)
}

// SaveSnapshot stores the filters q under a name (v0.7). Like the store, it turns an
// empty name into the timestamp of the save.
func (b *Backend) SaveSnapshot(by, name, description string, q model.Query) (int, error) {
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if name == "" {
		name = time.Now().UTC().Format("2006-01-02 15:04:05")
	}
	if len([]rune(name)) > 200 {
		return 0, errors.New("the snapshot name is longer than 200 characters")
	}
	if len([]rune(description)) > 2000 {
		return 0, errors.New("the snapshot description is longer than 2000 characters")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextSnap++
	s := model.SnapshotOf(q, name, description, by)
	s.ID, s.CreatedAt = b.nextSnap, time.Now()
	b.snaps = append(b.snaps, s)
	return s.ID, nil
}

// Snapshots lists the snapshots, newest first.
func (b *Backend) Snapshots() []model.Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]model.Snapshot, len(b.snaps))
	for i, s := range b.snaps {
		out[len(b.snaps)-1-i] = s
	}
	return out
}
