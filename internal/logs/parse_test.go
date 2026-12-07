package logs

import (
	"os"
	"testing"
	"time"
)

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseOperationsPage(t *testing.T) {
	page, err := ParseOperationsPage(mustRead(t, "testdata/list_operations.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Operations) != 3 || page.Skipped != 0 {
		t.Fatalf("got %d operations, %d skipped", len(page.Operations), page.Skipped)
	}
	if page.Pagination.Total != 57 || page.Pagination.Cursor != "eyJmaXh0dXJlIjp0cnVlfQ" {
		t.Fatalf("pagination = %+v", page.Pagination)
	}

	op := page.Operations[0]
	if op.ID != "op_failed_action" || op.Kind() != "action:run" || op.State != StateFailed {
		t.Fatalf("operation = %+v", op)
	}
	if op.IntegrationName != "github-app" || op.ConnectionName != "fixture-user" || op.SyncConfigName != "create-issue" || op.EndUserName != "Fixture User" {
		t.Fatalf("names = %q %q %q %q", op.IntegrationName, op.ConnectionName, op.SyncConfigName, op.EndUserName)
	}
	if op.Error == nil || op.Error.Name != "action_script_failure" || op.Error.Payload == nil {
		t.Fatalf("error = %+v", op.Error)
	}
	if d, ok := op.Duration(); !ok || d != 1200*time.Millisecond {
		t.Fatalf("duration = %v %v", d, ok)
	}
	if !op.IsError() || !op.Finished() {
		t.Fatal("failed operation should be finished and an error")
	}
	want := time.Date(2026, 12, 1, 14, 32, 8, 120_000_000, time.UTC)
	if !op.CreatedAt.Equal(want) {
		t.Fatalf("createdAt = %v", op.CreatedAt)
	}

	proxy := page.Operations[1]
	if proxy.Request == nil || proxy.Request.Method != "POST" || proxy.Response == nil || proxy.Response.Code != 200 {
		t.Fatalf("proxy request/response = %+v %+v", proxy.Request, proxy.Response)
	}
	// No durationMs: derived from start and end.
	if d, ok := proxy.Duration(); !ok || d != 340*time.Millisecond {
		t.Fatalf("derived duration = %v %v", d, ok)
	}

	running := page.Operations[2]
	if running.Finished() || !running.EndedAt.IsZero() {
		t.Fatal("running operation must not be finished")
	}
	if _, ok := running.Duration(); ok {
		t.Fatal("running operation has no duration")
	}
}

func TestParseOperationDetail(t *testing.T) {
	d, err := ParseOperationDetail(mustRead(t, "testdata/get_operation.json"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Operation.ID != "op_failed_action" || len(d.Messages) != 2 {
		t.Fatalf("detail = %+v", d)
	}
	if _, ok := d.Operation.Raw["someFutureField"]; !ok {
		t.Fatal("unknown fields must be kept in Raw")
	}
	if d.Pagination.Cursor != "" || d.Pagination.Total != 2 {
		t.Fatalf("pagination = %+v", d.Pagination)
	}
	http := d.Messages[1]
	if http.Type != "http" || http.Request == nil || http.Request.Headers["Authorization"] == "" || http.Response.Code != 403 {
		t.Fatalf("http message = %+v", http)
	}
	if http.Retry == nil || http.Retry.Attempt != 1 || http.Retry.Max != 3 || http.Retry.Waited != 500 {
		t.Fatalf("retry = %+v", http.Retry)
	}
	if p := http.Persist; p == nil || p.Model != "Issue" || p.Added != 1 || p.Updated != 2 || p.Unchanged != 3 {
		t.Fatalf("persist = %+v", http.Persist)
	}
	if http.DurationMs == nil || *http.DurationMs != 180 {
		t.Fatalf("durationMs = %v", http.DurationMs)
	}
}

// The MCP output schema guarantees no field, so odd data must not break parsing.
func TestParseOperationsPageTolerant(t *testing.T) {
	data := []byte(`{
		"operations": [
			"not an object",
			{"id": 42, "state": "failed", "durationMs": "1500.4", "error": "plain string error", "operation": "not an object",
			 "createdAt": "yesterday", "request": {"headers": {"x-count": 3}}},
			{}
		],
		"pagination": {"total": "12"}
	}`)
	page, err := ParseOperationsPage(data)
	if err != nil {
		t.Fatal(err)
	}
	if page.Skipped != 1 || len(page.Operations) != 2 {
		t.Fatalf("got %d operations, %d skipped", len(page.Operations), page.Skipped)
	}
	op := page.Operations[0]
	if op.ID != "42" || op.Type != "" || op.Kind() != "" {
		t.Fatalf("op = %+v", op)
	}
	if op.DurationMs == nil || *op.DurationMs != 1500 {
		t.Fatalf("durationMs = %v", op.DurationMs)
	}
	if op.Error == nil || op.Error.Message != "plain string error" {
		t.Fatalf("error = %+v", op.Error)
	}
	if !op.CreatedAt.IsZero() {
		t.Fatal("unparseable time must be zero")
	}
	if op.Request.Headers["x-count"] != "3" {
		t.Fatalf("headers = %v", op.Request.Headers)
	}
	if page.Pagination.Total != 12 || page.Pagination.Cursor != "" {
		t.Fatalf("pagination = %+v", page.Pagination)
	}
}

func TestParseRejectsNonObjects(t *testing.T) {
	for _, in := range []string{``, `null`, `[]`, `{`} {
		if _, err := ParseOperationsPage([]byte(in)); err == nil {
			t.Errorf("ParseOperationsPage(%q) should fail", in)
		}
	}
	if _, err := ParseOperationDetail([]byte(`{"messages": []}`)); err == nil {
		t.Error("detail without operation should fail")
	}
}

func TestParseConnections(t *testing.T) {
	data := []byte(`{"connections": [
		{"id": 7, "connection_id": "c1", "provider_config_key": "github-app", "provider": "github",
		 "created": "2026-12-01T10:00:00.000Z", "metadata": {"b": 1, "a": {"secret": "x"}}, "tags": {"plan": "pro"},
		 "errors": [{"type": "auth", "log_id": "op_1"}, "junk"],
		 "end_user": {"id": "eu", "display_name": "N", "email": "n@example.com", "tags": null,
		              "organization": {"id": "org", "display_name": "Org"}}},
		{"connection_id": "c2", "metadata": null, "end_user": null, "errors": []},
		42
	]}`)
	conns, skipped, err := ParseConnections(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(conns) != 2 || skipped != 1 {
		t.Fatalf("got %d connections, %d skipped", len(conns), skipped)
	}
	c := conns[0]
	if c.ID != "7" || c.IntegrationID != "github-app" || c.Provider != "github" || c.Tags["plan"] != "pro" {
		t.Fatalf("connection = %+v", c)
	}
	if len(c.MetadataKeys) != 2 || c.MetadataKeys[0] != "a" {
		t.Fatalf("metadata keys = %v (only names are kept)", c.MetadataKeys)
	}
	if len(c.Errors) != 1 || c.Errors[0].LogID != "op_1" {
		t.Fatalf("errors = %+v", c.Errors)
	}
	if c.EndUser == nil || c.EndUser.Email != "n@example.com" || c.EndUser.OrgName != "Org" {
		t.Fatalf("end user = %+v", c.EndUser)
	}
	if conns[1].EndUser != nil || len(conns[1].Errors) != 0 {
		t.Fatalf("second = %+v", conns[1])
	}
}
