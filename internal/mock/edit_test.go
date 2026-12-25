package mock

import (
	"strings"
	"testing"
	"time"

	"chronomap/internal/model"
)

func TestSeedIsLinkedToDictionaryRows(t *testing.T) {
	b := New()
	if len(b.Entities()) == 0 || len(b.Locations()) == 0 {
		t.Fatal("dictionary missing")
	}
	for _, c := range b.Cohorts() {
		if len(c.Entities) != 1 || len(c.Locations) != 1 {
			t.Fatalf("cohort %d not linked", c.ID)
		}
	}
}

func TestManualEditTagsAndNeverMergesAndChecksDeletes(t *testing.T) {
	b := New()
	cs := b.Cohorts()
	a, c := cs[0], cs[1]

	start := time.Now()
	id, err := b.SaveCohort("alice", model.Cohort{Title: "Brand new", Summary: "s", Category: "other", Year: 1900, Source: "u",
		Entities: a.Entities, Locations: a.Locations})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := b.Cohort(id)
	if got.EditedBy != "alice" || got.EditedAt.Before(start) || got.Place != a.Place || got.Entity != a.Entity {
		t.Fatalf("%+v", got)
	}
	if _, err := b.SaveCohort("alice", model.Cohort{Title: "brand NEW", Summary: "s", Year: 1901, Source: "u",
		Entities: a.Entities, Locations: a.Locations}); err == nil || !strings.Contains(err.Error(), "already has this title") {
		t.Fatalf("duplicate must be a conflict: %v", err)
	}

	k, err := b.SaveConnection("bob", model.Connection{From: a.ID, To: c.ID, Category: "cause", Description: "d", Effect: "e"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.SaveConnection("bob", model.Connection{From: a.ID, To: c.ID, Category: "cause", Description: "d", Effect: "e"}); err == nil {
		t.Fatal("same pair and category twice must be refused")
	}
	if _, err := b.SaveConnection("bob", model.Connection{From: a.ID, To: a.ID, Category: "cause", Description: "d", Effect: "e"}); err == nil {
		t.Fatal("self connection must be refused")
	}
	if u := b.Usage("cohort", a.ID); u.Connections != 1 {
		t.Fatalf("%+v", u)
	}
	if err := b.Delete("bob", "cohort", a.ID, false); err == nil || !strings.Contains(err.Error(), "has 1 connections") {
		t.Fatalf("%v", err)
	}
	if err := b.Delete("", "connection", k, false); err == nil {
		t.Fatal("a delete needs the person")
	}
	if err := b.Delete("bob", "cohort", a.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(b.Connections(c.ID)) != 0 {
		t.Fatal("connection must go with the cohort")
	}
	if err := b.Delete("bob", "location", a.Locations[0].ID, false); err != nil && !strings.Contains(err.Error(), "is used by") {
		t.Fatal(err)
	}
}

func TestRenamingAnEntityShowsOnItsCohorts(t *testing.T) {
	b := New()
	c := b.Cohorts()[0]
	e := b.Entities()
	var row model.Entity
	for _, x := range e {
		if x.ID == c.Entities[0].ID {
			row = x
		}
	}
	row.Name = "Renamed"
	if _, err := b.SaveEntity("alice", row); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.Cohort(c.ID); got.Entity != "Renamed" {
		t.Fatalf("%q", got.Entity)
	}
}
