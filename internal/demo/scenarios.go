package demo

import (
	"fmt"
	"time"
)

// All names, IDs, tokens and URLs below are fictional.

var connections = []struct{ id, endUserID, endUserName string }{
	{"demo-user", "user_0001", "Demo User"},
	{"acme-prod", "user_0002", "Acme Demo Org"},
	{"globex-staging", "user_0003", "Globex Test"},
	{"initech-dev", "user_0004", "Initech Sandbox"},
	{"hooli-trial", "user_0005", "Hooli Trial"},
}

// scenario describes one kind of operation the demo produces.
type scenario struct {
	weight      int
	typ         string
	action      string
	integration string
	script      string // sync, action or tool name
	final       string
	wait        time.Duration    // time spent in "waiting" before start
	dur         [2]time.Duration // min and max run time
	noConn      bool
	build       func(b *builder)
}

var scenarios = []scenario{
	{
		weight: 14, typ: "sync", action: "run", integration: "notion", script: "pages", final: "success",
		wait: time.Second, dur: [2]time.Duration{2 * time.Second, 7 * time.Second},
		build: func(b *builder) {
			b.log(0, "info", "Sync 'pages' started (incremental)")
			b.http(0.3, "info", "GET", "https://api.notion.com/v1/search?page_size=100", 200, nil)
			b.persist(0.8, "NotionPage", b.n(0, 40), b.n(0, 25), b.n(100, 900), b.n(0, 3))
			b.log(1, "info", "Sync 'pages' finished")
		},
	},
	{
		weight: 12, typ: "sync", action: "run", integration: "hubspot", script: "contacts", final: "success",
		wait: time.Second, dur: [2]time.Duration{3 * time.Second, 9 * time.Second},
		build: func(b *builder) {
			b.log(0, "info", "Sync 'contacts' started (incremental)")
			b.http(0.2, "info", "GET", "https://api.hubapi.com/crm/v3/objects/contacts?limit=100&archived=false", 200, nil)
			b.http(0.5, "info", "GET", "https://api.hubapi.com/crm/v3/objects/contacts?limit=100&after=200&archived=false", 200, nil)
			b.persist(0.9, "Contact", b.n(0, 60), b.n(0, 30), b.n(500, 3000), 0)
			b.log(1, "info", "Sync 'contacts' finished")
		},
	},
	{
		weight: 4, typ: "sync", action: "run", integration: "salesforce", script: "opportunities", final: "failed",
		wait: time.Second, dur: [2]time.Duration{time.Second, 3 * time.Second},
		build: func(b *builder) {
			b.log(0, "info", "Sync 'opportunities' started (incremental)")
			b.httpErr(0.5, "POST", "https://login.salesforce.com/services/oauth2/token", 400,
				"refresh_token_failed", "Token refresh failed: invalid_grant (expired access/refresh token)",
				map[string]any{"error": "invalid_grant", "error_description": "expired access/refresh token"})
			b.fail(1, "sync_failed", "Sync failed: the connection credentials are no longer valid. Ask the user to reconnect.", nil)
		},
	},
	{
		weight: 7, typ: "action", action: "run", integration: "github", script: "create-issue", final: "failed",
		dur: [2]time.Duration{400 * time.Millisecond, 1600 * time.Millisecond},
		build: func(b *builder) {
			b.log(0, "info", "Action 'create-issue' started")
			b.log(0.1, "debug", `Input: {"repo":"acme/demo-app","title":"Login button misaligned"}`)
			b.httpErr(0.6, "POST", "https://api.github.com/repos/acme/demo-app/issues", 403,
				"http_error", "403 — Resource not accessible by integration",
				map[string]any{"message": "Resource not accessible by integration", "documentation_url": "https://docs.github.com/rest/issues/issues#create-an-issue"})
			b.fail(1, "action_script_failure", "403 — insufficient permissions: the GitHub App needs the issues:write permission", map[string]any{"status": 403})
		},
	},
	{
		weight: 10, typ: "action", action: "run", integration: "linear", script: "create-issue", final: "success",
		dur: [2]time.Duration{300 * time.Millisecond, 1200 * time.Millisecond},
		build: func(b *builder) {
			b.log(0, "info", "Action 'create-issue' started")
			b.http(0.5, "info", "POST", "https://api.linear.app/graphql", 200, map[string]any{"query": "mutation IssueCreate($input: IssueCreateInput!) { ... }"})
			b.log(1, "info", "Action 'create-issue' succeeded")
		},
	},
	{
		weight: 16, typ: "proxy", action: "call", integration: "slack", script: "", final: "success",
		dur: [2]time.Duration{120 * time.Millisecond, 600 * time.Millisecond},
		build: func(b *builder) {
			b.opHTTP("POST", "https://slack.com/api/chat.postMessage", 200)
			b.http(1, "info", "POST", "https://slack.com/api/chat.postMessage", 200, map[string]any{"channel": "C0DEMO01", "text": "Deploy finished ✅"})
		},
	},
	{
		weight: 4, typ: "proxy", action: "call", integration: "slack", script: "", final: "success",
		dur: [2]time.Duration{1500 * time.Millisecond, 4 * time.Second},
		build: func(b *builder) {
			b.opHTTP("GET", "https://slack.com/api/conversations.history?channel=C0DEMO02&limit=200", 200)
			b.httpRetry(0.2, "GET", "https://slack.com/api/conversations.history?channel=C0DEMO02&limit=200", 429, 1, 3, 1000)
			b.httpRetry(0.6, "GET", "https://slack.com/api/conversations.history?channel=C0DEMO02&limit=200", 429, 2, 3, 2000)
			b.http(1, "info", "GET", "https://slack.com/api/conversations.history?channel=C0DEMO02&limit=200", 200, nil)
		},
	},
	{
		weight: 3, typ: "proxy", action: "call", integration: "google-calendar", script: "", final: "timeout",
		dur: [2]time.Duration{8 * time.Second, 12 * time.Second},
		build: func(b *builder) {
			b.opHTTP("GET", "https://www.googleapis.com/calendar/v3/calendars/primary/events?maxResults=2500&access_token=ya29.DEMOdemoDEMOdemo", 0)
			b.log(0.05, "info", "Proxy call started")
			b.fail(1, "proxy_timeout", "The provider did not respond in time (proxy timeout)", nil)
		},
	},
	{
		weight: 3, typ: "auth", action: "refresh_token", integration: "google-calendar", script: "", final: "failed",
		dur: [2]time.Duration{200 * time.Millisecond, 900 * time.Millisecond},
		build: func(b *builder) {
			b.httpErr(0.5, "POST", "https://oauth2.googleapis.com/token", 400, "refresh_token_external_error",
				"invalid_grant: Token has been expired or revoked.", map[string]any{"error": "invalid_grant", "refresh_token": "1//DEMO-not-a-real-token"})
			b.fail(1, "refresh_token_external_error", "Failed to refresh the token: invalid_grant. The connection needs to be re-authorized.", nil)
		},
	},
	{
		weight: 6, typ: "auth", action: "refresh_token", integration: "hubspot", script: "", final: "success",
		dur: [2]time.Duration{150 * time.Millisecond, 700 * time.Millisecond},
		build: func(b *builder) {
			b.http(0.5, "info", "POST", "https://api.hubapi.com/oauth/v1/token", 200, map[string]any{"grant_type": "refresh_token", "client_secret": "demo-secret"})
			b.log(1, "info", "Token refreshed")
		},
	},
	{
		weight: 8, typ: "webhook", action: "incoming", integration: "github", script: "", final: "success",
		dur: [2]time.Duration{50 * time.Millisecond, 300 * time.Millisecond},
		build: func(b *builder) {
			b.log(0, "info", "Received webhook 'issues.opened'")
			b.log(0.5, "info", "Matched 1 connection, forwarded to https://demo.example.com/webhooks/nango")
		},
	},
	{
		weight: 6, typ: "tool", action: "call", integration: "zendesk", script: "search-tickets", final: "success",
		dur: [2]time.Duration{400 * time.Millisecond, 2 * time.Second},
		build: func(b *builder) {
			b.log(0, "info", "Tool 'search-tickets' called")
			b.http(0.5, "info", "GET", "https://demo.zendesk.com/api/v2/search.json?query=status%3Aopen", 200, nil)
			b.log(1, "info", "Tool 'search-tickets' returned 12 results")
		},
	},
	{
		weight: 2, typ: "sync", action: "run", integration: "zendesk", script: "tickets", final: "cancelled",
		wait: time.Second, dur: [2]time.Duration{2 * time.Second, 5 * time.Second},
		build: func(b *builder) {
			b.log(0, "info", "Sync 'tickets' started (full)")
			b.http(0.4, "info", "GET", "https://demo.zendesk.com/api/v2/incremental/tickets/cursor.json?start_time=0", 200, nil)
			b.log(1, "warn", "Sync cancelled by a user from the dashboard")
		},
	},
	{
		weight: 3, typ: "auth", action: "create_connection", integration: "hubspot", script: "", final: "success",
		dur: [2]time.Duration{time.Second, 3 * time.Second},
		build: func(b *builder) {
			// Nango stores the connect session's user in the operation meta.
			c := connections[max(0, b.rec.conn)]
			b.rec.meta = map[string]any{"connectSession": map[string]any{"user": map[string]any{
				"id": c.endUserID, "displayName": c.endUserName, "email": c.id + "@example.com",
			}}}
			b.uiEvent(0, "[UI] User opened Connect UI")
			b.http(0.6, "info", "POST", "https://api.hubapi.com/oauth/v1/token", 200, map[string]any{"grant_type": "authorization_code", "code": "demo-code"})
			b.log(1, "info", "Connection created")
		},
	},
	{
		weight: 2, typ: "events", action: "post_connection_creation", integration: "hubspot", script: "fetch-account", final: "success",
		dur: [2]time.Duration{300 * time.Millisecond, 1200 * time.Millisecond},
		build: func(b *builder) {
			b.log(0, "info", "Event function 'fetch-account' started")
			b.http(0.5, "info", "GET", "https://api.hubapi.com/account-info/v3/details", 200, nil)
			b.log(1, "info", "Saved connection metadata")
		},
	},
	{
		weight: 1, typ: "deploy", action: "custom", integration: "", script: "", final: "success", noConn: true,
		dur: [2]time.Duration{4 * time.Second, 10 * time.Second},
		build: func(b *builder) {
			b.log(0, "info", "Deploying 7 functions")
			b.log(0.7, "info", "Compiled and uploaded functions")
			b.log(1, "info", "Deployment finished")
		},
	},
}

