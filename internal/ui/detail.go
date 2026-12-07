package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/redact"
)

// knownOperationFields are read by the parser; anything else is listed under
// "Other fields" so new API fields are visible without a client update.
var knownOperationFields = []string{
	"id", "source", "level", "type", "message", "operation", "state", "accountId", "accountName",
	"environmentId", "environmentName", "providerName", "integrationId", "integrationName",
	"connectionId", "connectionName", "endUserId", "endUserName", "syncConfigId", "syncConfigName",
	"jobId", "error", "request", "response", "meta", "createdAt", "updatedAt", "startedAt",
	"endedAt", "expiresAt", "durationMs",
}

func (m *Model) layoutDetail() {
	m.vp.SetWidth(m.width)
	m.vp.SetHeight(max(1, m.height-2))
	m.renderDetail()
}

func (m Model) viewDetail() string {
	crumb := "operation " + m.detailID
	var foot string
	switch {
	case m.editing:
		foot = fit(m.input.View(), m.width)
	case m.findQuery != "" && !m.flashActive():
		status := fmt.Sprintf("“%s”: %d matches", m.findQuery, m.findCount)
		switch m.findCount {
		case 0:
			status = styleWarn.Render(fmt.Sprintf("“%s”: no matches", m.findQuery))
		case 1:
			status = fmt.Sprintf("“%s”: 1 match", m.findQuery)
		}
		foot = fit(" "+status+"   "+keysText([][2]string{{"n N", "next/prev"}, {"/", "new search"}, {"esc", "clear"}, {"?", "help"}}), m.width)
	default:
		foot = m.footer([][2]string{
			{"?", "help"}, {"↑↓", "scroll"}, {"/", "find"}, {"h", headersHint(m.showHeaders)}, {"y", "copy ID"},
			{"Y", "copy JSON"}, {"O", "dashboard"}, {"r", "refresh"}, {"esc", "back"}, {"q", "quit"},
		})
	}
	return strings.Join([]string{m.headerLine(crumb), m.vp.View(), foot}, "\n")
}

func headersHint(shown bool) string {
	if shown {
		return "hide headers"
	}
	return "show headers"
}

// renderDetail rebuilds the viewport content from the loaded detail.
func (m *Model) renderDetail() {
	if m.screen != screenDetail {
		return
	}
	m.vp.SetContent(m.detailContent())
	m.applyFind(false)
}

