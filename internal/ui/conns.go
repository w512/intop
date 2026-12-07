package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/redact"
	"github.com/w512/intop/internal/source"
)

// connPageSize is how many connections one "page" adds. connections_list
// takes page and limit but returns no total, so a refresh asks for every
// connection loaded so far in one request.
const connPageSize = 100

type connState struct {
	all        []logs.Connection
	visible    []logs.Connection
	cursor     int
	offset     int
	search     string
	errorsOnly bool
	pages      int  // pages requested so far, at least 1
	maybeMore  bool // the last response was full, more may exist
	loaded     bool
	loading    bool
	gen        int
	started    time.Time
	lastOK     time.Time
	err        error
	errAt      time.Time
	failures   int
}

type connsMsg struct {
	gen   int
	limit int
	conns []logs.Connection
	err   error
}

func (m Model) fetchConns() tea.Cmd {
	src, gen := m.src, m.conns.gen
	limit := connPageSize * max(1, m.conns.pages)
	q := source.ConnectionQuery{Search: m.conns.search, Limit: limit}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		conns, err := src.ListConnections(ctx, q)
		return connsMsg{gen: gen, limit: limit, conns: conns, err: err}
	}
}

func (m *Model) refreshConns() tea.Cmd {
	if m.conns.loading {
		return nil
	}
	m.conns.loading = true
	m.conns.started = m.now()
	return m.fetchConns()
}

func (m *Model) resetConns() tea.Cmd {
	m.conns.gen++
	m.conns.all, m.conns.visible = nil, nil
	m.conns.cursor, m.conns.offset = 0, 0
	m.conns.pages, m.conns.maybeMore, m.conns.loaded = 1, false, false
	m.conns.loading = false
	return m.refreshConns()
}

func (m Model) handleConns(msg connsMsg) Model {
	c := &m.conns
	if msg.gen != c.gen {
		return m
	}
	c.loading = false
	if msg.err != nil {
		c.err, c.errAt = msg.err, m.now()
		c.failures++
		if errors.Is(msg.err, source.ErrMissingScope) {
			// Retrying will not help; wait for a manual refresh.
			c.failures = 10
		}
		return m
	}
	c.err, c.failures = nil, 0
	c.lastOK = m.now()
	c.loaded = true
	c.all = msg.conns
	c.maybeMore = len(msg.conns) >= msg.limit
	m.rebuildConns()
	return m
}

func (m *Model) rebuildConns() {
	c := &m.conns
	var selKey string
	if sel, ok := c.selected(); ok {
		selKey = connKey(sel)
	}
	c.visible = c.visible[:0]
	for _, conn := range c.all {
		if c.errorsOnly && len(conn.Errors) == 0 {
			continue
		}
		c.visible = append(c.visible, conn)
	}
	// Broken connections first, then by integration and connection ID.
	slices.SortStableFunc(c.visible, func(a, b logs.Connection) int {
		if (len(a.Errors) > 0) != (len(b.Errors) > 0) {
			if len(a.Errors) > 0 {
				return -1
			}
			return 1
		}
		if a.IntegrationID != b.IntegrationID {
			return strings.Compare(a.IntegrationID, b.IntegrationID)
		}
		return strings.Compare(a.ConnectionID, b.ConnectionID)
	})
	if selKey != "" {
		if i := slices.IndexFunc(c.visible, func(x logs.Connection) bool { return connKey(x) == selKey }); i >= 0 {
			c.cursor = i
		}
	}
	c.clamp(m.tableHeight())
}

func connKey(c logs.Connection) string { return c.IntegrationID + "\x00" + c.ConnectionID }

func (c connState) selected() (logs.Connection, bool) {
	if c.cursor < 0 || c.cursor >= len(c.visible) {
		return logs.Connection{}, false
	}
	return c.visible[c.cursor], true
}

func (c *connState) clamp(h int) {
	n := len(c.visible)
	c.cursor = max(0, min(c.cursor, n-1))
	if c.cursor < c.offset {
		c.offset = c.cursor
	}
	if c.cursor >= c.offset+h {
		c.offset = c.cursor - h + 1
	}
	c.offset = max(0, min(c.offset, n-h))
}