var totalWeight = func() int {
	t := 0
	for _, s := range scenarios {
		t += s.weight
	}
	return t
}()

// builder collects messages and operation-level fields for one record.
type builder struct {
	rec *record
	src *Source
}

func (b *builder) n(lo, hi int) int { return lo + b.src.rng.IntN(hi-lo+1) }

// at maps a fraction of the run time to a timestamp.
func (b *builder) at(frac float64) time.Time {
	run := b.rec.ended.Sub(b.rec.started)
	return b.rec.started.Add(time.Duration(float64(run) * frac))
}

func (b *builder) add(frac float64, m map[string]any) {
	b.rec.msgSeq++
	m["id"] = fmt.Sprintf("%s-m%02d", b.rec.id, b.rec.msgSeq)
	m["parentId"] = b.rec.id
	m["createdAt"] = stamp(b.at(frac))
	if _, ok := m["source"]; !ok {
		m["source"] = "internal"
	}
	b.rec.messages = append(b.rec.messages, m)
}

func (b *builder) log(frac float64, level, text string) {
	b.add(frac, map[string]any{"type": "log", "level": level, "message": text, "context": "script"})
}

// uiEvent adds a Connect UI event message with browser meta, as Nango logs it.
func (b *builder) uiEvent(frac float64, text string) {
	b.add(frac, map[string]any{"type": "log", "level": "info", "message": text,
		"meta": map[string]any{"browser": map[string]any{"name": "Chrome", "major": "131"}, "os": map[string]any{"name": "macOS"}}})
}

