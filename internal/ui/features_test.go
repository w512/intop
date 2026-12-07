package ui

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/w512/intop/internal/logs"
)

func TestErrorKey(t *testing.T) {
	same := [][2]string{
		{"Operation 1796658169304_wRgaqF9J failed", "Operation 1796658169304_xYzaqF9K failed"},
		{"timed out after 30000ms", "timed out after 45000ms"},
		{"connection 3f2b8c1e-1d2a-4b5c-9e8f-0a1b2c3d4e5f not found", "connection 0b9e8a7c-2f3d-4e5f-8a9b-1c2d3e4f5a6b not found"},
		{"  Too many   requests ", "Too many requests"},
	}
	for _, c := range same {
		if a, b := errorKey(c[0]), errorKey(c[1]); a != b {
			t.Errorf("should group together:\n  %q → %q\n  %q → %q", c[0], a, c[1], b)
		}
	}
	different := [][2]string{
		{"HTTP 429 Too Many Requests", "HTTP 500 Internal Server Error"},
		{"403 — insufficient permissions", "404 — not found"},
		{"invalid_grant", "invalid_client"},
	}
	for _, c := range different {
		if errorKey(c[0]) == errorKey(c[1]) {
			t.Errorf("should not group together: %q and %q", c[0], c[1])
		}
	}
}

func TestGroupErrors(t *testing.T) {
	at := func(min int) time.Time { return time.Date(2026, 12, 7, 15, min, 0, 0, time.UTC) }
	ops := []logs.Operation{ // newest first
		{ID: "a", State: logs.StateFailed, IntegrationName: "github", ConnectionName: "c1", CreatedAt: at(5), Error: &logs.Error{Message: "HTTP 429 after 1200ms"}},
		{ID: "b", State: logs.StateFailed, IntegrationName: "slack", ConnectionName: "c2", CreatedAt: at(4), Error: &logs.Error{Message: "invalid_grant"}},
		{ID: "c", State: logs.StateFailed, IntegrationName: "github", ConnectionName: "c3", CreatedAt: at(3), Error: &logs.Error{Message: "HTTP 429 after 3400ms"}},
		{ID: "d", State: logs.StateTimeout, IntegrationName: "hubspot", ConnectionName: "c1", CreatedAt: at(2)},
		{ID: "e", State: logs.StateFailed, IntegrationName: "hubspot", ConnectionName: "c1", CreatedAt: at(1), Error: &logs.Error{Message: "HTTP 429 after 99999ms"}},
	}
	e := errState{texts: map[string]string{}}
	groups, unknown := groupErrors(ops, e.errText)
	if unknown != 1 || len(groups) != 2 {
		t.Fatalf("before reading d: groups %d, unknown %d", len(groups), unknown)
	}
	e.texts["d"] = ""
	groups, unknown = groupErrors(ops, e.errText)
	if unknown != 0 || len(groups) != 3 {
		t.Fatalf("groups %d, unknown %d", len(groups), unknown)
	}
	g := groups[0]
	if g.count != 3 || g.newestID != "a" || !g.last.Equal(at(5)) || !g.first.Equal(at(1)) ||
		strings.Join(g.integrations, ",") != "github,hubspot" || g.connections != 2 {
		t.Fatalf("largest group wrong: %+v", g)
	}
	if groups[2].text != "Timed out — no error message recorded" {
		t.Fatalf("timeout without a message: %q", groups[2].text)
	}
}

