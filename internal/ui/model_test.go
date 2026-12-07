package ui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/w512/intop/internal/demo"
	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/redact"
	"github.com/w512/intop/internal/source"
)

type testClock struct{ t time.Time }

func (c *testClock) now() time.Time { return c.t }

// failingSource wraps a source and fails on demand.
type failingSource struct {
	source.Source
	fail bool
}

func (f *failingSource) ListOperations(ctx context.Context, q source.Query) (logs.OperationsPage, error) {
	if f.fail {
		return logs.OperationsPage{}, errors.New("connection refused")
	}
	return f.Source.ListOperations(ctx, q)
}

func newModel(t *testing.T) (Model, *testClock, *failingSource) {
	t.Helper()
	c := &testClock{t: time.Date(2026, 12, 7, 15, 0, 0, 0, time.Local)}
	src := &failingSource{Source: demo.New(demo.Options{Seed: 3, Now: c.now})}
	m := New(Config{Source: src, Interval: 5 * time.Second, PageSize: 50, Now: c.now})
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = update(t, m, m.fetchHead()())
	return m, c, src
}

func update(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, _ := m.Update(msg)
	return next.(Model)
}

// press sends a key and runs the command it returns, if it is a data fetch.
func press(t *testing.T, m Model, key string) Model {
	t.Helper()
	var msg tea.KeyPressMsg
	switch key {
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		msg = tea.KeyPressMsg{Code: tea.KeyTab}
	default:
		r := []rune(key)[0]
		msg = tea.KeyPressMsg{Code: r, Text: key}
	}
	next, cmd := m.Update(msg)
	return runCmd(t, next.(Model), cmd)
}

func screenText(m Model) string { return ansi.Strip(m.View().Content) }

func TestListShowsOperations(t *testing.T) {
	m, _, _ := newModel(t)
	if len(m.visible) == 0 {
		t.Fatal("no operations loaded")
	}
	out := screenText(m)
	for _, want := range []string{"intop", "DEMO · fictional data", "Integration", "Status", "updated"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q:\n%s", want, out)
		}
	}
	if lines := strings.Count(out, "\n") + 1; lines != 30 {
		t.Errorf("screen has %d lines, want 30", lines)
	}
}

func TestErrorsMode(t *testing.T) {
	m, _, _ := newModel(t)
	m = press(t, m, "e")
	if !m.f.errorsOnly || len(m.visible) == 0 {
		t.Fatalf("errors mode: on=%v rows=%d", m.f.errorsOnly, len(m.visible))
	}
	for _, op := range m.visible {
		if !op.IsError() {
			t.Fatalf("errors mode shows %s", op.State)
		}
	}
	if !strings.Contains(screenText(m), "errors only") {
		t.Fatal("filter bar should show errors mode")
	}
	m = press(t, m, "e")
	if m.f.errorsOnly {
		t.Fatal("e must toggle errors mode off")
	}
}

func TestClientSideTypeFilter(t *testing.T) {
	m, _, _ := newModel(t)
	for m.f.typ != "tool" {
		m = press(t, m, "t")
	}
	for _, op := range m.visible {
		if op.Type != "tool" {
			t.Fatalf("tool filter shows %s", op.Type)
		}
	}
	if !strings.Contains(screenText(m), "client-side filter") {
		t.Fatal("client-side filtering must be flagged")
	}
}

func TestParseFilter(t *testing.T) {
	ints, conns := parseFilter("github int:slack,notion conn:acme-prod c:demo-user github")
	if !slices.Equal(ints, []string{"github", "slack", "notion"}) || !slices.Equal(conns, []string{"acme-prod", "demo-user"}) {
		t.Fatalf("ints=%v conns=%v", ints, conns)
	}
}