func (m Model) updateConns(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	c := &m.conns
	h := m.tableHeight()
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		c.cursor--
	case "down", "j":
		c.cursor++
	case "pgup", "ctrl+b":
		c.cursor -= h
	case "pgdown", "ctrl+f", "space":
		c.cursor += h
	case "home", "g":
		c.cursor = 0
	case "end", "G":
		c.cursor = len(c.visible)
	case "e":
		c.errorsOnly = !c.errorsOnly
		m.rebuildConns()
		return m, nil
	case "/":
		return m, m.startEditing("search › ", "connection ID, end user or integration   (Enter apply, Esc cancel)", c.search)
	case "c":
		c.search, c.errorsOnly = "", false
		return m, m.resetConns()
	case "r":
		c.failures = 0
		return m, m.refreshConns()
	case "n":
		if c.maybeMore && !c.loading {
			c.pages++
			return m, m.refreshConns()
		}
	case "a":
		m.auto = !m.auto
		if m.auto {
			c.failures = 0
			return m, m.refreshConns()
		}
	case "enter":
		// Operations of this connection; errors only when it is broken.
		if sel, ok := c.selected(); ok {
			m.tab = tabOperations
			m.f = filters{
				period:       m.f.period,
				integrations: []string{sel.IntegrationID},
				connections:  []string{sel.ConnectionID},
				errorsOnly:   len(sel.Errors) > 0,
			}
			return m, m.resetQuery()
		}
	case "y":
		if sel, ok := c.selected(); ok {
			return m, m.copyText("connection ID", sel.ConnectionID)
		}
	case "o":
		// The operation that recorded the connection's first active error.
		if sel, ok := c.selected(); ok && len(sel.Errors) > 0 && sel.Errors[0].LogID != "" {
			return m, m.openDetail(sel.Errors[0].LogID)
		}
	}
	c.clamp(h)
	return m, nil
}

// ---------- view ----------

func (m Model) connFilterLine() string {
	c := m.conns
	sep := styleDim.Render(" │ ")
	var parts []string
	if c.errorsOnly {
		parts = append(parts, styleError.Render("with errors only"))
	} else {
		parts = append(parts, styleDim.Render("show: ")+"all")
	}
	if c.search != "" {
		parts = append(parts, styleDim.Render("search: ")+c.search)
	}
	if !m.reveal {
		parts = append(parts, styleDim.Render("end users hidden (u)"))
	}

	broken := 0
	for _, conn := range c.all {
		if len(conn.Errors) > 0 {
			broken++
		}
	}
	count := fmt.Sprintf("%d connections", len(c.all))
	if c.errorsOnly {
		count = fmt.Sprintf("%d of %d", len(c.visible), len(c.all))
	}
	if broken > 0 {
		count += " · " + styleError.Render(fmt.Sprintf("%d with errors", broken))
	}
	if c.maybeMore {
		count += styleDim.Render(" · more (n)")
	}
	return joinEnds(" "+strings.Join(parts, sep), styleDim.Render(count)+" ", m.width)
}

func (m Model) connColumns() []column {
	return m.fitColumns([]column{
		{title: "Connection", min: 10, ideal: 36},
		{title: "Integration", min: 8, ideal: 20},
		{title: "End user", min: 8, ideal: 18},
		{title: "Created", min: 10, ideal: 12},
		{title: "Errors", min: 8, ideal: 22},
	}, []string{"Created", "End user"})
}

func (m Model) connCell(title string, c logs.Connection) string {
	switch title {
	case "Connection":
		return orMissing(c.ConnectionID)
	case "Integration":
		return orMissing(c.IntegrationID)
	case "End user":
		if c.EndUser == nil {
			return missing
		}
		return orMissing(c.EndUser.ID)
	case "Created":
		if c.Created.IsZero() {
			return missing
		}
		return c.Created.Local().Format("2006-01-02")
	case "Errors":
		if len(c.Errors) == 0 {
			return "none"
		}
		types := make([]string, 0, len(c.Errors))
		for _, e := range c.Errors {
			types = append(types, orMissing(e.Type))
		}
		return fmt.Sprintf("%d: %s", len(c.Errors), strings.Join(types, ", "))
	}
	return ""
}