func TestErrorsTab(t *testing.T) {
	m, _, _ := newModel(t)
	m = press(t, m, "tab")
	if m.tab != tabErrors || !m.errs.loaded {
		t.Fatalf("errors tab not loaded: tab=%v err=%v", m.tab, m.errs.err)
	}
	if m.errs.unknown != 0 || m.errs.inflight != 0 {
		t.Fatalf("error texts not all read: unknown=%d inflight=%d", m.errs.unknown, m.errs.inflight)
	}
	if len(m.errs.groups) < 2 {
		t.Fatalf("expected several groups, got %d", len(m.errs.groups))
	}
	total := 0
	for i, g := range m.errs.groups {
		total += g.count
		if i > 0 && g.count > m.errs.groups[i-1].count {
			t.Fatal("groups should be sorted by count")
		}
	}
	if total != len(m.errs.ops) {
		t.Fatalf("groups cover %d of %d failures", total, len(m.errs.ops))
	}
	out := screenText(m)
	if !strings.Contains(out, "failures in") || !strings.Contains(out, m.errs.groups[0].text[:20]) {
		t.Fatalf("errors tab not rendered:\n%s", out)
	}

	// Errors recorded only on a message are found through the messages.
	fromMessages := false
	for _, op := range m.errs.ops {
		if op.Error == nil && m.errs.texts[op.ID] != "" {
			fromMessages = true
		}
	}
	if !fromMessages {
		t.Fatal("expected some error texts read from messages")
	}

	// enter: the Operations tab filtered to the group.
	g := m.errs.groups[0]
	m = press(t, m, "enter")
	if m.tab != tabOperations || m.f.group != g.key || !m.f.errorsOnly {
		t.Fatalf("enter should filter operations by group: tab=%v f=%+v", m.tab, m.f)
	}
	if len(m.visible) == 0 {
		t.Fatal("no operations in the group")
	}
	for _, op := range m.visible {
		if !m.inGroup(op) {
			t.Fatalf("operation %s is not in the group", op.ID)
		}
	}
	if !strings.Contains(screenText(m), "local filter") {
		t.Fatal("the filter line should show the group filter")
	}
	m = press(t, m, "c")
	if m.f.group != "" {
		t.Fatal("c should clear the group filter")
	}
}

