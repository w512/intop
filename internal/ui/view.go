package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/redact"
)

// Rows outside the table on the list screen: header, filter bar, table
// header, rule, 4 summary lines, help; plus the notice line when shown.
const listChrome = 9

func (m Model) tableHeight() int {
	chrome := listChrome
	if m.notice != "" {
		chrome++
	}
	if m.refreshError() != "" {
		chrome++
	}
	return max(3, m.height-chrome)
}

// refreshError describes the failed refresh of the visible list, or "".
func (m Model) refreshError() string {
	var (
		err       error
		errAt, ok time.Time
		failures  int
		hasNoData bool
	)
	switch m.tab {
	case tabConnections:
		err, errAt, ok, failures, hasNoData = m.conns.err, m.conns.errAt, m.conns.lastOK, m.conns.failures, !m.conns.loaded
	case tabErrors:
		err, errAt, ok, failures, hasNoData = m.errs.err, m.errs.errAt, m.errs.lastOK, m.errs.failures, !m.errs.loaded
	default:
		err, errAt, ok, failures, hasNoData = m.lastErr, m.errAt, m.lastOK, m.failures, m.lastOK.IsZero()
	}
	if err == nil || !errAt.After(ok) {
		return ""
	}
	msg := "Refresh failed: " + err.Error()
	if hasNoData {
		msg = "Could not load data: " + err.Error()
	} else {
		msg += ". Showing data from " + ok.Local().Format("15:04:05") + "."
	}
	if m.auto {
		msg += " Next try in " + fmtInterval(backoff(m.interval, failures)) + ", r to retry now."
	}
	return msg
}

// View implements tea.Model.
func (m Model) View() tea.View {
	var body string
	switch {
	case m.help:
		body = m.viewHelp()
	case m.screen == screenDetail:
		body = m.viewDetail()
	default:
		body = m.viewList()
	}
	v := tea.NewView(body)
	v.AltScreen = true
	v.WindowTitle = "intop"
	return v
}

// ---------- list screen ----------

func (m Model) viewList() string {
	lines := []string{m.headerLine("")}
	if m.notice != "" {
		lines = append(lines, m.noticeLine())
	}
	if e := m.refreshError(); e != "" {
		lines = append(lines, fit(" "+styleError.Render("⚠ "+e), m.width))
	}
	switch {
	case m.editing:
		lines = append(lines, fit(m.input.View(), m.width))
	case m.tab == tabConnections:
		lines = append(lines, m.connFilterLine())
	case m.tab == tabErrors:
		lines = append(lines, m.errFilterLine())
	default:
		lines = append(lines, m.filterLine())
	}
	rule := styleRule.Render(strings.Repeat("─", m.width))
	switch m.tab {
	case tabConnections:
		lines = append(lines, m.connTableLines()...)
		lines = append(lines, rule)
		lines = append(lines, m.connSummaryLines()...)
		lines = append(lines, m.footer([][2]string{
			{"?", "help"}, {"tab", "next tab"}, {"enter", "its operations"}, {"o", "error operation"},
			{"e", "with errors"}, {"/", "search"}, {"y", "copy ID"}, {"u", "end users"}, {"r", "refresh"}, {"q", "quit"},
		}))
	case tabErrors:
		lines = append(lines, m.errTableLines()...)
		lines = append(lines, rule)
		lines = append(lines, m.errSummaryLines()...)
		lines = append(lines, m.footer([][2]string{
			{"?", "help"}, {"tab", "next tab"}, {"enter", "these operations"}, {"o", "newest"},
			{"y", "copy text"}, {"O", "dashboard"}, {"p", "period"}, {"/", "filter"}, {"r", "refresh"}, {"q", "quit"},
		}))
	default:
		lines = append(lines, m.tableLines()...)
		lines = append(lines, rule)
		lines = append(lines, m.summaryLines()...)
		lines = append(lines, m.footer([][2]string{
			{"?", "help"}, {"tab", "next tab"}, {"enter", "details"}, {"e", "errors"}, {"s", "state"}, {"t", "type"},
			{"p", "period"}, {"/", "filter"}, {"c", "clear"}, {"y", "copy ID"}, {"O", "dashboard"}, {"q", "quit"},
		}))
	}
	return strings.Join(lines, "\n")
}

func (m Model) noticeLine() string {
	return fit(" "+styleWarn.Render("⚠ "+m.notice)+styleDim.Render("  (x to hide)"), m.width)
}