func requestHeaders(method string) map[string]any {
	h := map[string]any{
		"Authorization": "Bearer ghp_DEMO0000000000000000000000000000",
		"Accept":        "application/json",
		"User-Agent":    "nango-demo/1.0",
	}
	if method != "GET" {
		h["Content-Type"] = "application/json"
	}
	return h
}

func (b *builder) http(frac float64, level, method, url string, code int, body any) {
	req := map[string]any{"method": method, "url": url, "headers": requestHeaders(method)}
	if body != nil {
		req["body"] = body
	}
	b.add(frac, map[string]any{
		"type": "http", "level": level, "context": "proxy", "message": fmt.Sprintf("%s %s", method, url),
		"request":    req,
		"response":   map[string]any{"code": code, "headers": map[string]any{"content-type": "application/json", "x-request-id": fmt.Sprintf("req_%06d", b.n(1, 999999))}},
		"durationMs": b.n(40, 450),
	})
}

func (b *builder) httpRetry(frac float64, method, url string, code, attempt, maxAttempts, waited int) {
	b.add(frac, map[string]any{
		"type": "http", "level": "warn", "context": "proxy",
		"message":    fmt.Sprintf("%s %s → %d, retrying (%d/%d)", method, url, code, attempt, maxAttempts),
		"request":    map[string]any{"method": method, "url": url, "headers": requestHeaders(method)},
		"response":   map[string]any{"code": code, "headers": map[string]any{"retry-after": fmt.Sprint(waited / 1000)}},
		"retry":      map[string]any{"attempt": attempt, "max": maxAttempts, "waited": waited},
		"durationMs": b.n(40, 200),
	})
}

