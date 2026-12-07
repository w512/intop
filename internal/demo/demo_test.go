package demo

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/source"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func newTest(live bool) (*Source, *fakeClock) {
	c := &fakeClock{t: time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)}
	return New(Options{Seed: 7, Now: c.now, Live: live}), c
}

func TestDeterministicHistory(t *testing.T) {
	a, _ := newTest(false)
	b, _ := newTest(false)
	pa, _ := a.ListOperations(context.Background(), source.Query{Limit: 500})
	pb, _ := b.ListOperations(context.Background(), source.Query{Limit: 500})
	if pa.Pagination.Total == 0 || pa.Pagination.Total != pb.Pagination.Total {
		t.Fatalf("totals %d vs %d", pa.Pagination.Total, pb.Pagination.Total)
	}
	for i := range pa.Operations {
		if pa.Operations[i].ID != pb.Operations[i].ID {
			t.Fatal("same seed must give the same history")
		}
	}
}

func TestListOrderAndPagination(t *testing.T) {
	s, _ := newTest(false)
	ctx := context.Background()

	first, err := s.ListOperations(ctx, source.Query{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Operations) != 10 || first.Pagination.Cursor == "" {
		t.Fatalf("first page: %d ops, cursor %q", len(first.Operations), first.Pagination.Cursor)
	}
	if !slices.IsSortedFunc(first.Operations, func(a, b logs.Operation) int { return b.CreatedAt.Compare(a.CreatedAt) }) {
		t.Fatal("operations must be newest first")
	}

	second, _ := s.ListOperations(ctx, source.Query{Limit: 10, Cursor: first.Pagination.Cursor})
	if len(second.Operations) == 0 || !second.Operations[0].CreatedAt.Before(first.Operations[9].CreatedAt) {
		t.Fatal("second page must continue with older operations")
	}

	all, _ := s.ListOperations(ctx, source.Query{Limit: 500})
	if all.Pagination.Cursor != "" || len(all.Operations) != all.Pagination.Total {
		t.Fatalf("full page: %d of %d, cursor %q", len(all.Operations), all.Pagination.Total, all.Pagination.Cursor)
	}
}

func TestFilters(t *testing.T) {
	s, c := newTest(false)
	ctx := context.Background()

	errs, _ := s.ListOperations(ctx, source.Query{Limit: 500, States: []string{logs.StateFailed, logs.StateTimeout}})
	if len(errs.Operations) == 0 {
		t.Fatal("demo history should contain failures")
	}
	for _, op := range errs.Operations {
		if !op.IsError() {
			t.Fatalf("state filter returned %s", op.State)
		}
	}

	gh, _ := s.ListOperations(ctx, source.Query{Limit: 500, Integrations: []string{"github"}, Types: []string{"action"}})
	for _, op := range gh.Operations {
		if op.IntegrationName != "github" || op.Type != "action" {
			t.Fatalf("filter returned %s %s", op.IntegrationName, op.Type)
		}
	}

	conn, _ := s.ListOperations(ctx, source.Query{Limit: 500, Connections: []string{"demo-user"}})
	for _, op := range conn.Operations {
		if op.ConnectionName != "demo-user" {
			t.Fatalf("connection filter returned %q", op.ConnectionName)
		}
	}

	recent, _ := s.ListOperations(ctx, source.Query{Limit: 500, From: c.t.Add(-15 * time.Minute)})
	all, _ := s.ListOperations(ctx, source.Query{Limit: 500})
	if recent.Pagination.Total == 0 || recent.Pagination.Total >= all.Pagination.Total {
		t.Fatalf("period filter: %d recent of %d", recent.Pagination.Total, all.Pagination.Total)
	}
}

func TestLiveOperationsProgress(t *testing.T) {
	s, c := newTest(true)
	ctx := context.Background()
	before, _ := s.ListOperations(ctx, source.Query{Limit: 500})

	c.t = c.t.Add(30 * time.Second)
	mid, _ := s.ListOperations(ctx, source.Query{Limit: 500})
	if mid.Pagination.Total <= before.Pagination.Total {
		t.Fatal("new operations should arrive in live mode")
	}
	var unfinished []string
	for _, op := range mid.Operations {
		if !op.Finished() {
			unfinished = append(unfinished, op.ID)
			if !op.EndedAt.IsZero() || op.DurationMs != nil || op.Error != nil {
				t.Fatalf("unfinished operation %s exposes end data", op.ID)
			}
		}
	}

	c.t = c.t.Add(time.Minute)
	for _, id := range unfinished {
		d, err := s.GetOperation(ctx, id, 100)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Operation.Finished() {
			t.Fatalf("%s should have finished after a minute", id)
		}
	}
}

func TestGetOperationMessages(t *testing.T) {
	s, _ := newTest(false)
	ctx := context.Background()
	errs, _ := s.ListOperations(ctx, source.Query{Limit: 1, States: []string{logs.StateFailed}})
	if len(errs.Operations) == 0 {
		t.Fatal("no failed operation")
	}
	d, err := s.GetOperation(ctx, errs.Operations[0].ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	hasError := slices.ContainsFunc(d.Messages, func(m logs.Message) bool { return m.Error != nil })
	if len(d.Messages) == 0 || !hasError {
		t.Fatalf("failed operation should have an error message: %+v", d)
	}
	// Like Nango, auth and sync failures record the error only on a message.
	if typ := d.Operation.Type; (typ == "auth" || typ == "sync") != (d.Operation.Error == nil) {
		t.Fatalf("%s operation: error on the operation = %v", typ, d.Operation.Error != nil)
	}
	if !slices.IsSortedFunc(d.Messages, func(a, b logs.Message) int { return b.CreatedAt.Compare(a.CreatedAt) }) {
		t.Fatal("messages must be newest first")
	}
	if _, err := s.GetOperation(ctx, "missing", 10); err == nil {
		t.Fatal("unknown operation must fail")
	}
}

func TestFlaky(t *testing.T) {
	c := &fakeClock{t: time.Now()}
	s := New(Options{Seed: 1, Now: c.now, Flaky: true})
	failures := 0
	for range 50 {
		if _, err := s.ListOperations(context.Background(), source.Query{}); err != nil {
			failures++
		}
	}
	if failures == 0 || failures == 50 {
		t.Fatalf("flaky source failed %d of 50 requests", failures)
	}
}

func TestConnectionsPointToFailedOperations(t *testing.T) {
	s, _ := newTest(false)
	ctx := context.Background()
	conns, err := s.ListConnections(ctx, source.ConnectionQuery{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	if len(conns) == 0 {
		t.Fatal("no connections")
	}
	broken := 0
	for _, c := range conns {
		if c.ConnectionID == "" || c.IntegrationID == "" || c.EndUser == nil {
			t.Fatalf("incomplete connection %+v", c)
		}
		for _, e := range c.Errors {
			broken++
			d, err := s.GetOperation(ctx, e.LogID, 10)
			if err != nil {
				t.Fatalf("error log %s: %v", e.LogID, err)
			}
			if !d.Operation.IsError() || d.Operation.ConnectionName != c.ConnectionID || d.Operation.IntegrationName != c.IntegrationID {
				t.Fatalf("log %s does not match connection %s/%s: %+v", e.LogID, c.IntegrationID, c.ConnectionID, d.Operation)
			}
		}
	}
	if broken == 0 {
		t.Fatal("demo should have broken connections")
	}

	gh, _ := s.ListConnections(ctx, source.ConnectionQuery{IntegrationID: "github", Limit: 500})
	for _, c := range gh {
		if c.IntegrationID != "github" {
			t.Fatalf("integration filter returned %s", c.IntegrationID)
		}
	}
	found, _ := s.ListConnections(ctx, source.ConnectionQuery{Search: "ACME", Limit: 500})
	for _, c := range found {
		if c.ConnectionID != "acme-prod" {
			t.Fatalf("search returned %s", c.ConnectionID)
		}
	}
	page, _ := s.ListConnections(ctx, source.ConnectionQuery{Limit: 2})
	if len(page) != 2 {
		t.Fatalf("limit: got %d", len(page))
	}
}