func (m Model) tabsLabel() string {
	names := []string{"Operations", "Errors", "Connections"}
	var parts []string
	for i, n := range names {
		if tab(i) == m.tab {
			parts = append(parts, styleTab.Render(" "+n+" "))
		} else {
			parts = append(parts, styleDim.Render(" "+n+" "))
		}
	}
	return strings.Join(parts, "")
}

// headerLine renders the title on the left and data freshness on the right.
func (m Model) headerLine(crumb string) string {
	left := styleTitle.Render(" intop ")
	if crumb == "" {
		left += m.tabsLabel() + " "
	}
	left += styleDim.Render(" env: ") + styleBold.Render(m.src.Environment())
	if m.src.Demo() {
		left += "  " + styleDemo.Render("DEMO · fictional data")
	}
	if crumb != "" {
		left += styleDim.Render("  › ") + crumb
	}

	var right string
	switch {
	case m.screen == screenDetail:
		right = m.freshness(m.detailOK, m.detailErr, m.detailErrAt, m.detailLoading)
	case m.tab == tabConnections:
		right = m.freshness(m.conns.lastOK, m.conns.err, m.conns.errAt, m.conns.loading)
	case m.tab == tabErrors:
		right = m.freshness(m.errs.lastOK, m.errs.err, m.errs.errAt, m.errs.loading)
	default:
		right = m.freshness(m.lastOK, m.lastErr, m.errAt, m.loading)
	}
	return joinEnds(left, right, m.width)
}

func (m Model) freshness(ok time.Time, err error, errAt time.Time, loading bool) string {
	now := m.now()
	var parts []string
	if loading {
		parts = append(parts, styleDim.Render("⟳ loading"))
	}
	if m.auto {
		parts = append(parts, styleDim.Render(fmt.Sprintf("auto %s", fmtInterval(m.interval))))
	} else {
		parts = append(parts, styleWarn.Render("auto paused"))
	}
	switch {
	case err != nil && errAt.After(ok) && ok.IsZero():
		parts = append(parts, styleError.Render("⚠ no data"))
	case err != nil && errAt.After(ok):
		parts = append(parts, styleError.Render("⚠ stale")+styleDim.Render(" · last ok ")+ok.Local().Format("15:04:05")+styleDim.Render(" ("+fmtAgo(now, ok)+")"))
	case !ok.IsZero():
		parts = append(parts, styleOK.Render("updated ")+ok.Local().Format("15:04:05")+styleDim.Render(" ("+fmtAgo(now, ok)+")"))
	}
	return strings.Join(parts, styleDim.Render(" · ")) + " "
}

func (m Model) filterLine() string {
	sep := styleDim.Render(" │ ")
	var parts []string

	switch {
	case m.f.group != "":
		parts = append(parts, styleError.Render("error: ")+fit(strings.ReplaceAll(m.privateText(m.f.groupText), "\n", " "), 40)+styleWarn.Render(" (local filter)"))
	case m.f.errorsOnly:
		parts = append(parts, styleError.Render("errors only")+styleDim.Render(" (failed, timeout)"))
	case m.f.state != "":
		parts = append(parts, styleDim.Render("state: ")+stateStyle(m.f.state).Render(m.f.state))
	default:
		parts = append(parts, styleDim.Render("state: ")+"all")
	}

	switch {
	case m.f.typ == "":
		parts = append(parts, styleDim.Render("type: ")+"all")
	case slices.Contains(clientSideTypes, m.f.typ):
		parts = append(parts, styleDim.Render("type: ")+m.f.typ+styleWarn.Render(" (client-side filter: pages incomplete)"))
	default:
		parts = append(parts, styleDim.Render("type: ")+m.f.typ)
	}

	parts = append(parts, styleDim.Render("period: ")+periods[m.f.period].label)
	if len(m.f.integrations) > 0 {
		parts = append(parts, styleDim.Render("int: ")+strings.Join(m.f.integrations, ","))
	}
	if len(m.f.connections) > 0 {
		parts = append(parts, styleDim.Render("conn: ")+strings.Join(m.f.connections, ","))
	}

	count := fmt.Sprintf("%d of %d", len(m.visible), m.total)
	if slices.Contains(clientSideTypes, m.f.typ) || m.f.group != "" {
		count = fmt.Sprintf("%d of %d loaded", len(m.visible), m.store.Len())
	}
	switch {
	case m.more:
		count += " · loading older…"
	case m.next != "":
		count += " · more ↓"
	}
	return joinEnds(" "+strings.Join(parts, sep), styleDim.Render(count)+" ", m.width)
}

