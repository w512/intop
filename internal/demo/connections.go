package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/source"
)

// demoPlans gives each fictional connection a tag value.
var demoPlans = []string{"free", "pro", "enterprise", "pro", "trial"}

// ListConnections implements source.Source in the shape of connections_list.
//
// A connection is a (connection ID, integration) pair that appears in the
// generated operations. Its active errors point to the latest failed auth or
// sync operation, as Nango's errors[].log_id does, so the UI can jump from a
// broken connection to the operation that broke it.
func (s *Source) ListConnections(ctx context.Context, q source.ConnectionQuery) ([]logs.Connection, error) {
	if err := s.simulateNetwork(ctx); err != nil {
		return nil, err
	}

	s.mu.Lock()
	now := s.now()
	s.advance(now)

	type key struct {
		conn        int
		integration string
	}
	type entry struct {
		first            time.Time
		lastAuth         *record
		lastSync         *record
		authOK, syncOK   bool
		authSet, syncSet bool
	}
	entries := map[key]*entry{}
	for _, r := range s.records { // oldest first
		if r.conn < 0 || r.sc.integration == "" || r.created.After(now) {
			continue
		}
		k := key{r.conn, r.sc.integration}
		e := entries[k]
		if e == nil {
			e = &entry{first: r.created}
			entries[k] = e
		}
		state := r.stateAt(now)
		if state == logs.StateWaiting || state == logs.StateRunning {
			continue
		}
		switch r.sc.typ {
		case "auth":
			e.lastAuth, e.authSet, e.authOK = r, true, state == logs.StateSuccess
		case "sync":
			e.lastSync, e.syncSet, e.syncOK = r, true, state == logs.StateSuccess || state == logs.StateCancelled
		}
	}

	keys := make([]key, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].integration != keys[j].integration {
			return keys[i].integration < keys[j].integration
		}
		return connections[keys[i].conn].id < connections[keys[j].conn].id
	})

	var items []map[string]any
	for n, k := range keys {
		c := connections[k.conn]
		e := entries[k]
		if q.IntegrationID != "" && q.IntegrationID != k.integration {
			continue
		}
		if q.Search != "" && !matchesSearch(q.Search, c.id, c.endUserID, c.endUserName, k.integration) {
			continue
		}
		errs := []any{}
		if e.authSet && !e.authOK {
			errs = append(errs, map[string]any{"type": "auth", "log_id": e.lastAuth.id})
		}
		if e.syncSet && !e.syncOK {
			errs = append(errs, map[string]any{"type": "sync", "log_id": e.lastSync.id})
		}
		items = append(items, map[string]any{
			"id":                  1000 + n,
			"connection_id":       c.id,
			"provider_config_key": k.integration,
			"provider":            k.integration,
			// Connections predate the generated history by a few days.
			"created":  stamp(e.first.Add(-time.Duration(24*(k.conn+2)) * time.Hour)),
			"metadata": map[string]any{"workspace_id": fmt.Sprintf("ws_demo_%d", k.conn), "region": "eu"},
			// Nango copies end-user fields into tags, as seen on Nango Cloud.
			"tags": map[string]any{
				"plan":                  demoPlans[k.conn%len(demoPlans)],
				"end_user_id":           c.endUserID,
				"end_user_display_name": c.endUserName,
				"end_user_email":        c.id + "@example.com",
			},
			"errors": errs,
			"end_user": map[string]any{
				"id":           c.endUserID,
				"display_name": c.endUserName,
				"email":        c.id + "@example.com",
				"tags":         nil,
				"organization": map[string]any{"id": "org_" + c.id, "display_name": c.endUserName + " Inc."},
			},
		})
	}
	s.mu.Unlock()

	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	start := min(q.Page*limit, len(items))
	end := min(start+limit, len(items))

	body, err := json.Marshal(map[string]any{"connections": items[start:end]})
	if err != nil {
		return nil, err
	}
	conns, _, err := logs.ParseConnections(body)
	return conns, err
}

func matchesSearch(search string, fields ...string) bool {
	search = strings.ToLower(search)
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), search) {
			return true
		}
	}
	return false
}