// detailContent renders the loaded operation for the viewport.
func (m *Model) detailContent() string {
	w := max(40, m.width-1)
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }

	switch {
	case m.detail == nil && m.detailErr != nil:
		line("")
		line(" " + styleError.Render("Could not load the operation: "+m.detailErr.Error()))
		line(" " + styleDim.Render("Press r to retry or esc to go back."))
		return b.String()
	case m.detail == nil:
		line("")
		line(" " + styleDim.Render("Loading operation…"))
		return b.String()
	}

	d := m.detail
	op := d.Operation
	if m.detailErr != nil {
		line(" " + styleError.Render("⚠ refresh failed, showing data from "+m.detailOK.Local().Format("15:04:05")+": "+m.detailErr.Error()))
	}

	// Summary.
	title := orMissing(op.IntegrationName)
	if op.SyncConfigName != "" {
		title += " / " + op.SyncConfigName
	}
	line("")
	line(" " + styleBold.Render(title) + "   " + styleDim.Render(orMissing(op.Kind())) + "   " + stateStyle(op.State).Render(strings.ToUpper(orMissing(op.State))))
	line(" " + styleRule.Render(strings.Repeat("─", min(w-1, 60))))

	field := func(name, value string) { line(" " + styleDim.Render(fmt.Sprintf("%-12s", name)) + value) }
	field("Operation", orMissing(op.ID))
	conn := orMissing(op.ConnectionName)
	if op.EndUserName != "" || op.EndUserID != "" {
		name := "name hidden, press u"
		if m.reveal {
			name = orMissing(op.EndUserName)
		}
		conn += styleDim.Render(fmt.Sprintf("  end user: %s (%s)", orMissing(op.EndUserID), name))
	}
	field("Connection", conn)
	if op.ProviderName != "" && op.ProviderName != op.IntegrationName {
		field("Provider", op.ProviderName)
	}
	field("Created", fmtFullTime(op.CreatedAt))
	field("Started", fmtFullTime(op.StartedAt))
	field("Ended", fmtFullTime(op.EndedAt))
	if dur, ok := op.Duration(); ok {
		field("Duration", fmtDuration(dur))
	} else if op.Finished() {
		field("Duration", missing+styleDim.Render("  (Nango recorded no end time)"))
	} else {
		field("Duration", missing)
	}
	if !op.Finished() {
		line(" " + styleDim.Render("Still in progress — refreshing every "+fmtInterval(m.interval)+" while auto refresh is on."))
	}

	switch {
	case op.Error != nil:
		line("")
		line(" " + styleSection.Render("Error"))
		m.writeError(line, op.Error, "", "   ", w)
	case op.IsError():
		// Nango often records the error only on a message, not on the operation.
		if msg, ok := newestErrorMessage(d.Messages); ok {
			line("")
			line(" " + styleSection.Render("Error") + styleDim.Render("  from the message at "+msg.CreatedAt.Local().Format("15:04:05.000")))
			if msg.Error != nil {
				m.writeError(line, msg.Error, "", "   ", w)
			} else {
				line(wrapIndent(redact.Text(msg.Message), w, "   "))
			}
		}
	}
	if len(op.Meta) > 0 {
		line("")
		line(" " + styleSection.Render("Meta"))
		line(prefixLines(redact.Text(indentJSON(m.private(redact.Value(op.Meta)))), "   "))
	}
	if op.Request != nil {
		line("")
		line(" " + styleSection.Render("Request"))
		m.writeHTTP(line, op.Request, op.Response, nil, "   ", true)
	}

	// Messages.
	line("")
	header := fmt.Sprintf("Messages (%d", len(d.Messages))
	if d.Pagination.Total > len(d.Messages) {
		header += fmt.Sprintf(" of %d", d.Pagination.Total)
	}
	header += ", newest first)"
	line(" " + styleSection.Render(header))
	if len(d.Messages) == 0 {
		line("   " + styleDim.Render("No messages."))
	}
	for _, msg := range d.Messages {
		m.writeMessage(line, msg, w)
	}
	if d.Pagination.Total > len(d.Messages) {
		line("   " + styleDim.Render(fmt.Sprintf("Only the newest %d messages are loaded.", len(d.Messages))))
	}
	if d.Skipped > 0 {
		line("   " + styleWarn.Render(fmt.Sprintf("%d messages could not be read.", d.Skipped)))
	}

	// Fields this client does not know about.
	var other []string
	for k := range op.Raw {
		if !slices.Contains(knownOperationFields, k) {
			other = append(other, k)
		}
	}
	if len(other) > 0 {
		slices.Sort(other)
		line("")
		line(" " + styleSection.Render("Other fields"))
		for _, k := range other {
			line("   " + styleDim.Render(k+": ") + redact.Text(compactJSON(m.private(redact.Value(op.Raw[k])))))
		}
	}

	return b.String()
}

func (m *Model) writeMessage(line func(string), msg logs.Message, w int) {
	const indent = "                 "
	ts := "            "
	if !msg.CreatedAt.IsZero() {
		ts = msg.CreatedAt.Local().Format("15:04:05.000")
	}
	level := fmt.Sprintf("%-5s", strings.ToUpper(orMissing(msg.Level)))
	text := m.privateText(redact.Text(msg.Message))
	if msg.Type == "http" && msg.Request != nil {
		text = msg.Request.Method + " " + redact.URL(msg.Request.URL)
		if msg.Response != nil {
			text += " → " + codeStyle(msg.Response.Code).Render(fmt.Sprint(msg.Response.Code))
		}
	}
	first := "   " + styleDim.Render(ts) + "  " + levelStyle(msg.Level).Render(level) + "  "
	line(first + text)

	if msg.Type == "http" && msg.Request != nil {
		m.writeHTTP(line, msg.Request, msg.Response, msg.DurationMs, indent, false)
	}
	if msg.Retry != nil && (msg.Retry.Attempt > 0 || msg.Retry.Waited > 0) {
		line(indent + styleWarn.Render(fmt.Sprintf("retry %d/%d, waited %dms", msg.Retry.Attempt, msg.Retry.Max, msg.Retry.Waited)))
	}
	if msg.Error != nil {
		m.writeError(line, msg.Error, msg.Message, indent, w)
	}
	if p := msg.Persist; p != nil {
		line(indent + styleDim.Render(fmt.Sprintf("saved %s: +%d added, ~%d updated, =%d unchanged, -%d deleted",
			orMissing(p.Model), p.Added, p.Updated, p.Unchanged, p.Deleted)))
	}
	if len(msg.Meta) > 0 {
		line(indent + styleDim.Render("meta: "+redact.Text(compactJSON(m.private(redact.Value(msg.Meta))))))
	}
}

