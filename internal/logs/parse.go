package logs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"
)

// ParseOperationsPage reads the structured content of logs_list_operations:
// {"operations": [...], "pagination": {"total": n, "cursor": "..."|null}}.
func ParseOperationsPage(data []byte) (OperationsPage, error) {
	root, err := decodeObject(data)
	if err != nil {
		return OperationsPage{}, fmt.Errorf("logs_list_operations: %w", err)
	}

	var page OperationsPage
	items, _ := root["operations"].([]any)
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			page.Skipped++
			continue
		}
		page.Operations = append(page.Operations, operationFrom(obj))
	}
	page.Pagination = paginationFrom(root["pagination"])
	return page, nil
}

// ParseOperationDetail reads the structured content of logs_get_operation:
// {"operation": {...}, "messages": [...], "pagination": {...}}.
func ParseOperationDetail(data []byte) (OperationDetail, error) {
	root, err := decodeObject(data)
	if err != nil {
		return OperationDetail{}, fmt.Errorf("logs_get_operation: %w", err)
	}

	op, ok := root["operation"].(map[string]any)
	if !ok {
		return OperationDetail{}, fmt.Errorf("logs_get_operation: response has no operation object")
	}

	detail := OperationDetail{Operation: operationFrom(op)}
	items, _ := root["messages"].([]any)
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			detail.Skipped++
			continue
		}
		detail.Messages = append(detail.Messages, messageFrom(obj))
	}
	detail.Pagination = paginationFrom(root["pagination"])
	return detail, nil
}

func decodeObject(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if root == nil {
		return nil, fmt.Errorf("response is not a JSON object")
	}
	return root, nil
}

func operationFrom(m map[string]any) Operation {
	op := Operation{
		ID:              str(m, "id"),
		State:           str(m, "state"),
		Level:           str(m, "level"),
		Message:         str(m, "message"),
		ProviderName:    str(m, "providerName"),
		IntegrationName: str(m, "integrationName"),
		ConnectionName:  str(m, "connectionName"),
		EndUserID:       str(m, "endUserId"),
		EndUserName:     str(m, "endUserName"),
		SyncConfigName:  str(m, "syncConfigName"),
		EnvironmentName: str(m, "environmentName"),
		Error:           errorFrom(m["error"]),
		Request:         requestFrom(m["request"]),
		Response:        responseFrom(m["response"]),
		CreatedAt:       timeOf(m, "createdAt"),
		UpdatedAt:       timeOf(m, "updatedAt"),
		StartedAt:       timeOf(m, "startedAt"),
		EndedAt:         timeOf(m, "endedAt"),
		DurationMs:      int64Ptr(m, "durationMs"),
		Raw:             m,
	}
	if kind, ok := m["operation"].(map[string]any); ok {
		op.Type = str(kind, "type")
		op.Action = str(kind, "action")
	}
	if meta, ok := m["meta"].(map[string]any); ok && len(meta) > 0 {
		op.Meta = meta
	}
	return op
}

func messageFrom(m map[string]any) Message {
	msg := Message{
		ID:         str(m, "id"),
		Source:     str(m, "source"),
		Level:      str(m, "level"),
		Type:       str(m, "type"),
		Context:    str(m, "context"),
		Message:    str(m, "message"),
		Error:      errorFrom(m["error"]),
		Request:    requestFrom(m["request"]),
		Response:   responseFrom(m["response"]),
		CreatedAt:  timeOf(m, "createdAt"),
		EndedAt:    timeOf(m, "endedAt"),
		DurationMs: int64Ptr(m, "durationMs"),
		Raw:        m,
	}
	if meta, ok := m["meta"].(map[string]any); ok {
		msg.Meta = meta
	}
	if r, ok := m["retry"].(map[string]any); ok {
		msg.Retry = &Retry{Attempt: intOf(r, "attempt"), Max: intOf(r, "max"), Waited: int64Of(r, "waited")}
	}
	if p, ok := m["persistResults"].(map[string]any); ok {
		msg.Persist = &PersistResults{
			Model:     str(p, "model"),
			Added:     intOf(p, "added"),
			Updated:   intOf(p, "updated"),
			Unchanged: intOf(p, "unchanged"),
			Deleted:   intOf(p, "deleted"),
		}
	}
	return msg
}

func errorFrom(v any) *Error {
	m, ok := v.(map[string]any)
	if !ok {
		if s, ok := v.(string); ok && s != "" {
			return &Error{Message: s}
		}
		return nil
	}
	return &Error{Name: str(m, "name"), Message: str(m, "message"), Type: str(m, "type"), Payload: m["payload"]}
}

func requestFrom(v any) *HTTPRequest {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return &HTTPRequest{Method: str(m, "method"), URL: str(m, "url"), Headers: headersOf(m["headers"]), Body: m["body"]}
}

func responseFrom(v any) *HTTPResponse {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return &HTTPResponse{Code: intOf(m, "code"), Headers: headersOf(m["headers"])}
}

func paginationFrom(v any) Pagination {
	m, ok := v.(map[string]any)
	if !ok {
		return Pagination{}
	}
	return Pagination{Total: intOf(m, "total"), Cursor: str(m, "cursor")}
}

func headersOf(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		out[k] = scalarString(val)
	}
	return out
}

// str returns a string field. Numbers and booleans are formatted; objects,
// arrays and null give "".
func str(m map[string]any, key string) string {
	return scalarString(m[key])
}

func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

func int64Ptr(m map[string]any, key string) *int64 {
	n, ok := number(m[key])
	if !ok {
		return nil
	}
	return &n
}

func int64Of(m map[string]any, key string) int64 {
	n, _ := number(m[key])
	return n
}

func intOf(m map[string]any, key string) int {
	return int(int64Of(m, key))
}

// number accepts JSON numbers and numeric strings, rounding fractions.
func number(v any) (int64, bool) {
	var f float64
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i, true
		}
		parsed, err := t.Float64()
		if err != nil {
			return 0, false
		}
		f = parsed
	case float64:
		f = t
	case string:
		parsed, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return 0, false
		}
		f = parsed
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return int64(math.Round(f)), true
}

func timeOf(m map[string]any, key string) time.Time {
	s, ok := m[key].(string)
	if !ok || s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
