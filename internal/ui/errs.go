package ui

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/redact"
	"github.com/w512/intop/internal/source"
)

// The Errors tab groups failed and timed-out operations by their error text.
// Nango often records the error only on a message, so for those operations
// the tab reads the operation's messages, a few at a time. Finished
// operations never change, so the text is read once per operation.
const (
	errPageSize      = 500 // failures per request, the MCP maximum
	errWorkers       = 2   // message requests in flight, to stay inside rate limits
	errMessageLimit  = 50  // messages read per operation to find its error
	errGroupKeyLimit = 300 // characters of error text that decide the group
)

type errGroup struct {
	key          string
	text         string // redacted error text of the newest occurrence
	count        int
	integrations []string
	connections  int
	first, last  time.Time
	newestID     string
}

type errState struct {
	ops     []logs.Operation
	groups  []errGroup
	unknown int // operations whose error text is still being read

	cursor, offset int
	more           bool   // the page was full, older failures are not included
	sig            string // filters the loaded data belongs to
	loaded         bool
	loading        bool
	gen            int
	started        time.Time
	lastOK         time.Time
	err            error
	errAt          time.Time
	failures       int

	texts    map[string]string // op ID → error text from its messages, "" if none recorded
	skip     map[string]bool   // reading failed; retried after the next refresh
	pending  map[string]bool
	inflight int
}

type (
	errsMsg struct {
		gen  int
		sig  string
		page logs.OperationsPage
		err  error
	}
	errTextMsg struct {
		id   string
		text string
		err  error
	}
)

// errSig identifies the filters that the Errors tab shares with the
// Operations tab: period, integrations and connections.
func (m Model) errSig() string {
	return fmt.Sprint(m.f.period, m.f.integrations, m.f.connections)
}

func (m Model) fetchErrs() tea.Cmd {
	src, gen, sig := m.src, m.errs.gen, m.errSig()
	q := source.Query{
		States:       []string{logs.StateFailed, logs.StateTimeout},
		From:         m.now().Add(-periods[m.f.period].d),
		Limit:        errPageSize,
		Integrations: m.f.integrations,
		Connections:  m.f.connections,
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		page, err := src.ListOperations(ctx, q)
		return errsMsg{gen: gen, sig: sig, page: page, err: err}
	}
}

func (m *Model) refreshErrs() tea.Cmd {
	if m.errs.loading {
		return nil
	}
	m.errs.loading = true
	m.errs.started = m.now()
	return m.fetchErrs()
}

func (m *Model) resetErrs() tea.Cmd {
	e := &m.errs
	e.gen++
	e.ops, e.groups, e.unknown = nil, nil, 0
	e.cursor, e.offset = 0, 0
	e.loaded, e.loading, e.more = false, false, false
	return m.refreshErrs()
}

func (m Model) handleErrs(msg errsMsg) (Model, tea.Cmd) {
	e := &m.errs
	if msg.gen != e.gen {
		return m, nil
	}
	e.loading = false
	if msg.err != nil {
		e.err, e.errAt = msg.err, m.now()
		e.failures++
		return m, nil
	}
	e.err, e.failures = nil, 0
	e.lastOK = m.now()
	e.loaded = true
	e.sig = msg.sig
	e.ops = msg.page.Operations
	e.more = msg.page.Pagination.Cursor != ""
	clear(e.skip)
	// Forget texts of operations no tab holds any more, to bound memory.
	keep := make(map[string]bool, len(e.ops))
	for _, op := range e.ops {
		keep[op.ID] = true
	}
	for _, op := range m.store.Operations() {
		keep[op.ID] = true
	}
	for id := range e.texts {
		if !keep[id] {
			delete(e.texts, id)
		}
	}
	m.regroup()
	return m, m.readErrTexts(e.ops)
}

// readErrTexts starts reading the error text of failed operations that have
// none on the operation itself, newest first, keeping errWorkers in flight.
func (m *Model) readErrTexts(ops []logs.Operation) tea.Cmd {
	e := &m.errs
	var cmds []tea.Cmd
	for _, op := range ops {
		if e.inflight >= errWorkers {
			break
		}
		if !op.IsError() || op.Error != nil || e.pending[op.ID] || e.skip[op.ID] {
			continue
		}
		if _, ok := e.texts[op.ID]; ok {
			continue
		}
		e.pending[op.ID] = true
		e.inflight++
		src, id := m.src, op.ID
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
			defer cancel()
			d, err := src.GetOperation(ctx, id, errMessageLimit)
			if err != nil {
				return errTextMsg{id: id, err: err}
			}
			return errTextMsg{id: id, text: messageErrorText(d.Messages)}
		})
	}
	return tea.Batch(cmds...)
}

