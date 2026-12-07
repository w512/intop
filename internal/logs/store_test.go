package logs

import (
	"slices"
	"testing"
	"time"
)

var base = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func op(id string, minute int, state string) Operation {
	return Operation{ID: id, State: state, CreatedAt: base.Add(time.Duration(minute) * time.Minute)}
}

func ids(s *Store) []string {
	var out []string
	for _, o := range s.Operations() {
		out = append(out, o.ID)
	}
	return out
}

func TestStoreMergeHeadDedupesAndUpdates(t *testing.T) {
	var s Store
	s.MergeHead([]Operation{op("c", 3, StateRunning), op("b", 2, StateSuccess)}, false)
	s.Append([]Operation{op("a", 1, StateSuccess), op("b", 2, StateSuccess)})

	if got := ids(&s); !slices.Equal(got, []string{"c", "b", "a"}) {
		t.Fatalf("ids = %v", got)
	}

	// A refresh brings a new operation and the new state of c.
	s.MergeHead([]Operation{op("d", 4, StateRunning), op("c", 3, StateFailed)}, false)
	if got := ids(&s); !slices.Equal(got, []string{"d", "c", "b", "a"}) {
		t.Fatalf("ids = %v", got)
	}
	if s.Operations()[1].State != StateFailed {
		t.Fatal("state of c must be updated")
	}
}

func TestStoreMergeHeadDropsRowsThatNoLongerMatch(t *testing.T) {
	var s Store
	// Errors-only view: two failed operations and an older page.
	s.MergeHead([]Operation{op("y", 5, StateFailed), op("x", 4, StateFailed)}, false)
	s.Append([]Operation{op("old", 1, StateFailed)})

	// y no longer matches (it was retried and succeeded); x is still there.
	s.MergeHead([]Operation{op("x", 4, StateFailed)}, false)
	if got := ids(&s); !slices.Equal(got, []string{"x", "old"}) {
		t.Fatalf("ids = %v", got)
	}
}

func TestStoreMergeHeadComplete(t *testing.T) {
	var s Store
	s.MergeHead([]Operation{op("b", 2, StateFailed), op("a", 1, StateFailed)}, false)
	s.MergeHead(nil, true)
	if s.Len() != 0 {
		t.Fatalf("complete empty page must clear the store, got %v", ids(&s))
	}
}

func TestStoreMergeHeadEmptyIncompleteKeepsRows(t *testing.T) {
	var s Store
	s.MergeHead([]Operation{op("a", 1, StateSuccess)}, false)
	s.MergeHead(nil, false)
	if s.Len() != 1 {
		t.Fatal("an empty page with a cursor says nothing about stored rows")
	}
}
