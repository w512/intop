package logs

import (
	"fmt"
	"sort"
	"time"
)

// Connection is one entry of the Management MCP tool connections_list.
// Credentials are never part of it: the tool needs only
// environment:connections:list and does not return tokens.
type Connection struct {
	ID            string // Nango database ID
	ConnectionID  string
	IntegrationID string // provider_config_key
	Provider      string
	Created       time.Time
	Tags          map[string]string
	MetadataKeys  []string // names only; values may hold customer data
	Errors        []ConnectionError
	EndUser       *EndUser
}

// ConnectionError is an active error on a connection. LogID is the ID of
// the log operation that recorded it.
type ConnectionError struct {
	Type  string // e.g. auth, sync
	LogID string
}

// EndUser identifies who owns a connection. DisplayName, Email and the
// organization name are personal data and are hidden in the UI by default.
type EndUser struct {
	ID          string
	DisplayName string
	Email       string
	OrgID       string
	OrgName     string
}

// ParseConnections reads the structured content of connections_list:
// {"connections": [...]}.
func ParseConnections(data []byte) ([]Connection, int, error) {
	root, err := decodeObject(data)
	if err != nil {
		return nil, 0, fmt.Errorf("connections_list: %w", err)
	}
	items, _ := root["connections"].([]any)
	var out []Connection
	skipped := 0
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			skipped++
			continue
		}
		out = append(out, connectionFrom(m))
	}
	return out, skipped, nil
}

func connectionFrom(m map[string]any) Connection {
	c := Connection{
		ID:            str(m, "id"),
		ConnectionID:  str(m, "connection_id"),
		IntegrationID: str(m, "provider_config_key"),
		Provider:      str(m, "provider"),
		Created:       timeOf(m, "created"),
		Tags:          headersOf(m["tags"]),
	}
	if c.Created.IsZero() {
		c.Created = timeOf(m, "created_at")
	}
	if meta, ok := m["metadata"].(map[string]any); ok {
		for k := range meta {
			c.MetadataKeys = append(c.MetadataKeys, k)
		}
		sort.Strings(c.MetadataKeys)
	}
	if errs, ok := m["errors"].([]any); ok {
		for _, e := range errs {
			if em, ok := e.(map[string]any); ok {
				c.Errors = append(c.Errors, ConnectionError{Type: str(em, "type"), LogID: str(em, "log_id")})
			}
		}
	}
	if eu, ok := m["end_user"].(map[string]any); ok {
		u := &EndUser{ID: str(eu, "id"), DisplayName: str(eu, "display_name"), Email: str(eu, "email")}
		if org, ok := eu["organization"].(map[string]any); ok {
			u.OrgID, u.OrgName = str(org, "id"), str(org, "display_name")
		}
		c.EndUser = u
	}
	return c
}