func (m Model) handleErrText(msg errTextMsg) (Model, tea.Cmd) {
	e := &m.errs
	if e.pending[msg.id] {
		delete(e.pending, msg.id)
		e.inflight--
	}
	if msg.err != nil {
		e.skip[msg.id] = true
	} else {
		e.texts[msg.id] = msg.text
	}
	m.regroup()
	if m.f.group != "" {
		m.rebuild()
	}
	// Keep reading: the Errors tab's operations, and the Operations tab's
	// when it is filtered by an error group.
	cmd := m.readErrTexts(e.ops)
	if m.f.group != "" {
		cmd = tea.Batch(cmd, m.readErrTexts(m.store.Operations()))
	}
	return m, cmd
}

// messageErrorText is the error text of the newest message carrying an
// error, or "" when no message records one.
func messageErrorText(msgs []logs.Message) string {
	msg, ok := newestErrorMessage(msgs)
	if !ok {
		return ""
	}
	if msg.Error != nil {
		return errorLine(msg.Error)
	}
	return msg.Message
}

// errText returns the redacted error text of a failed operation, and false
// while it is still unknown.
func (e errState) errText(op logs.Operation) (string, bool) {
	if op.Error != nil {
		return redact.Text(errorLine(op.Error)), true
	}
	t, ok := e.texts[op.ID]
	switch {
	case !ok:
		return "", false
	case t != "":
		return redact.Text(t), true
	case op.State == logs.StateTimeout:
		return "Timed out — no error message recorded", true
	}
	return "Failed — no error message recorded", true
}

var (
	reUUID   = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reIDLike = regexp.MustCompile(`\b[A-Za-z0-9_-]*[0-9][A-Za-z0-9_-]*[A-Za-z][A-Za-z0-9_-]*\b|\b[A-Za-z0-9_-]*[A-Za-z][A-Za-z0-9_-]*[0-9][A-Za-z0-9_-]*\b`)
	reLongNo = regexp.MustCompile(`\d{4,}`)
	reSpaces = regexp.MustCompile(`\s+`)
)

// errorKey normalizes error text so that the same error with different IDs,
// timestamps or counters falls into one group. Short numbers such as HTTP
// status codes are kept: a 429 and a 500 are different problems.
func errorKey(text string) string {
	s := reUUID.ReplaceAllString(text, "‹id›")
	s = reIDLike.ReplaceAllStringFunc(s, func(tok string) string {
		if len(tok) >= 8 {
			return "‹id›"
		}
		return tok
	})
	s = reLongNo.ReplaceAllString(s, "#")
	s = strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
	if r := []rune(s); len(r) > errGroupKeyLimit {
		s = string(r[:errGroupKeyLimit])
	}
	return s
}

// groupErrors groups operations (newest first) by error key, most frequent
// first. unknown counts operations whose text is not read yet.
func groupErrors(ops []logs.Operation, text func(logs.Operation) (string, bool)) (groups []errGroup, unknown int) {
	index := map[string]int{}
	conns := map[string]map[string]bool{}
	for _, op := range ops {
		t, ok := text(op)
		if !ok {
			unknown++
			continue
		}
		key := errorKey(t)
		i, seen := index[key]
		if !seen {
			i = len(groups)
			index[key] = i
			groups = append(groups, errGroup{key: key, text: t, newestID: op.ID, last: op.CreatedAt, first: op.CreatedAt})
			conns[key] = map[string]bool{}
		}
		g := &groups[i]
		g.count++
		if op.CreatedAt.After(g.last) {
			g.last, g.text, g.newestID = op.CreatedAt, t, op.ID
		}
		if !op.CreatedAt.IsZero() && (g.first.IsZero() || op.CreatedAt.Before(g.first)) {
			g.first = op.CreatedAt
		}
		if op.IntegrationName != "" && !slices.Contains(g.integrations, op.IntegrationName) {
			g.integrations = append(g.integrations, op.IntegrationName)
		}
		if op.ConnectionName != "" {
			conns[key][op.ConnectionName] = true
		}
	}
	for i := range groups {
		groups[i].connections = len(conns[groups[i].key])
		slices.Sort(groups[i].integrations)
	}
	slices.SortStableFunc(groups, func(a, b errGroup) int {
		if a.count != b.count {
			return b.count - a.count
		}
		return b.last.Compare(a.last)
	})
	return groups, unknown
}

