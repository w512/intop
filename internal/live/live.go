// Package live reads Nango Cloud data through the Management MCP server
// (https://mcp.nango.dev/mcp) with an Environment API key.
//
// Only read-only tools are called: logs_list_operations, logs_get_operation
// and connections_list. The key authenticates one environment, so no
// environment argument is sent and data from different environments cannot
// mix.
package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/source"
)

// DefaultEndpoint is the Nango Cloud Management MCP server.
const DefaultEndpoint = "https://mcp.nango.dev/mcp"

// Tool names.
const (
	toolListOperations  = "logs_list_operations"
	toolGetOperation    = "logs_get_operation"
	toolListConnections = "connections_list"
)

// readTools are the tools intop calls. Every other tool the key exposes
// is reported as excess permission.
var readTools = []string{toolListOperations, toolGetOperation, toolListConnections}

// harmlessTools need no environment permission (documentation, provider
// catalog), so their presence says nothing about the key's scopes.
var harmlessTools = []string{"docs_search", "docs_query_filesystem", "providers_get", "environments_list"}

// Options configures the live source.
type Options struct {
	Endpoint   string
	APIKey     string
	Version    string       // client version sent in initialize
	HTTPClient *http.Client // optional; its transport is wrapped to add the key
}

// Capabilities describes what the API key allows, from tools/list. The
// server hides tools whose scopes the key lacks.
type Capabilities struct {
	Logs        bool     // logs_list_operations and logs_get_operation
	Connections bool     // connections_list
	ExtraTools  []string // tools beyond what intop needs, e.g. write tools
}

// Source implements source.Source over the Management MCP.
type Source struct {
	opts      Options
	client    *mcp.Client
	transport *authTransport
	caps      Capabilities
	envName   atomic.Value // string

	mu      sync.Mutex
	session *mcp.ClientSession
}

var _ source.Source = (*Source)(nil)

// Connect opens a session, reads the available tools and checks that the
// key can read logs.
func Connect(ctx context.Context, opts Options) (*Source, error) {
	if opts.Endpoint == "" {
		opts.Endpoint = DefaultEndpoint
	}
	if strings.TrimSpace(opts.APIKey) == "" {
		return nil, errors.New("no API key")
	}
	if opts.Version == "" {
		opts.Version = "dev"
	}
	base := http.DefaultTransport
	timeout := 30 * time.Second
	if opts.HTTPClient != nil {
		if opts.HTTPClient.Transport != nil {
			base = opts.HTTPClient.Transport
		}
		if opts.HTTPClient.Timeout > 0 {
			timeout = opts.HTTPClient.Timeout
		}
	}
	s := &Source{
		opts:      opts,
		client:    mcp.NewClient(&mcp.Implementation{Name: "intop", Version: opts.Version}, nil),
		transport: &authTransport{base: base, key: strings.TrimSpace(opts.APIKey)},
	}
	s.transport.timeout = timeout
	s.envName.Store("")

	if err := s.connect(ctx); err != nil {
		return nil, err
	}
	caps, err := s.capabilities(ctx)
	if err != nil {
		return nil, err
	}
	s.caps = caps
	if !caps.Logs {
		return nil, errors.New("the API key cannot read logs: give it the environment:logs:read scope")
	}
	return s, nil
}

// Capabilities returns what the key allows.
func (s *Source) Capabilities() Capabilities { return s.caps }

// Close ends the session.
func (s *Source) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == nil {
		return nil
	}
	err := s.session.Close()
	s.session = nil
	return err
}

// Environment implements source.Source. The key does not reveal the
// environment name; it is read from the first operation that carries it.
func (s *Source) Environment() string {
	if name, _ := s.envName.Load().(string); name != "" {
		return name
	}
	return "from API key"
}

// Demo implements source.Source.
func (s *Source) Demo() bool { return false }

// ListOperations implements source.Source.
func (s *Source) ListOperations(ctx context.Context, q source.Query) (logs.OperationsPage, error) {
	data, err := s.call(ctx, toolListOperations, operationsArgs(q))
	if err != nil {
		return logs.OperationsPage{}, err
	}
	page, err := logs.ParseOperationsPage(data)
	if err != nil {
		return logs.OperationsPage{}, err
	}
	for _, op := range page.Operations {
		if op.EnvironmentName != "" {
			s.envName.Store(op.EnvironmentName)
			break
		}
	}
	return page, nil
}

// GetOperation implements source.Source.
func (s *Source) GetOperation(ctx context.Context, id string, messageLimit int) (logs.OperationDetail, error) {
	if messageLimit <= 0 {
		messageLimit = 25
	}
	args := map[string]any{
		"operationId": id,
		"messages":    map[string]any{"limit": min(messageLimit, 500)},
	}
	data, err := s.call(ctx, toolGetOperation, args)
	if err != nil {
		return logs.OperationDetail{}, err
	}
	return logs.ParseOperationDetail(data)
}

// ListConnections implements source.Source.
func (s *Source) ListConnections(ctx context.Context, q source.ConnectionQuery) ([]logs.Connection, error) {
	if !s.caps.Connections {
		return nil, fmt.Errorf("%w: connections need environment:connections:list", source.ErrMissingScope)
	}
	args := map[string]any{}
	if q.Search != "" {
		args["search"] = q.Search
	}
	if q.IntegrationID != "" {
		args["integration_id"] = q.IntegrationID
	}
	if q.Limit > 0 {
		args["limit"] = q.Limit
	}
	if q.Page > 0 {
		args["page"] = q.Page
	}
	data, err := s.call(ctx, toolListConnections, args)
	if err != nil {
		return nil, err
	}
	conns, _, err := logs.ParseConnections(data)
	return conns, err
}

