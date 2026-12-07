// Package logs holds the log operations and messages returned by the Nango
// Management MCP tools logs_list_operations and logs_get_operation.
//
// The MCP output schema declares operations and messages as loose objects, so
// no field is guaranteed. Every field here is optional and the parser in
// parse.go never fails on a missing or oddly typed field.
package logs

import "time"

// State values of an operation, as in Nango's OperationState.
const (
	StateWaiting   = "waiting"
	StateRunning   = "running"
	StateSuccess   = "success"
	StateFailed    = "failed"
	StateTimeout   = "timeout"
	StateCancelled = "cancelled"
)

// States lists every operation state in display order.
var States = []string{StateWaiting, StateRunning, StateSuccess, StateFailed, StateTimeout, StateCancelled}

// FilterableTypes are the operation types the logs_list_operations
// `operations` filter accepts. Logs also contain tool, function and
// agent_session operations, but the MCP filter rejects those types.
var FilterableTypes = []string{"action", "sync", "proxy", "events", "auth", "admin", "webhook", "deploy"}

// Operation is one top-level log record (Nango's OperationRow).
type Operation struct {
	ID      string
	Type    string // e.g. sync, action, proxy, tool
	Action  string // e.g. run, call, refresh_token
	State   string
	Level   string
	Message string

	ProviderName    string
	IntegrationName string
	ConnectionName  string
	EndUserID       string
	EndUserName     string
	SyncConfigName  string // sync, action or tool name
	EnvironmentName string

	Error    *Error
	Request  *HTTPRequest
	Response *HTTPResponse
	Meta     map[string]any

	CreatedAt  time.Time
	UpdatedAt  time.Time
	StartedAt  time.Time
	EndedAt    time.Time
	DurationMs *int64

	// Raw keeps the decoded object so the UI can show fields this
	// client does not know about.
	Raw map[string]any
}

// Kind returns "type:action", or only the type when the action is unknown.
func (o Operation) Kind() string {
	if o.Action == "" {
		return o.Type
	}
	return o.Type + ":" + o.Action
}

// Duration returns the operation duration. It uses durationMs when present,
// otherwise the gap between start and end. ok is false when neither is known.
func (o Operation) Duration() (d time.Duration, ok bool) {
	if o.DurationMs != nil {
		return time.Duration(*o.DurationMs) * time.Millisecond, true
	}
	if !o.StartedAt.IsZero() && !o.EndedAt.IsZero() {
		return o.EndedAt.Sub(o.StartedAt), true
	}
	return 0, false
}

// Finished reports whether the operation reached a final state.
func (o Operation) Finished() bool {
	switch o.State {
	case StateSuccess, StateFailed, StateTimeout, StateCancelled:
		return true
	}
	return false
}

// IsError reports whether the operation ended badly.
func (o Operation) IsError() bool {
	return o.State == StateFailed || o.State == StateTimeout
}

// Message is one row inside an operation (Nango's MessageRow).
type Message struct {
	ID      string
	Source  string // internal or user
	Level   string // debug, info, warn, error
	Type    string // log or http
	Context string // script, proxy, webhook, auth
	Message string

	Error    *Error
	Request  *HTTPRequest
	Response *HTTPResponse
	Retry    *Retry
	Persist  *PersistResults
	Meta     map[string]any

	CreatedAt  time.Time
	EndedAt    time.Time
	DurationMs *int64

	Raw map[string]any
}

// Error is Nango's MessageError.
type Error struct {
	Name    string
	Message string
	Type    string
	Payload any
}

// HTTPRequest is Nango's MessageHTTPRequest.
type HTTPRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    any
}

// HTTPResponse is Nango's MessageHTTPResponse.
type HTTPResponse struct {
	Code    int
	Headers map[string]string
}

// Retry is Nango's MessageHTTPRetry.
type Retry struct {
	Attempt int
	Max     int
	Waited  int64
}

// PersistResults summarises records a sync saved.
type PersistResults struct {
	Model     string
	Added     int
	Updated   int
	Unchanged int
	Deleted   int
}

// Pagination is the pagination object of both log tools.
type Pagination struct {
	Total  int
	Cursor string // empty when there is no next page
}

// OperationsPage is the result of logs_list_operations.
type OperationsPage struct {
	Operations []Operation
	Pagination Pagination
	// Skipped counts entries that were not objects and could not be read.
	Skipped int
}

// OperationDetail is the result of logs_get_operation.
type OperationDetail struct {
	Operation  Operation
	Messages   []Message
	Pagination Pagination
	Skipped    int
}