type column struct {
	title      string
	min, ideal int
	w          int
	value      func(op logs.Operation) string
}

func (m Model) columns() []column {
	now := m.now()
	timeW := 8
	for _, op := range m.visible {
		if fmtListTime(now, op.CreatedAt) != op.CreatedAt.Local().Format("15:04:05") {
			timeW = 12
			break
		}
	}
	dur := func(op logs.Operation) string {
		if d, ok := op.Duration(); ok {
			return fmtDuration(d)
		}
		if !op.Finished() && !op.StartedAt.IsZero() {
			return fmtDuration(now.Sub(op.StartedAt)) + "…"
		}
		return missing
	}
	cols := []column{
		{title: "Time", min: timeW, ideal: timeW, value: func(op logs.Operation) string { return fmtListTime(now, op.CreatedAt) }},
		{title: "Type", min: 10, ideal: 22, value: func(op logs.Operation) string { return orMissing(op.Kind()) }},
		{title: "Integration", min: 8, ideal: 18, value: func(op logs.Operation) string { return orMissing(op.IntegrationName) }},
		{title: "Function", min: 8, ideal: 18, value: func(op logs.Operation) string { return orMissing(op.SyncConfigName) }},
		{title: "Connection", min: 8, ideal: 18, value: func(op logs.Operation) string { return orMissing(op.ConnectionName) }},
		{title: "Status", min: 9, ideal: 9, value: func(op logs.Operation) string { return orMissing(op.State) }},
		{title: "Duration", min: 8, ideal: 9, value: dur},
	}

	return m.fitColumns(cols, []string{"Function", "Connection", "Duration"})
}

// fitColumns drops optional columns (in drop order) until the minimum widths
// fit the terminal, then grows the rest toward their ideal widths.
func (m Model) fitColumns(cols []column, drop []string) []column {
	avail := func(cs []column) int { return m.width - 1 - 2*(len(cs)-1) }
	sumMin := func(cs []column) int {
		t := 0
		for _, c := range cs {
			t += c.min
		}
		return t
	}
	for _, d := range drop {
		if sumMin(cols) <= avail(cols) {
			break
		}
		cols = slices.DeleteFunc(cols, func(c column) bool { return c.title == d })
	}
	left := avail(cols)
	for i := range cols {
		cols[i].w = cols[i].min
		left -= cols[i].min
	}
	for left > 0 {
		grew := false
		for i := range cols {
			if left > 0 && cols[i].w < cols[i].ideal {
				cols[i].w++
				left--
				grew = true
			}
		}
		if !grew {
			break
		}
	}
	return cols
}

func (m Model) tableLines() []string {
	h := m.tableHeight()
	cols := m.columns()

	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = fit(c.title, c.w)
	}
	lines := []string{" " + styleHeader.Render(strings.Join(header, "  "))}

	if len(m.visible) == 0 {
		msg := m.emptyMessage()
		lines = append(lines, " "+msg)
		for len(lines) < h+1 {
			lines = append(lines, "")
		}
		return lines
	}

	end := min(len(m.visible), m.offset+h)
	for i := m.offset; i < end; i++ {
		op := m.visible[i]
		cells := make([]string, len(cols))
		for j, c := range cols {
			cells[j] = fit(c.value(op), c.w)
		}
		if i == m.cursor {
			lines = append(lines, styleSelected.Render(fit(" "+strings.Join(cells, "  "), m.width)))
			continue
		}
		for j, c := range cols {
			if c.title == "Status" {
				cells[j] = stateStyle(op.State).Render(cells[j])
			}
		}
		lines = append(lines, " "+strings.Join(cells, "  "))
	}
	for len(lines) < h+1 {
		lines = append(lines, "")
	}
	return lines
}

func (m Model) emptyMessage() string {
	switch {
	case m.loading && m.lastOK.IsZero():
		return styleDim.Render("Loading operations…")
	case m.lastErr != nil && m.lastOK.IsZero():
		return styleDim.Render("No data yet — see the error above.")
	case m.next != "":
		return styleDim.Render("Nothing on the loaded pages matches. Press n to load older operations.")
	}
	return styleDim.Render(fmt.Sprintf("No operations match the filters in the last %s.", periods[m.f.period].label))
}

