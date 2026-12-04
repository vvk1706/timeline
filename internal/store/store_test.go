package store

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"chronomap/internal/bus"
)

// The edge conventions of data model 6.1 are fixed and tested.
func TestTimeBucketEdges(t *testing.T) {
	for y, want := range map[int]int{
		1994: 1990, -44: -50, -3000: -3000, -3001: -3100, -10001: -11000, -100001: -110000,
		1: 0, -1: -10, 10: 10, 9: 0, -10: -10, -3009: -3100, -10000: -10000, -100000: -100000,
	} {
		if got := TimeBucket(y); got != want {
			t.Errorf("TimeBucket(%d) = %d, want %d", y, got, want)
		}
	}
}

func TestBuckets(t *testing.T) {
	if got := Buckets(1495, 1498); !reflect.DeepEqual(got, []int{1490}) {
		t.Errorf("1495..1498: %v", got)
	}
	if got := Buckets(1495, 1511); !reflect.DeepEqual(got, []int{1490, 1500, 1510}) {
		t.Errorf("1495..1511: %v", got)
	}
	if got := Buckets(-44, -44); !reflect.DeepEqual(got, []int{-50}) {
		t.Errorf("-44: %v", got)
	}
	// crossing the era edge at -3000: ... -3100, then 10-year steps from -3000
	if got := Buckets(-3105, -2985); !reflect.DeepEqual(got, []int{-3200, -3100, -3000, -2990}) {
		t.Errorf("edge: %v", got)
	}
	// a long span stays small: 100,000 years cost about 100 rows
	if n := len(Buckets(-110000, -10001)); n > 100 {
		t.Errorf("%d buckets for a 100,000-year span", n)
	}
}

func TestPublishPolicy(t *testing.T) {
	two := []bus.SourceRef{{URL: "a"}, {URL: "b"}}
	for name, tc := range map[string]struct {
		c    bus.CohortUpsert
		want string
	}{
		"low confidence":      {bus.CohortUpsert{Confidence: 0.3, Sources: two, AutoPublish: true}, bus.StatusRejected},
		"middle":              {bus.CohortUpsert{Confidence: 0.6, Sources: two, AutoPublish: true}, bus.StatusNeedsReview},
		"high but manual":     {bus.CohortUpsert{Confidence: 0.95, Sources: two}, bus.StatusNeedsReview},
		"high, one source":    {bus.CohortUpsert{Confidence: 0.95, Sources: two[:1], AutoPublish: true}, bus.StatusNeedsReview},
		"high, auto, two src": {bus.CohortUpsert{Confidence: 0.8, Sources: two, AutoPublish: true}, bus.StatusPublished},
	} {
		if got := publishPolicy(tc.c); got != tc.want {
			t.Errorf("%s: got %s want %s", name, got, tc.want)
		}
	}
}

func TestClassify(t *testing.T) {
	var ce *cmdError
	for code, want := range map[string]string{
		"23505": bus.ResultCodeConflict, // unique violation
		"23503": bus.ResultCodeInvalid,  // foreign key
		"23514": bus.ResultCodeInvalid,  // check
		"22003": bus.ResultCodeInvalid,  // numeric out of range
	} {
		err := classify(&pgconn.PgError{Code: code, Message: "m"})
		if !errors.As(err, &ce) || ce.code != want {
			t.Errorf("%s: %v", code, err)
		}
	}
	// a lost connection or a timeout is not the sender's fault: it stays retryable
	for _, err := range []error{errors.New("connection reset"), &pgconn.PgError{Code: "57014"}, &pgconn.PgError{Code: "40001"}} {
		if errors.As(classify(err), &ce) {
			t.Errorf("%v must stay retryable", err)
		}
	}
}

func TestValidators(t *testing.T) {
	if !slugRe.MatchString("war") || slugRe.MatchString("War") || slugRe.MatchString("") || slugRe.MatchString("a b") {
		t.Error("slug")
	}
	if !colourRe.MatchString("#1f77B4") || colourRe.MatchString("1f77b4") || colourRe.MatchString("#fff") {
		t.Error("colour")
	}
	if checkYear("y", ptr(0)) == nil || checkYear("y", ptr(-300001)) == nil || checkYear("y", ptr(-44)) != nil || checkYear("y", nil) != nil {
		t.Error("year")
	}
	if checkMonthDay("from", ptr(13), nil) == nil || checkMonthDay("from", nil, ptr(32)) == nil || checkMonthDay("from", ptr(3), ptr(15)) != nil {
		t.Error("month/day")
	}
}

func ptr[T any](v T) *T { return &v }