// regroup rebuilds the groups, keeping the selected group selected.
func (m *Model) regroup() {
	e := &m.errs
	var selKey string
	if g, ok := e.selected(); ok {
		selKey = g.key
	}
	e.groups, e.unknown = groupErrors(e.ops, e.errText)
	if selKey != "" {
		if i := slices.IndexFunc(e.groups, func(g errGroup) bool { return g.key == selKey }); i >= 0 {
			e.cursor = i
		}
	}
	e.clamp(m.tableHeight())
}

func (e errState) selected() (errGroup, bool) {
	if e.cursor < 0 || e.cursor >= len(e.groups) {
		return errGroup{}, false
	}
	return e.groups[e.cursor], true
}

func (e *errState) clamp(h int) {
	n := len(e.groups)
	e.cursor = max(0, min(e.cursor, n-1))
	if e.cursor < e.offset {
		e.offset = e.cursor
	}
	if e.cursor >= e.offset+h {
		e.offset = e.cursor - h + 1
	}
	e.offset = max(0, min(e.offset, n-h))
}

// inGroup reports whether a failed operation belongs to the error group the
// Operations tab is filtered by.
func (m Model) inGroup(op logs.Operation) bool {
	t, ok := m.errs.errText(op)
	return ok && errorKey(t) == m.f.group
}

func (m Model) updateErrs(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	e := &m.errs
	h := m.tableHeight()
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		e.cursor--
	case "down", "j":
		e.cursor++
	case "pgup", "ctrl+b":
		e.cursor -= h
	case "pgdown", "ctrl+f", "space":
		e.cursor += h
	case "home", "g":
		e.cursor = 0
	case "end", "G":
		e.cursor = len(e.groups)
	case "enter":
		// The Operations tab, filtered to this group.
		if g, ok := e.selected(); ok {
			m.tab = tabOperations
			m.f.errorsOnly, m.f.state, m.f.typ = true, "", ""
			m.f.group, m.f.groupText = g.key, g.text
			return m, tea.Batch(m.resetQuery(), m.readErrTexts(m.errs.ops))
		}
	case "o":
		if g, ok := e.selected(); ok {
			return m, m.openDetail(g.newestID)
		}
	case "y":
		if g, ok := e.selected(); ok {
			return m, m.copyText("error text", m.privateText(g.text))
		}
	case "O":
		if g, ok := e.selected(); ok {
			if i := slices.IndexFunc(e.ops, func(op logs.Operation) bool { return op.ID == g.newestID }); i >= 0 {
				return m, m.openInDashboard(e.ops[i])
			}
		}
	case "p":
		m.f.period = (m.f.period + 1) % len(periods)
		return m, tea.Batch(m.resetErrs(), m.resetQuery())
	case "/":
		return m, m.startEditing("filter › ", "github   or   int:github conn:acme-prod   (Enter apply, Esc cancel)", m.filterText())
	case "c":
		m.f = filters{period: m.f.period}
		return m, tea.Batch(m.resetErrs(), m.resetQuery())
	case "r":
		e.failures = 0
		return m, m.refreshErrs()
	case "a":
		m.auto = !m.auto
		if m.auto {
			e.failures = 0
			return m, m.refreshErrs()
		}
	}
	e.clamp(h)
	return m, nil
}

// ---------- view ----------

func (m Model) errFilterLine() string {
	e := m.errs
	sep := styleDim.Render(" │ ")
	parts := []string{
		styleError.Render("failed + timeout"),
		styleDim.Render("period: ") + periods[m.f.period].label,
	}
	if len(m.f.integrations) > 0 {
		parts = append(parts, styleDim.Render("int: ")+strings.Join(m.f.integrations, ","))
	}
	if len(m.f.connections) > 0 {
		parts = append(parts, styleDim.Render("conn: ")+strings.Join(m.f.connections, ","))
	}
	count := fmt.Sprintf("%d failures in %d groups", len(e.ops), len(e.groups))
	if e.unknown > 0 {
		count += fmt.Sprintf(" · reading %d…", e.unknown)
	}
	if e.more {
		count += styleWarn.Render(fmt.Sprintf(" · newest %d only", errPageSize))
	}
	return joinEnds(" "+strings.Join(parts, sep), styleDim.Render(count)+" ", m.width)
}