func (m Model) summaryLines() []string {
	op, ok := m.selected()
	if !ok {
		return []string{"", "", "", ""}
	}
	w := m.width

	title := orMissing(op.IntegrationName)
	if op.SyncConfigName != "" {
		title += " / " + op.SyncConfigName
	}
	l1 := " " + styleBold.Render(title) + "  " + styleDim.Render(orMissing(op.Kind())) + "  " + stateStyle(op.State).Render(orMissing(op.State))

	var l2 string
	switch {
	case op.Error != nil:
		l2 = " " + styleError.Render("Error: ") + redact.Text(errorLine(op.Error))
	case op.Request != nil:
		l2 = " " + styleDim.Render("Request: ") + op.Request.Method + " " + redact.URL(op.Request.URL)
		if op.Response != nil {
			l2 += " → " + codeStyle(op.Response.Code).Render(fmt.Sprint(op.Response.Code))
		}
	case op.IsError() && m.errs.texts[op.ID] != "":
		// Read from the messages by the Errors tab.
		l2 = " " + styleError.Render("Error: ") + m.privateText(redact.Text(m.errs.texts[op.ID]))
	case op.State == logs.StateFailed:
		l2 = " " + styleError.Render("Failed") + styleDim.Render(" — the error is in the messages, press Enter")
	case op.State == logs.StateTimeout:
		l2 = " " + styleError.Render("Timed out") + styleDim.Render(" — press Enter for the messages")
	default:
		l2 = " " + styleDim.Render("No error recorded on the operation")
	}

	conn := orMissing(op.ConnectionName)
	if op.EndUserName != "" && m.reveal {
		conn += styleDim.Render(" (" + op.EndUserName + ")")
	}
	l3 := " " + styleDim.Render("Connection: ") + conn + styleDim.Render(" · created ") + fmtFullTime(op.CreatedAt)
	if d, ok := op.Duration(); ok {
		l3 += styleDim.Render(" · ") + fmtDuration(d)
	}
	l4 := " " + styleDim.Render("id "+orMissing(op.ID)+" · Enter for messages")

	return []string{fit(l1, w), fit(l2, w), fit(l3, w), fit(l4, w)}
}

func errorLine(e *logs.Error) string {
	// Sync errors may carry only a type, with the text in the payload, e.g.
	// {type: "script_internal_error", payload: {message: "Metadata must…"}}.
	name := e.Name
	if name == "" {
		name = e.Type
	}
	msg := e.Message
	if msg == "" {
		msg = payloadMessage(e.Payload)
	}
	var s string
	switch {
	case name != "" && msg != "":
		s = name + " — " + msg
	case msg != "":
		s = msg
	default:
		s = orMissing(name)
	}
	if extra := payloadStatus(e.Payload); extra != "" {
		s += " (" + extra + ")"
	}
	return s
}

// payloadMessage is the message of an error payload, if it has one.
func payloadMessage(p any) string {
	if m, ok := p.(map[string]any); ok {
		if s, ok := m["message"].(string); ok {
			return s
		}
	}
	return ""
}

// payloadStatus is the HTTP status and error code from an error payload,
// e.g. "404 object_not_found". Nango wraps provider errors in a generic
// "An error occurred during an HTTP call", so these tell them apart.
func payloadStatus(p any) string {
	m, ok := p.(map[string]any)
	if !ok {
		return ""
	}
	var parts []string
	for _, k := range []string{"status", "code"} {
		switch v := m[k].(type) {
		case string:
			if v != "" && len(v) <= 40 {
				parts = append(parts, v)
			}
		case nil, map[string]any, []any, bool:
		default:
			parts = append(parts, fmt.Sprint(v))
		}
	}
	return strings.Join(parts, " ")
}

func (m Model) helpLine(keys [][2]string) string {
	return fit(" "+keysText(keys), m.width)
}

func keysText(keys [][2]string) string {
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(styleKey.Render(k[0]) + " " + styleDim.Render(k[1]))
	}
	return b.String()
}

// joinEnds places left and right on one line of width w. Right gives way
// first, down to half the line, so the title stays readable.
func joinEnds(left, right string, w int) string {
	keepLeft := min(lipgloss.Width(left), w/2)
	if lipgloss.Width(right) > w-keepLeft-1 {
		right = ansi.Truncate(right, max(0, w-keepLeft-1), "… ")
	}
	rw := lipgloss.Width(right)
	space := w - rw
	if lipgloss.Width(left) > space-1 {
		left = ansi.Truncate(left, max(0, space-1), "…")
	}
	return left + strings.Repeat(" ", space-lipgloss.Width(left)) + right
}