// newestErrorMessage returns the newest message carrying an error, or else
// the newest error-level message. Messages are newest first.
func newestErrorMessage(msgs []logs.Message) (logs.Message, bool) {
	for _, msg := range msgs {
		if msg.Error != nil {
			return msg, true
		}
	}
	for _, msg := range msgs {
		if msg.Level == "error" {
			return msg, true
		}
	}
	return logs.Message{}, false
}

// writeError prints an error. shown is text already printed above it, so an
// identical error message is not repeated.
func (m *Model) writeError(line func(string), e *logs.Error, shown, indent string, w int) {
	head := styleError.Render(e.Name)
	switch {
	case e.Name == "" && e.Type != "":
		head = styleError.Render(e.Type)
	case e.Type != "":
		head += styleDim.Render(" (" + e.Type + ")")
	}
	if e.Name != "" || e.Type != "" {
		line(indent + head)
	}
	if e.Message != "" && !strings.Contains(shown, e.Message) {
		line(wrapIndent(m.privateText(redact.Text(e.Message)), w, indent))
	}
	if !emptyValue(e.Payload) {
		line(indent + styleDim.Render("payload:"))
		line(prefixLines(redact.Text(indentJSON(m.private(redact.Value(e.Payload)))), indent+"  "))
	}
}

func (m *Model) writeHTTP(line func(string), req *logs.HTTPRequest, resp *logs.HTTPResponse, durMs *int64, indent string, requestLine bool) {
	if requestLine {
		line(indent + "→ " + orMissing(req.Method) + " " + redact.URL(req.URL))
	}
	switch {
	case resp != nil && requestLine:
		line(indent + "← " + codeStyle(resp.Code).Render(fmt.Sprint(resp.Code)))
	case resp == nil:
		line(indent + styleDim.Render("no response recorded"))
	}
	if durMs != nil {
		line(indent + styleDim.Render(fmt.Sprintf("took %dms", *durMs)))
	}
	if !m.showHeaders {
		if len(req.Headers) > 0 || (resp != nil && len(resp.Headers) > 0) {
			line(indent + styleDim.Render("headers hidden — press h"))
		}
	} else {
		for _, h := range redact.Headers(req.Headers) {
			line(indent + styleDim.Render("> "+h[0]+": ") + m.privateHeader(h))
		}
		if resp != nil {
			for _, h := range redact.Headers(resp.Headers) {
				line(indent + styleDim.Render("< "+h[0]+": ") + m.privateHeader(h))
			}
		}
	}
	if req.Body != nil {
		line(indent + styleDim.Render("body:"))
		line(prefixLines(redact.Text(indentJSON(m.private(redact.Value(req.Body)))), indent+"  "))
	}
}

func prefixLines(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

// emptyValue reports nil, {} and [] values, which are not worth printing.
func emptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case map[string]any:
		return len(t) == 0
	case []any:
		return len(t) == 0
	}
	return false
}

// private hides personal data in a value unless the user revealed it (u).
func (m *Model) private(v any) any {
	if m.reveal {
		return v
	}
	return redact.Personal(v)
}

// privateHeader hides headers such as X-Forwarded-For, which carry the
// client's IP address.
func (m *Model) privateHeader(h [2]string) string {
	if !m.reveal && redact.IsPersonalName(h[0]) {
		return redact.Hidden
	}
	return h[1]
}

func (m *Model) privateText(s string) string {
	if m.reveal {
		return s
	}
	return redact.PersonalText(s)
}