func TestDetailMasksSecrets(t *testing.T) {
	m, _, _ := newModel(t)
	m = press(t, m, "e")
	// Find a failed operation with an HTTP message.
	for i, op := range m.visible {
		if op.IntegrationName == "github" {
			m.cursor = i
			break
		}
	}
	m = press(t, m, "enter")
	if m.screen != screenDetail || m.detail == nil {
		t.Fatalf("detail not loaded: screen=%v err=%v", m.screen, m.detailErr)
	}
	m = press(t, m, "h")
	content := ansi.Strip(m.vp.GetContent())
	for _, want := range []string{"Messages", "Error"} {
		if !strings.Contains(content, want) {
			t.Errorf("detail lacks %q", want)
		}
	}
	if strings.Contains(content, "ghp_DEMO") || strings.Contains(content, "demo-secret") {
		t.Fatalf("detail leaks a demo secret:\n%s", content)
	}
	if !strings.Contains(content, "Bearer "+redact.Mask) {
		t.Fatalf("authorization header should be shown masked:\n%s", content)
	}
	m = press(t, m, "esc")
	if m.screen != screenList {
		t.Fatal("esc must return to the list")
	}
}

func TestStaleDataOnError(t *testing.T) {
	m, c, src := newModel(t)
	rows := len(m.visible)
	src.fail = true
	c.t = c.t.Add(10 * time.Second)
	m = press(t, m, "r")
	if len(m.visible) != rows {
		t.Fatal("rows must stay visible after a failed refresh")
	}
	if out := screenText(m); !strings.Contains(out, "stale") || !strings.Contains(out, "connection refused") {
		t.Fatalf("stale marker missing:\n%s", strings.SplitN(out, "\n", 2)[0])
	}
	src.fail = false
	m = press(t, m, "r")
	if strings.Contains(screenText(m), "stale") {
		t.Fatal("stale marker must clear after a successful refresh")
	}
}

func TestStaleResponseIgnoredAfterFilterChange(t *testing.T) {
	m, _, _ := newModel(t)
	old := m.fetchHead()() // response for the current query
	m = press(t, m, "e")   // query changes
	errorsOnly := len(m.visible)
	m = update(t, m, old)
	if len(m.visible) != errorsOnly {
		t.Fatal("a response for an old query must be dropped")
	}
}

func TestNarrowTerminal(t *testing.T) {
	m, _, _ := newModel(t)
	m = update(t, m, tea.WindowSizeMsg{Width: 60, Height: 15})
	for i, line := range strings.Split(screenText(m), "\n") {
		if w := ansi.StringWidth(line); w > 60 {
			t.Fatalf("line %d is %d cells wide: %q", i, w, line)
		}
	}
}

// runCmd runs a command and feeds data messages back into the model,
// following batches and the commands those messages return. Timers are
// never part of a key's command, so this does not block.
func runCmd(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	switch out := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range out {
			m = runCmd(t, m, c)
		}
	case headMsg, moreMsg, detailMsg, connsMsg, errsMsg, errTextMsg:
		next, c := m.Update(out)
		m = runCmd(t, next.(Model), c)
	}
	return m
}