// operationsArgs maps a query to logs_list_operations arguments.
func operationsArgs(q source.Query) map[string]any {
	args := map[string]any{}
	if q.Limit > 0 {
		args["limit"] = min(q.Limit, 500)
	}
	if q.Cursor != "" {
		args["cursor"] = q.Cursor
	}
	if len(q.States) > 0 {
		args["states"] = q.States
	}
	if len(q.Types) > 0 {
		ops := make([]map[string]any, 0, len(q.Types))
		for _, t := range q.Types {
			ops = append(ops, map[string]any{"type": t})
		}
		args["operations"] = ops
	}
	if len(q.Integrations) > 0 {
		args["integrations"] = q.Integrations
	}
	if len(q.Connections) > 0 {
		args["connections"] = q.Connections
	}
	if !q.From.IsZero() {
		period := map[string]any{"from": isoUTC(q.From)}
		if !q.To.IsZero() {
			period["to"] = isoUTC(q.To)
		}
		args["period"] = period
	}
	return args
}

// isoUTC formats a time as Zod's datetime() accepts it: UTC with a Z suffix.
func isoUTC(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (s *Source) connect(ctx context.Context) error {
	transport := &mcp.StreamableClientTransport{
		Endpoint:   s.opts.Endpoint,
		HTTPClient: &http.Client{Transport: s.transport, Timeout: s.transport.timeout},
		// Nango's server is stateless; intop needs no server-initiated messages.
		DisableStandaloneSSE: true,
		MaxRetries:           1,
	}
	session, err := s.client.Connect(ctx, transport, nil)
	if err != nil {
		return s.explain(fmt.Errorf("connect to %s: %w", s.opts.Endpoint, err))
	}
	s.mu.Lock()
	s.session = session
	s.mu.Unlock()
	return nil
}

func (s *Source) capabilities(ctx context.Context) (Capabilities, error) {
	s.mu.Lock()
	session := s.session
	s.mu.Unlock()

	var names []string
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return Capabilities{}, s.explain(fmt.Errorf("list tools: %w", err))
		}
		names = append(names, tool.Name)
	}
	return capabilitiesFrom(names), nil
}

func capabilitiesFrom(names []string) Capabilities {
	c := Capabilities{
		Logs:        slices.Contains(names, toolListOperations) && slices.Contains(names, toolGetOperation),
		Connections: slices.Contains(names, toolListConnections),
	}
	for _, n := range names {
		if !slices.Contains(readTools, n) && !slices.Contains(harmlessTools, n) {
			c.ExtraTools = append(c.ExtraTools, n)
		}
	}
	slices.Sort(c.ExtraTools)
	return c
}

// call invokes a read-only tool and returns its structured content as JSON.
// A closed session is reopened once; the tools are read-only, so a retry
// cannot duplicate side effects.
func (s *Source) call(ctx context.Context, name string, args map[string]any) ([]byte, error) {
	res, err := s.callOnce(ctx, name, args)
	if err != nil && errors.Is(err, mcp.ErrConnectionClosed) && ctx.Err() == nil {
		if cerr := s.connect(ctx); cerr != nil {
			return nil, cerr
		}
		res, err = s.callOnce(ctx, name, args)
	}
	if err != nil {
		return nil, s.explain(err)
	}
	if res.IsError {
		return nil, toolError(name, res)
	}
	if res.StructuredContent != nil {
		return json.Marshal(res.StructuredContent)
	}
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			return []byte(t.Text), nil
		}
	}
	return nil, fmt.Errorf("%s: empty result", name)
}

func (s *Source) callOnce(ctx context.Context, name string, args map[string]any) (*mcp.CallToolResult, error) {
	s.mu.Lock()
	session := s.session
	s.mu.Unlock()
	if session == nil {
		return nil, mcp.ErrConnectionClosed
	}
	return session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
}

// toolError turns an isError result into an error with the server's text.
func toolError(name string, res *mcp.CallToolResult) error {
	var parts []string
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok && t.Text != "" {
			parts = append(parts, t.Text)
		}
	}
	msg := strings.Join(parts, "; ")
	if msg == "" {
		msg = "tool returned an error"
	}
	if strings.Contains(strings.ToLower(msg), "scope") || strings.Contains(strings.ToLower(msg), "not found: tool") {
		return fmt.Errorf("%w (%s): %s", source.ErrMissingScope, name, msg)
	}
	return fmt.Errorf("%s: %s", name, msg)
}

// explain adds a readable reason to transport errors using the last HTTP
// status the server sent.
func (s *Source) explain(err error) error {
	if err == nil {
		return nil
	}
	switch s.transport.lastStatus.Swap(0) {
	case http.StatusUnauthorized:
		return fmt.Errorf("the API key was rejected (401): check INTOP_API_KEY: %w", err)
	case http.StatusForbidden:
		return fmt.Errorf("access denied (403): %w", err)
	case http.StatusTooManyRequests:
		return fmt.Errorf("rate limited by Nango (429), backing off: %w", err)
	}
	return err
}

// authTransport adds the API key to every request and remembers the last
// error status. The key never appears in errors: net/http reports URLs,
// not headers.
type authTransport struct {
	base       http.RoundTripper
	key        string
	timeout    time.Duration
	lastStatus atomic.Int32
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+t.key)
	resp, err := t.base.RoundTrip(r)
	if err == nil && resp.StatusCode >= 400 {
		t.lastStatus.Store(int32(resp.StatusCode))
	}
	return resp, err
}