func (m Model) connTableLines() []string {
	c := m.conns
	h := m.tableHeight()
	cols := m.connColumns()

	header := make([]string, len(cols))
	for i, col := range cols {
		header[i] = fit(col.title, col.w)
	}
	lines := []string{" " + styleHeader.Render(strings.Join(header, "  "))}

	if len(c.visible) == 0 {
		var msg string
		switch {
		case c.err != nil && !c.loaded:
			msg = styleDim.Render("No connections loaded — see the error above.")
		case !c.loaded:
			msg = styleDim.Render("Loading connections…")
		case c.errorsOnly:
			msg = styleOK.Render("No connection has active errors.")
		default:
			msg = styleDim.Render("No connections.")
		}
		lines = append(lines, " "+msg)
	}

	end := min(len(c.visible), c.offset+h)
	for i := c.offset; i < end; i++ {
		conn := c.visible[i]
		cells := make([]string, len(cols))
		for j, col := range cols {
			cells[j] = fit(m.connCell(col.title, conn), col.w)
		}
		if i == c.cursor {
			lines = append(lines, styleSelected.Render(fit(" "+strings.Join(cells, "  "), m.width)))
			continue
		}
		for j, col := range cols {
			if col.title == "Errors" {
				if len(conn.Errors) > 0 {
					cells[j] = styleError.Render(cells[j])
				} else {
					cells[j] = styleDim.Render(cells[j])
				}
			}
		}
		lines = append(lines, " "+strings.Join(cells, "  "))
	}
	for len(lines) < h+1 {
		lines = append(lines, "")
	}
	return lines
}

func (m Model) connSummaryLines() []string {
	c, ok := m.conns.selected()
	if !ok {
		return []string{"", "", "", ""}
	}
	w := m.width

	l1 := " " + styleBold.Render(orMissing(c.ConnectionID)) + styleDim.Render("  on ") + orMissing(c.IntegrationID)
	if c.Provider != "" && c.Provider != c.IntegrationID {
		l1 += styleDim.Render(" (" + c.Provider + ")")
	}

	var l2 string
	if len(c.Errors) == 0 {
		l2 = " " + styleOK.Render("No active errors")
	} else {
		var parts []string
		for _, e := range c.Errors {
			parts = append(parts, orMissing(e.Type)+" error → operation "+orMissing(e.LogID))
		}
		l2 = " " + styleError.Render(strings.Join(parts, "; "))
	}

	l3 := " " + styleDim.Render("End user: ")
	if c.EndUser == nil {
		l3 += missing
	} else {
		u := c.EndUser
		l3 += orMissing(u.ID)
		if m.reveal {
			l3 += "  " + orMissing(u.DisplayName) + styleDim.Render(" · ") + orMissing(u.Email)
			if u.OrgID != "" || u.OrgName != "" {
				l3 += styleDim.Render(" · org ") + orMissing(u.OrgName) + styleDim.Render(" ("+orMissing(u.OrgID)+")")
			}
		} else {
			l3 += styleDim.Render("  name, email and organization hidden — press u")
		}
	}

	var tags []string
	for _, k := range sortedKeys(c.Tags) {
		v := c.Tags[k]
		if !m.reveal && redact.IsPersonalName(k) {
			v = redact.Hidden
		}
		tags = append(tags, k+"="+m.privateText(v))
	}
	l4 := " " + styleDim.Render("Tags: ") + orMissing(strings.Join(tags, " ")) +
		styleDim.Render(" · metadata keys: ") + orMissing(strings.Join(c.MetadataKeys, ", "))

	return []string{fit(l1, w), fit(l2, w), fit(l3, w), fit(l4, w)}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
