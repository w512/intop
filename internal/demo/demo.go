// Package demo is a fully local source of fictional Nango log data. It needs
// no account, key or network. Operations move through waiting → running →
// final state in real time and new ones keep arriving, so refreshing and
// error filtering can be tried out.
//
// Responses are built as the JSON the Management MCP tools return and read
// back with the same parser the live mode uses.
package demo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/source"
)

// Options configures the demo source.
type Options struct {
	Seed    uint64           // random seed; the same seed gives the same history
	Now     func() time.Time // clock; defaults to time.Now
	History time.Duration    // how much past activity to generate; default 6h
	Latency time.Duration    // simulated request latency; 0 disables it
	Flaky   bool             // fail about one request in five to show stale data handling
	Live    bool             // keep generating new operations as time passes
}

// Source implements source.Source with generated data.
type Source struct {
	mu       sync.Mutex
	rng      *rand.Rand
	now      func() time.Time
	opts     Options
	records  []*record // oldest first
	lastTick time.Time
	seq      int
}

type record struct {
	id                      string
	sc                      *scenario
	conn                    int // index in connections, -1 for none
	created, started, ended time.Time

	err      map[string]any
	meta     map[string]any
	request  map[string]any
	response map[string]any
	messages []map[string]any // in creation order
	msgSeq   int
}

var _ source.Source = (*Source)(nil)

// ErrSimulated is returned by a flaky demo source.
var ErrSimulated = errors.New("demo: simulated network error (connection reset by peer)")

// New creates a demo source with its history already generated.
func New(opts Options) *Source {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.History <= 0 {
		opts.History = 6 * time.Hour
	}
	s := &Source{
		rng:  rand.New(rand.NewPCG(opts.Seed, opts.Seed^0x9e3779b97f4a7c15)),
		now:  opts.Now,
		opts: opts,
	}

	now := s.now()
	// About one operation every two minutes over the history window,
	// denser in the last half hour so the first screen looks alive.
	for t := now.Add(-opts.History); t.Before(now); {
		gap := time.Duration(30+s.rng.IntN(180)) * time.Second
		if now.Sub(t) < 30*time.Minute {
			gap = time.Duration(5+s.rng.IntN(40)) * time.Second
		}
		t = t.Add(gap)
		if t.After(now) {
			break
		}
		s.spawn(t)
	}
	s.lastTick = now
	return s
}

// Environment implements source.Source.
func (s *Source) Environment() string { return "demo" }

// Demo implements source.Source.
func (s *Source) Demo() bool { return true }

// ListOperations implements source.Source with the filtering rules of
// logs_list_operations: newest first, cursor pagination, default 24h period.
func (s *Source) ListOperations(ctx context.Context, q source.Query) (logs.OperationsPage, error) {
	if err := s.simulateNetwork(ctx); err != nil {
		return logs.OperationsPage{}, err
	}

	s.mu.Lock()
	now := s.now()
	s.advance(now)

	limit := q.Limit
	if limit <= 0 {
		limit = 25
	}
	limit = min(limit, 500)
	from, to := q.From, q.To
	if from.IsZero() {
		from = now.Add(-24 * time.Hour)
	}
	if to.IsZero() {
		to = now
	}

	var matched []map[string]any
	for i := len(s.records) - 1; i >= 0; i-- {
		r := s.records[i]
		if r.created.After(now) || r.created.Before(from) || r.created.After(to) {
			continue
		}
		state := r.stateAt(now)
		if len(q.States) > 0 && !slices.Contains(q.States, state) {
			continue
		}
		if len(q.Types) > 0 && !slices.Contains(q.Types, r.sc.typ) {
			continue
		}
		if len(q.Integrations) > 0 && !slices.Contains(q.Integrations, r.sc.integration) {
			continue
		}
		if len(q.Connections) > 0 && (r.conn < 0 || !slices.Contains(q.Connections, connections[r.conn].id)) {
			continue
		}
		matched = append(matched, r.operationJSON(now))
	}
	s.mu.Unlock()

	offset := decodeCursor(q.Cursor)
	offset = min(offset, len(matched))
	end := min(offset+limit, len(matched))
	var cursor any
	if end < len(matched) {
		cursor = encodeCursor(end)
	}

	body, err := json.Marshal(map[string]any{
		"operations": matched[offset:end],
		"pagination": map[string]any{"total": len(matched), "cursor": cursor},
	})
	if err != nil {
		return logs.OperationsPage{}, err
	}
	return logs.ParseOperationsPage(body)
}

// GetOperation implements source.Source. Messages are newest first, as in
// logs_get_operation; only messages already "written" by now are returned.
func (s *Source) GetOperation(ctx context.Context, id string, messageLimit int) (logs.OperationDetail, error) {
	if err := s.simulateNetwork(ctx); err != nil {
		return logs.OperationDetail{}, err
	}

	s.mu.Lock()
	now := s.now()
	s.advance(now)
	var rec *record
	for _, r := range s.records {
		if r.id == id {
			rec = r
			break
		}
	}
	if rec == nil {
		s.mu.Unlock()
		return logs.OperationDetail{}, errors.New("operation not found")
	}
	if messageLimit <= 0 {
		messageLimit = 25
	}
	var msgs []map[string]any
	for i := len(rec.messages) - 1; i >= 0; i-- {
		m := rec.messages[i]
		if t, _ := time.Parse(time.RFC3339Nano, m["createdAt"].(string)); t.After(now) {
			continue
		}
		msgs = append(msgs, m)
	}
	total := len(msgs)
	var cursor any
	if len(msgs) > messageLimit {
		msgs = msgs[:messageLimit]
		cursor = encodeCursor(messageLimit)
	}
	op := rec.operationJSON(now)
	s.mu.Unlock()

	body, err := json.Marshal(map[string]any{
		"operation":  op,
		"messages":   msgs,
		"pagination": map[string]any{"total": total, "cursor": cursor},
	})
	if err != nil {
		return logs.OperationDetail{}, err
	}
	return logs.ParseOperationDetail(body)
}

