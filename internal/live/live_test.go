package live

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/w512/intop/internal/source"
)

const testKey = "test-key-0000"

// fakeNango is a stateless MCP server with the Management MCP tool names.
type fakeNango struct {
	mu    sync.Mutex
	calls map[string][]map[string]any // tool → arguments of each call
	auths []string
}

func (f *fakeNango) record(name string, raw json.RawMessage) {
	var args map[string]any
	_ = json.Unmarshal(raw, &args)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = map[string][]map[string]any{}
	}
	f.calls[name] = append(f.calls[name], args)
}

func (f *fakeNango) lastArgs(name string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls[name]
	if len(c) == 0 {
		return nil
	}
	return c[len(c)-1]
}

func fixture(t *testing.T, name string) any {
	t.Helper()
	b, err := os.ReadFile("../logs/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// start serves the given tools behind Bearer auth.
func (f *fakeNango) start(t *testing.T, tools []string) *httptest.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-nango", Version: "1"}, nil)
	results := map[string]func() *mcp.CallToolResult{
		toolListOperations: func() *mcp.CallToolResult {
			return &mcp.CallToolResult{StructuredContent: fixture(t, "list_operations.json")}
		},
		toolGetOperation: func() *mcp.CallToolResult {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "Operation not found"}}}
		},
		toolListConnections: func() *mcp.CallToolResult {
			return &mcp.CallToolResult{StructuredContent: map[string]any{"connections": []any{
				map[string]any{"id": 1, "connection_id": "c1", "provider_config_key": "github", "provider": "github",
					"created": "2026-12-01T10:00:00.000Z", "metadata": nil, "tags": map[string]any{},
					"errors":   []any{map[string]any{"type": "auth", "log_id": "op_1"}},
					"end_user": map[string]any{"id": "eu", "display_name": "N", "email": "n@example.com", "tags": nil, "organization": nil}},
			}}}
		},
	}
	for _, name := range tools {
		result := results[name]
		if result == nil {
			result = func() *mcp.CallToolResult { return &mcp.CallToolResult{} }
		}
		server.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				f.record(req.Params.Name, req.Params.Arguments)
				return result(), nil
			})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true})

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.auths = append(f.auths, r.Header.Get("Authorization"))
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func connectTo(t *testing.T, url, key string) (*Source, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Connect(ctx, Options{Endpoint: url, APIKey: key})
	if s != nil {
		t.Cleanup(func() { s.Close() })
	}
	return s, err
}

var allTools = []string{toolListOperations, toolGetOperation, toolListConnections, "syncs_trigger", "docs_search"}

func TestConnectReadsCapabilities(t *testing.T) {
	f := &fakeNango{}
	ts := f.start(t, allTools)
	s, err := connectTo(t, ts.URL, testKey)
	if err != nil {
		t.Fatal(err)
	}
	c := s.Capabilities()
	if !c.Logs || !c.Connections || !slices.Equal(c.ExtraTools, []string{"syncs_trigger"}) {
		t.Fatalf("capabilities = %+v", c)
	}
	for _, a := range f.auths {
		if a != "Bearer "+testKey {
			t.Fatalf("request without the key: %q", a)
		}
	}
}

func TestConnectRejectsBadKey(t *testing.T) {
	f := &fakeNango{}
	ts := f.start(t, allTools)
	_, err := connectTo(t, ts.URL, "wrong-key")
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "wrong-key") {
		t.Fatal("the key must not appear in errors")
	}
}

func TestConnectNeedsLogsScope(t *testing.T) {
	f := &fakeNango{}
	ts := f.start(t, []string{toolListConnections})
	_, err := connectTo(t, ts.URL, testKey)
	if err == nil || !strings.Contains(err.Error(), "environment:logs:read") {
		t.Fatalf("err = %v", err)
	}
}

func TestListOperationsArgumentsAndParsing(t *testing.T) {
	f := &fakeNango{}
	ts := f.start(t, allTools)
	s, err := connectTo(t, ts.URL, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if s.Environment() != "from API key" {
		t.Fatalf("environment before data = %q", s.Environment())
	}

	from := time.Date(2026, 12, 1, 12, 0, 0, 0, time.FixedZone("X", 3*3600))
	page, err := s.ListOperations(context.Background(), source.Query{
		States: []string{"failed", "timeout"}, Types: []string{"action"},
		Integrations: []string{"github"}, Connections: []string{"c1"},
		From: from, Limit: 900, Cursor: "abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Operations) != 3 || page.Pagination.Total != 57 {
		t.Fatalf("page = %d ops, total %d", len(page.Operations), page.Pagination.Total)
	}
	if s.Environment() != "dev" {
		t.Fatalf("environment = %q, want it learned from the data", s.Environment())
	}

	args := f.lastArgs(toolListOperations)
	want := `{"connections":["c1"],"cursor":"abc","integrations":["github"],"limit":500,"operations":[{"type":"action"}],"period":{"from":"2026-12-01T09:00:00.000Z"},"states":["failed","timeout"]}`
	if got, _ := json.Marshal(args); string(got) != want {
		t.Fatalf("arguments\n got %s\nwant %s", got, want)
	}
}

func TestToolErrorIsReported(t *testing.T) {
	f := &fakeNango{}
	ts := f.start(t, allTools)
	s, err := connectTo(t, ts.URL, testKey)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.GetOperation(context.Background(), "missing", 10)
	if err == nil || !strings.Contains(err.Error(), "Operation not found") {
		t.Fatalf("err = %v", err)
	}
	if got := f.lastArgs(toolGetOperation); got["operationId"] != "missing" {
		t.Fatalf("arguments = %v", got)
	}
}

func TestConnections(t *testing.T) {
	f := &fakeNango{}
	ts := f.start(t, allTools)
	s, err := connectTo(t, ts.URL, testKey)
	if err != nil {
		t.Fatal(err)
	}
	conns, err := s.ListConnections(context.Background(), source.ConnectionQuery{Search: "c", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	if len(conns) != 1 || conns[0].ConnectionID != "c1" || len(conns[0].Errors) != 1 || conns[0].Errors[0].LogID != "op_1" {
		t.Fatalf("connections = %+v", conns)
	}
	if conns[0].EndUser == nil || conns[0].EndUser.Email != "n@example.com" {
		t.Fatalf("end user = %+v", conns[0].EndUser)
	}

	f2 := &fakeNango{}
	ts2 := f2.start(t, []string{toolListOperations, toolGetOperation})
	s2, err := connectTo(t, ts2.URL, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s2.ListConnections(context.Background(), source.ConnectionQuery{}); !errors.Is(err, source.ErrMissingScope) {
		t.Fatalf("err = %v, want ErrMissingScope", err)
	}
}

func TestReconnectAfterServerRestart(t *testing.T) {
	f := &fakeNango{}
	ts := f.start(t, allTools)
	s, err := connectTo(t, ts.URL, testKey)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a dropped session.
	s.mu.Lock()
	s.session.Close()
	s.mu.Unlock()
	if _, err := s.ListOperations(context.Background(), source.Query{Limit: 5}); err != nil {
		t.Fatalf("call after a closed session should reconnect: %v", err)
	}
}