func TestHelpOverlay(t *testing.T) {
	m, _, _ := newModel(t)
	m = press(t, m, "?")
	if out := screenText(m); !m.help || !strings.Contains(out, "Everywhere") || !strings.Contains(out, "copy the operation ID") {
		t.Fatalf("help not shown:\n%s", out)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	m = next.(Model)
	if m.help || cmd != nil {
		t.Fatal("a key should close the help without quitting")
	}
	m = press(t, m, "tab")
	m = press(t, m, "?")
	if !strings.Contains(screenText(m), "grouped by error") {
		t.Fatal("help should describe the current tab")
	}
}

func TestFindMatchesStyled(t *testing.T) {
	content := "first line\n\x1b[1mHel\x1b[0mlo \x1b[31mworld\x1b[0m, hello"
	got := findMatches(content, "HELLO")
	if len(got) != 2 {
		t.Fatalf("matches: %v", got)
	}
	if s := ansi.Strip(content[got[0][0]:got[0][1]]); s != "Hello" {
		t.Fatalf("first match covers %q", s)
	}
	if s := content[got[1][0]:got[1][1]]; s != "hello" {
		t.Fatalf("second match covers %q", s)
	}
	if findMatches(content, "") != nil || len(findMatches(content, "absent")) != 0 {
		t.Fatal("empty or absent queries should match nothing")
	}
}

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m = update(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func TestFindInDetail(t *testing.T) {
	m, _, _ := newModel(t)
	m = press(t, m, "enter")
	if m.detail == nil || len(m.detail.Messages) == 0 {
		t.Fatal("detail not loaded")
	}
	m = press(t, m, "/")
	if !m.editing || !strings.Contains(screenText(m), "find ›") {
		t.Fatal("/ should ask for search text")
	}
	m = typeText(t, m, "INFO")
	m = press(t, m, "enter")
	if m.findQuery != "INFO" || m.findCount == 0 {
		t.Fatalf("search found nothing: query %q count %d", m.findQuery, m.findCount)
	}
	if out := screenText(m); !strings.Contains(out, "match") || strings.Contains(out, "…") {
		t.Fatal("the footer should show the match count")
	}
	m = press(t, m, "n")
	m = press(t, m, "N")

	// A refresh keeps the search.
	m = update(t, m, m.fetchDetail(m.detailID)())
	if m.findCount == 0 {
		t.Fatal("search lost after refresh")
	}

	m = press(t, m, "/")
	m = typeText(t, m, "zzzz-not-there")
	m = press(t, m, "enter")
	if m.findCount != 0 || !strings.Contains(screenText(m), "No matches") {
		t.Fatal("a missing text should say so")
	}

	m = press(t, m, "esc")
	if m.screen != screenDetail || m.findQuery != "" {
		t.Fatal("esc should first clear the search")
	}
	m = press(t, m, "esc")
	if m.screen != screenList {
		t.Fatal("second esc should go back")
	}
}

func TestCopyAndDashboard(t *testing.T) {
	m, _, _ := newModel(t)
	var copied []string
	m.cfg.Clipboard = func(s string) error { copied = append(copied, s); return nil }
	var opened []string
	m.cfg.OpenURL = func(u string) error { opened = append(opened, u); return nil }

	op, _ := m.selected()
	m = press(t, m, "y")
	if len(copied) != 1 || copied[0] != op.ID {
		t.Fatalf("y should copy the operation ID, got %q", copied)
	}
	if !strings.Contains(screenText(m), "Copied operation ID") {
		t.Fatal("copy should be confirmed")
	}

	m = press(t, m, "Y")
	var v map[string]any
	if err := json.Unmarshal([]byte(copied[1]), &v); err != nil || v["id"] != op.ID {
		t.Fatalf("Y should copy the operation as JSON: %v %q", err, copied[1])
	}

	// Detail: JSON includes the messages and masks secrets.
	m = press(t, m, "enter")
	m = press(t, m, "Y")
	if !strings.Contains(copied[2], `"messages"`) || !strings.Contains(copied[2], `"operation"`) {
		t.Fatal("detail Y should include the messages")
	}
	for _, secret := range []string{"ghp_", "xoxb-", "Bearer ey"} {
		if strings.Contains(copied[2], secret) {
			t.Fatalf("copied JSON leaks %q", secret)
		}
	}

	// Demo data has no dashboard.
	m = press(t, m, "O")
	if len(opened) != 0 || !strings.Contains(screenText(m), "No dashboard") {
		t.Fatal("O on demo data should explain there is no dashboard")
	}
	m.cfg.DashboardURL = "https://app.nango.dev/"
	m = press(t, m, "O")
	if len(opened) != 1 {
		t.Fatal("O should open the dashboard")
	}
	u, err := url.Parse(opened[0])
	if err != nil || u.Host != "app.nango.dev" || !strings.HasSuffix(u.Path, "/logs") ||
		u.Query().Get("operationId") != m.detail.Operation.ID || u.Query().Get("from") == "" {
		t.Fatalf("dashboard link: %s", opened[0])
	}

	// The status message goes away.
	m.now = func() time.Time { return time.Now().Add(time.Hour) }
	if strings.Contains(screenText(m), "Opened in") {
		t.Fatal("status message should expire")
	}
}

func TestDashboardURL(t *testing.T) {
	op := logs.Operation{
		ID:        "1796666175438_M8UdATXE",
		CreatedAt: time.Date(2026, 12, 7, 17, 56, 15, 0, time.UTC),
		EndedAt:   time.Date(2026, 12, 7, 17, 56, 42, 0, time.UTC),
	}
	got := dashboardURL("https://app.nango.dev", "dev", op)
	want := "https://app.nango.dev/dev/logs?from=2026-12-07T16%3A56%3A15.000Z&operationId=1796666175438_M8UdATXE&to=2026-12-07T18%3A56%3A42.000Z"
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
}

func TestErrorLinePayloadStatus(t *testing.T) {
	e := &logs.Error{Name: "NangoError", Message: "An error occurred during an HTTP call",
		Payload: map[string]any{"status": json.Number("404"), "code": "object_not_found", "message": "Could not find page"}}
	if got := errorLine(e); got != "NangoError — An error occurred during an HTTP call (404 object_not_found)" {
		t.Fatalf("got %q", got)
	}
	e500 := *e
	e500.Payload = map[string]any{"status": 500.0, "code": "internal_server_error"}
	if errorKey(errorLine(e)) == errorKey(errorLine(&e500)) {
		t.Fatal("a 404 and a 500 from the same action should be different groups")
	}
}

func TestErrorLineTypeOnly(t *testing.T) {
	// A failed sync as Nango records it on the operation.
	e := &logs.Error{Type: "script_internal_error", Payload: map[string]any{
		"name": "Error", "message": "Metadata must include data_source_id: string or array of strings",
	}}
	want := "script_internal_error — Metadata must include data_source_id: string or array of strings"
	if got := errorLine(e); got != want {
		t.Fatalf("got %q", got)
	}
}