func (s *Source) simulateNetwork(ctx context.Context) error {
	if s.opts.Latency > 0 {
		s.mu.Lock()
		d := s.opts.Latency/2 + time.Duration(s.rng.Int64N(int64(s.opts.Latency)))
		s.mu.Unlock()
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if s.opts.Flaky {
		s.mu.Lock()
		fail := s.rng.IntN(5) == 0
		s.mu.Unlock()
		if fail {
			return ErrSimulated
		}
	}
	return nil
}

// advance generates operations that "arrived" since the last call.
// Callers hold s.mu.
func (s *Source) advance(now time.Time) {
	if !s.opts.Live || !now.After(s.lastTick) {
		return
	}
	from := s.lastTick
	if now.Sub(from) > 2*time.Minute {
		from = now.Add(-2 * time.Minute)
	}
	// Roughly one new operation every three seconds.
	for t := from.Add(time.Second); !t.After(now); t = t.Add(time.Second) {
		if s.rng.IntN(3) == 0 {
			s.spawn(t.Add(-time.Duration(s.rng.IntN(1000)) * time.Millisecond))
		}
	}
	s.lastTick = now
}

func (s *Source) spawn(created time.Time) {
	pick := s.rng.IntN(totalWeight)
	var sc *scenario
	for i := range scenarios {
		if pick < scenarios[i].weight {
			sc = &scenarios[i]
			break
		}
		pick -= scenarios[i].weight
	}

	s.seq++
	r := &record{
		id:      fmt.Sprintf("demo%04d%s", s.seq, strconv.FormatUint(s.rng.Uint64()%(1<<30), 36)),
		sc:      sc,
		conn:    -1,
		created: created,
	}
	if !sc.noConn {
		r.conn = s.rng.IntN(len(connections))
	}
	r.started = created.Add(sc.wait)
	run := sc.dur[0] + time.Duration(s.rng.Int64N(int64(sc.dur[1]-sc.dur[0])+1))
	r.ended = r.started.Add(run)
	sc.build(&builder{rec: r, src: s})
	s.records = append(s.records, r)
}

func (r *record) stateAt(now time.Time) string {
	switch {
	case now.Before(r.started):
		return logs.StateWaiting
	case now.Before(r.ended):
		return logs.StateRunning
	default:
		return r.sc.final
	}
}

// operationJSON renders the record as an OperationRow seen at time now.
func (r *record) operationJSON(now time.Time) map[string]any {
	state := r.stateAt(now)
	finished := state != logs.StateWaiting && state != logs.StateRunning

	level := "info"
	if state == logs.StateFailed || state == logs.StateTimeout {
		level = "error"
	} else if state == logs.StateCancelled {
		level = "warn"
	}

	op := map[string]any{
		"id":              r.id,
		"source":          "internal",
		"level":           level,
		"type":            "operation",
		"message":         r.sc.typ + " " + r.sc.action,
		"operation":       map[string]any{"type": r.sc.typ, "action": r.sc.action},
		"state":           state,
		"accountId":       0,
		"accountName":     "demo-account",
		"environmentId":   0,
		"environmentName": "demo",
		"createdAt":       stamp(r.created),
		"updatedAt":       stamp(r.created),
		"startedAt":       nil,
		"endedAt":         nil,
		"expiresAt":       stamp(r.created.Add(30 * 24 * time.Hour)),
	}
	if r.sc.integration != "" {
		op["providerName"] = r.sc.integration
		op["integrationName"] = r.sc.integration
	}
	if r.conn >= 0 {
		c := connections[r.conn]
		op["connectionName"] = c.id
		op["endUserId"] = c.endUserID
		op["endUserName"] = c.endUserName
	}
	if r.sc.script != "" {
		op["syncConfigName"] = r.sc.script
	}
	if r.request != nil {
		op["request"] = r.request
	}
	if r.meta != nil {
		op["meta"] = r.meta
	}
	if !now.Before(r.started) {
		op["startedAt"] = stamp(r.started)
		op["updatedAt"] = stamp(r.started)
	}
	if finished {
		op["endedAt"] = stamp(r.ended)
		op["updatedAt"] = stamp(r.ended)
		op["durationMs"] = r.ended.Sub(r.started).Milliseconds()
		if r.err != nil {
			op["error"] = r.err
		}
		if r.response != nil {
			op["response"] = r.response
		}
	}
	return op
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z07:00") }

func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte("demo:" + strconv.Itoa(offset)))
}

func decodeCursor(c string) int {
	if c == "" {
		return 0
	}
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil || len(b) < 5 {
		return 0
	}
	n, err := strconv.Atoi(string(b[5:]))
	if err != nil || n < 0 {
		return 0
	}
	return n
}
