// Package source defines where intop reads data from. The demo source
// generates fictional data locally; the live source calls the Nango
// Management MCP tools with the same queries.
package source

import (
	"context"
	"errors"
	"time"

	"github.com/w512/intop/internal/logs"
)

// Query mirrors the arguments of logs_list_operations.
type Query struct {
	States       []string
	Types        []string // operation types from logs.FilterableTypes
	Integrations []string // exact integration IDs
	Connections  []string // exact connection IDs
	From         time.Time
	To           time.Time // zero means now
	Limit        int
	Cursor       string
}

// ConnectionQuery mirrors the arguments of connections_list.
type ConnectionQuery struct {
	Search        string // free text, matched by Nango
	IntegrationID string
	Limit         int
	Page          int // 0-based
}

// Source reads operations and their messages for one environment.
type Source interface {
	// Environment names the environment shown in the header. A live source
	// learns it from the data, so it may change after the first response.
	Environment() string
	// Demo reports whether the data is fictional.
	Demo() bool
	ListOperations(ctx context.Context, q Query) (logs.OperationsPage, error)
	GetOperation(ctx context.Context, id string, messageLimit int) (logs.OperationDetail, error)
	ListConnections(ctx context.Context, q ConnectionQuery) ([]logs.Connection, error)
}

// ErrMissingScope is returned when the API key lacks the scope a tool needs.
var ErrMissingScope = errors.New("the API key lacks the scope for this tool")