func (m Model) errColumns() []column {
	now := m.now()
	timeW := 8
	for _, g := range m.errs.groups {
		if fmtListTime(now, g.last) != g.last.Local().Format("15:04:05") {
			timeW = 12
			break
		}
	}
	return m.fitColumns([]column{
		{title: "Count", min: 5, ideal: 5},
		{title: "Last", min: timeW, ideal: timeW},
		{title: "Error", min: 20, ideal: 400},
		{title: "Integrations", min: 10, ideal: 24},
		{title: "Conns", min: 5, ideal: 5},
	}, []string{"Conns", "Integrations"})
}

func (m Model) errCell(title string, g errGroup) string {
	switch title {
	case "Count":
		return fmt.Sprintf("%5d", g.count)
	case "Last":
		return fmtListTime(m.now(), g.last)
	case "Error":
		return strings.ReplaceAll(m.privateText(g.text), "\n", " ")
	case "Integrations":
		return orMissing(strings.Join(g.integrations, ", "))
	case "Conns":
		return fmt.Sprint(g.connections)
	}
	return ""
}

func (m Model) errTableLines() []string {
	e := m.errs
	h := m.tableHeight()
	cols := m.errColumns()

	header := make([]string, len(cols))
	for i, col := range cols {
		header[i] = fit(col.title, col.w)
	}
	lines := []string{" " + styleHeader.Render(strings.Join(header, "  "))}

	if len(e.groups) == 0 {
		var msg string
		switch {
		case e.err != nil && !e.loaded:
			msg = styleDim.Render("No data yet — see the error above.")
		case !e.loaded:
			msg = styleDim.Render("Loading failed operations…")
		case e.unknown > 0:
			msg = styleDim.Render(fmt.Sprintf("Reading the error text of %d operations…", e.unknown))
		default:
			msg = styleOK.Render(fmt.Sprintf("No failed or timed-out operations in the last %s.", periods[m.f.period].label))
		}
		lines = append(lines, " "+msg)
	}

	end := min(len(e.groups), e.offset+h)
	for i := e.offset; i < end; i++ {
		g := e.groups[i]
		cells := make([]string, len(cols))
		for j, col := range cols {
			cells[j] = fit(m.errCell(col.title, g), col.w)
		}
		if i == e.cursor {
			lines = append(lines, styleSelected.Render(fit(" "+strings.Join(cells, "  "), m.width)))
			continue
		}
		for j, col := range cols {
			switch col.title {
			case "Count":
				cells[j] = styleError.Render(cells[j])
			case "Integrations", "Conns", "Last":
				cells[j] = styleDim.Render(cells[j])
			}
		}
		lines = append(lines, " "+strings.Join(cells, "  "))
	}
	for len(lines) < h+1 {
		lines = append(lines, "")
	}
	return lines
}

func (m Model) errSummaryLines() []string {
	g, ok := m.errs.selected()
	if !ok {
		return []string{"", "", "", ""}
	}
	w := m.width
	now := m.now()
	l1 := " " + styleError.Render(fmt.Sprintf("%d×", g.count)) + " " + styleBold.Render(strings.ReplaceAll(m.privateText(g.text), "\n", " "))
	conns := fmt.Sprintf(" · %d connections", g.connections)
	if g.connections == 1 {
		conns = " · 1 connection"
	}
	l2 := " " + styleDim.Render("Integrations: ") + orMissing(strings.Join(g.integrations, ", ")) + styleDim.Render(conns)
	l3 := " " + styleDim.Render("Last ") + fmtFullTime(g.last) + styleDim.Render(" ("+fmtAgo(now, g.last)+")")
	if g.count > 1 {
		l3 += styleDim.Render(" · first ") + fmtFullTime(g.first)
	}
	l4 := " " + styleDim.Render("enter: these operations · o: newest one · y: copy the text")
	return []string{fit(l1, w), fit(l2, w), fit(l3, w), fit(l4, w)}
}