func key(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

func TestConnectionsTab(t *testing.T) {
	m, _, _ := newModel(t)
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	m = runCmd(t, next.(Model), cmd)
	if m.tab != tabConnections || !m.conns.loaded || len(m.conns.visible) == 0 {
		t.Fatalf("connections not loaded: tab=%v loaded=%v err=%v", m.tab, m.conns.loaded, m.conns.err)
	}
	// Broken connections are listed first.
	first := m.conns.visible[0]
	if len(first.Errors) == 0 {
		t.Fatal("connections with errors should come first")
	}
	out := screenText(m)
	if strings.Contains(out, "@example.com") || strings.Contains(out, first.EndUser.DisplayName) {
		t.Fatalf("end-user data must be hidden by default:\n%s", out)
	}
	if strings.Contains(out, "end_user_email="+first.ConnectionID) {
		t.Fatalf("personal tags must be hidden by default:\n%s", out)
	}
	m = press(t, m, "u")
	if !strings.Contains(screenText(m), "@example.com") {
		t.Fatal("u should reveal end-user data")
	}

	// e: only broken connections.
	m = press(t, m, "e")
	for _, c := range m.conns.visible {
		if len(c.Errors) == 0 {
			t.Fatal("errors filter shows a healthy connection")
		}
	}

	// o: open the operation behind the first error.
	m = press(t, m, "o")
	if m.screen != screenDetail || m.detail == nil || m.detail.Operation.ID != first.Errors[0].LogID {
		t.Fatalf("o should open the error operation, got screen=%v err=%v", m.screen, m.detailErr)
	}
	m = press(t, m, "esc")
	if m.tab != tabConnections {
		t.Fatal("esc should return to the connections tab")
	}

	// enter: operations of that connection, errors only because it is broken.
	m = press(t, m, "enter")
	if m.tab != tabOperations || !m.f.errorsOnly ||
		!slices.Equal(m.f.connections, []string{first.ConnectionID}) || !slices.Equal(m.f.integrations, []string{first.IntegrationID}) {
		t.Fatalf("enter should filter operations: tab=%v filters=%+v", m.tab, m.f)
	}
	for _, op := range m.visible {
		if op.ConnectionName != first.ConnectionID || !op.IsError() {
			t.Fatalf("operation %s/%s does not match", op.ConnectionName, op.State)
		}
	}
}

func TestConnectionsMissingScope(t *testing.T) {
	m, _, _ := newModel(t)
	m.src = noConnsSource{m.src}
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	m = runCmd(t, next.(Model), cmd)
	if out := screenText(m); !strings.Contains(out, "lacks the scope") || !strings.Contains(out, "see the error above") {
		t.Fatalf("missing scope should be explained:\n%s", out)
	}
	if b := backoff(m.interval, m.conns.failures); b != maxBackoff {
		t.Fatalf("missing scope should not be polled quickly, backoff %v", b)
	}
}

type noConnsSource struct{ source.Source }

func (noConnsSource) ListConnections(context.Context, source.ConnectionQuery) ([]logs.Connection, error) {
	return nil, source.ErrMissingScope
}

func TestBackoff(t *testing.T) {
	cases := []struct {
		failures int
		want     time.Duration
	}{{0, 5 * time.Second}, {1, 10 * time.Second}, {2, 20 * time.Second}, {3, 40 * time.Second}, {4, time.Minute}, {50, time.Minute}}
	for _, c := range cases {
		if got := backoff(5*time.Second, c.failures); got != c.want {
			t.Errorf("backoff(5s, %d) = %v, want %v", c.failures, got, c.want)
		}
	}
	if got := backoff(2*time.Minute, 3); got != 2*time.Minute {
		t.Errorf("an interval above the cap must be kept, got %v", got)
	}
}

func TestNoticeDismiss(t *testing.T) {
	c := &testClock{t: time.Date(2026, 12, 7, 15, 0, 0, 0, time.Local)}
	m := New(Config{Source: demo.New(demo.Options{Seed: 3, Now: c.now}), Now: c.now, Notice: "key too broad"})
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	if !strings.Contains(screenText(m), "key too broad") {
		t.Fatal("notice should be shown")
	}
	m = press(t, m, "x")
	if strings.Contains(screenText(m), "key too broad") {
		t.Fatal("x should hide the notice")
	}
}

func TestDetailHidesPersonalMeta(t *testing.T) {
	m, _, _ := newModel(t)
	for m.f.typ != "auth" {
		m = press(t, m, "t")
	}
	idx := slices.IndexFunc(m.visible, func(op logs.Operation) bool { return op.Action == "create_connection" && op.Finished() })
	if idx < 0 {
		t.Skip("no create_connection operation in this history")
	}
	m.cursor = idx
	m = press(t, m, "enter")
	content := ansi.Strip(m.vp.GetContent())
	if !strings.Contains(content, "connectSession") || strings.Contains(content, "@example.com") {
		t.Fatalf("meta must be shown with the email hidden:\n%s", content)
	}
	m = press(t, m, "u")
	if !strings.Contains(ansi.Strip(m.vp.GetContent()), "@example.com") {
		t.Fatal("u should reveal personal data in meta")
	}
}