func (b *builder) httpErr(frac float64, method, url string, code int, errName, errMsg string, payload map[string]any) {
	e := map[string]any{"name": errName, "message": errMsg}
	if payload != nil {
		e["payload"] = payload
	}
	b.add(frac, map[string]any{
		"type": "http", "level": "error", "context": "proxy", "message": fmt.Sprintf("%s %s → %d", method, url, code),
		"request":    map[string]any{"method": method, "url": url, "headers": requestHeaders(method)},
		"response":   map[string]any{"code": code, "headers": map[string]any{"content-type": "application/json"}},
		"error":      e,
		"durationMs": b.n(60, 500),
	})
}

func (b *builder) persist(frac float64, model string, added, updated, unchanged, deleted int) {
	b.add(frac, map[string]any{
		"type": "log", "level": "info", "context": "script",
		"message": fmt.Sprintf("Saved %d records of model %s", added+updated+deleted, model),
		"persistResults": map[string]any{
			"model": model, "added": added, "updated": updated, "unchanged": unchanged, "deleted": deleted,
			"addedKeys": []any{}, "updatedKeys": []any{}, "unchangedKeys": []any{}, "deleteKeys": []any{},
		},
	})
}

// fail adds the final error message. Like Nango, auth and sync operations
// keep the error only on that message; others also set it on the operation.
func (b *builder) fail(frac float64, name, message string, payload map[string]any) {
	e := map[string]any{"name": name, "message": message}
	if payload != nil {
		e["payload"] = payload
	}
	b.add(frac, map[string]any{"type": "log", "level": "error", "context": "script", "message": message, "error": e})
	if t := b.rec.sc.typ; t != "auth" && t != "sync" {
		b.rec.err = e
	}
}

// opHTTP sets the request/response summary stored on proxy operations.
func (b *builder) opHTTP(method, url string, code int) {
	b.rec.request = map[string]any{"method": method, "url": url, "headers": requestHeaders(method)}
	if code > 0 {
		b.rec.response = map[string]any{"code": code, "headers": map[string]any{"content-type": "application/json"}}
	}
}
