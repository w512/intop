// Package ui is the Bubble Tea interface of intop.
package ui

import (
	"context"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/source"
)

// Config configures the interface.
type Config struct {
	Source   source.Source
	Interval time.Duration // auto-refresh interval
	PageSize int           // operations per request
	Now      func() time.Time
	// Notice is a warning shown under the header until dismissed, e.g.
	// that the API key has more permissions than intop needs.
	Notice string
	// DashboardURL is the Nango dashboard, e.g. https://app.nango.dev; ""
	// turns off opening operations in it (demo data).
	DashboardURL string
	// Clipboard and OpenURL default to the system clipboard and browser.
	Clipboard func(string) error
	OpenURL   func(string) error
}

const (
	minInterval    = 2 * time.Second
	maxBackoff     = time.Minute
	requestTimeout = 20 * time.Second
	messageLimit   = 100
)

type tab int

const (
	tabOperations tab = iota
	tabErrors
	tabConnections
	tabCount
)

type screen int

const (
	screenList screen = iota
	screenDetail
)

// clientSideTypes are operation types the MCP filter rejects; intop
// filters them locally, so counts and pages are incomplete.
var clientSideTypes = []string{"tool", "function", "agent_session"}

var typeChoices = append(append([]string{""}, logs.FilterableTypes...), clientSideTypes...)

var stateChoices = append([]string{""}, logs.States...)

var periods = []struct {
	label string
	d     time.Duration
}{
	{"15m", 15 * time.Minute},
	{"1h", time.Hour},
	{"24h", 24 * time.Hour},
	{"7d", 7 * 24 * time.Hour},
}

const defaultPeriod = 2 // 24h, the Nango default

type filters struct {
	group        string // error group key (Errors tab), filtered locally
	groupText    string // the group's error text, for the filter line
	errorsOnly   bool
	state        string
	typ          string
	integrations []string
	connections  []string
	period       int
}

// Model is the root Bubble Tea model.
type Model struct {
	cfg Config
	src source.Source
	now func() time.Time

	width, height int
	screen        screen
	tab           tab
	reveal        bool   // show end-user names and emails
	notice        string // dismissible warning under the header
	help          bool   // the ? overlay is open

	// Short status message shown in place of the key help.
	flash   string
	flashOK bool
	flashAt time.Time

	// Errors and Connections tabs.
	errs  errState
	conns connState

	// List state.
	store    logs.Store
	visible  []logs.Operation
	f        filters
	cursor   int
	offset   int
	gen      int // bumps when the query changes; stale responses are dropped
	total    int
	next     string // cursor of the next older page, "" when none
	pages    int    // pages merged since the last reset
	loading  bool
	more     bool // loading an older page
	started  time.Time
	lastOK   time.Time
	lastErr  error
	errAt    time.Time
	failures int // consecutive failed refreshes, for backoff
	auto     bool
	interval time.Duration

	// Filter input.
	editing bool
	input   textinput.Model

	// Detail state.
	detailID      string
	detail        *logs.OperationDetail
	detailErr     error
	detailErrAt   time.Time
	detailOK      time.Time
	detailLoading bool
	showHeaders   bool
	vp            viewport.Model
	findQuery     string
	findCount     int
}

// New creates the model.
func New(cfg Config) Model {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Interval < minInterval {
		cfg.Interval = minInterval
	}
	if cfg.PageSize <= 0 {
		cfg.PageSize = 100
	}
	in := textinput.New()
	in.Prompt = "filter › "
	in.Placeholder = "github   or   int:github conn:acme-prod   (Enter apply, Esc cancel)"
	in.CharLimit = 512

	if cfg.Clipboard == nil {
		cfg.Clipboard = systemClipboard
	}
	if cfg.OpenURL == nil {
		cfg.OpenURL = openBrowser
	}
	vp := viewport.New()
	vp.SoftWrap = true
	vp.HighlightStyle = styleMatch
	vp.SelectedHighlightStyle = styleMatchCurrent

	return Model{
		cfg:      cfg,
		notice:   cfg.Notice,
		src:      cfg.Source,
		now:      cfg.Now,
		f:        filters{period: defaultPeriod},
		auto:     true,
		interval: cfg.Interval,
		input:    in,
		vp:       vp,
		width:    100,
		height:   30,
		loading:  true, // Init starts the first request
		started:  cfg.Now(),
		errs: errState{
			texts:   map[string]string{},
			skip:    map[string]bool{},
			pending: map[string]bool{},
		},
	}
}

// Messages.
type (
	clockMsg time.Time
	headMsg  struct {
		gen  int
		page logs.OperationsPage
		err  error
	}
	moreMsg struct {
		gen  int
		page logs.OperationsPage
		err  error
	}
	detailMsg struct {
		id     string
		detail logs.OperationDetail
		err    error
	}
)

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.fetchHead(), clock())
}

func clock() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return clockMsg(t) })
}

func (m Model) query() source.Query {
	now := m.now()
	q := source.Query{
		From:         now.Add(-periods[m.f.period].d),
		Limit:        m.cfg.PageSize,
		Integrations: m.f.integrations,
		Connections:  m.f.connections,
	}
	switch {
	case m.f.errorsOnly:
		q.States = []string{logs.StateFailed, logs.StateTimeout}
	case m.f.state != "":
		q.States = []string{m.f.state}
	}
	if m.f.typ != "" && !slices.Contains(clientSideTypes, m.f.typ) {
		q.Types = []string{m.f.typ}
	}
	return q
}

func (m Model) fetchHead() tea.Cmd {
	src, q, gen := m.src, m.query(), m.gen
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		page, err := src.ListOperations(ctx, q)
		return headMsg{gen: gen, page: page, err: err}
	}
}

func (m Model) fetchMore() tea.Cmd {
	src, q, gen := m.src, m.query(), m.gen
	q.Cursor = m.next
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		page, err := src.ListOperations(ctx, q)
		return moreMsg{gen: gen, page: page, err: err}
	}
}

func (m Model) fetchDetail(id string) tea.Cmd {
	src := m.src
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		d, err := src.GetOperation(ctx, id, messageLimit)
		return detailMsg{id: id, detail: d, err: err}
	}
}

// refresh starts a head request unless one is in flight.
func (m *Model) refresh() tea.Cmd {
	if m.loading {
		return nil
	}
	m.loading = true
	m.started = m.now()
	return m.fetchHead()
}

// resetQuery drops loaded data after a filter change.
func (m *Model) resetQuery() tea.Cmd {
	m.gen++
	m.store.Reset()
	m.visible = nil
	m.cursor, m.offset = 0, 0
	m.next, m.pages, m.total = "", 0, 0
	m.loading, m.more = false, false
	return m.refresh()
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layoutDetail()
		m.clampScroll()
		return m, nil

	case clockMsg:
		cmds := []tea.Cmd{clock()}
		now := time.Time(msg)
		// Only the visible data is polled, to stay well inside API rate limits.
		if m.auto && m.screen == screenList && m.tab == tabOperations && !m.loading &&
			now.Sub(m.started) >= backoff(m.interval, m.failures) {
			cmds = append(cmds, m.refresh())
		}
		if m.auto && m.screen == screenList && m.tab == tabErrors && !m.errs.loading &&
			now.Sub(m.errs.started) >= backoff(m.interval, m.errs.failures) {
			cmds = append(cmds, m.refreshErrs())
		}
		if m.auto && m.screen == screenList && m.tab == tabConnections && !m.conns.loading &&
			now.Sub(m.conns.started) >= backoff(m.interval, m.conns.failures) {
			cmds = append(cmds, m.refreshConns())
		}
		if m.screen == screenDetail && m.auto && !m.detailLoading && m.detailNeedsRefresh(now) {
			m.detailLoading = true
			cmds = append(cmds, m.fetchDetail(m.detailID))
		}
		return m, tea.Batch(cmds...)

	case headMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.lastErr, m.errAt = msg.err, m.now()
			m.failures++
			return m, nil
		}
		m.lastErr, m.failures = nil, 0
		m.lastOK = m.now()
		m.total = msg.page.Pagination.Total
		m.store.MergeHead(msg.page.Operations, msg.page.Pagination.Cursor == "")
		if m.pages <= 1 {
			m.next = msg.page.Pagination.Cursor
			m.pages = 1
		}
		m.rebuild()
		if m.f.group != "" {
			return m, m.readErrTexts(m.store.Operations())
		}
		return m, nil

	case moreMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		m.more = false
		if msg.err != nil {
			m.lastErr, m.errAt = msg.err, m.now()
			m.failures++
			return m, nil
		}
		m.store.Append(msg.page.Operations)
		m.next = msg.page.Pagination.Cursor
		m.pages++
		m.rebuild()
		if m.f.group != "" {
			return m, m.readErrTexts(msg.page.Operations)
		}
		return m, nil

	case detailMsg:
		if msg.id != m.detailID {
			return m, nil
		}
		m.detailLoading = false
		if msg.err != nil {
			m.detailErr, m.detailErrAt = msg.err, m.now()
		} else {
			d := msg.detail
			m.detail, m.detailErr, m.detailOK = &d, nil, m.now()
			// A finished failed operation never changes: remember its error
			// text for the Errors tab.
			if op := d.Operation; op.IsError() && op.Finished() && op.Error == nil {
				m.errs.texts[op.ID] = messageErrorText(d.Messages)
			}
		}
		m.renderDetail()
		return m, nil

	case errsMsg:
		return m.handleErrs(msg)

	case errTextMsg:
		return m.handleErrText(msg)

	case connsMsg:
		return m.handleConns(msg), nil

	case tea.KeyPressMsg:
		if m.editing {
			return m.updateFilterInput(msg)
		}
		if m.help {
			m.help = false
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			return m, nil
		}
		switch msg.String() {
		case "?":
			m.help = true
			return m, nil
		case "u":
			m.reveal = !m.reveal
			m.renderDetail()
			return m, nil
		case "x":
			m.notice = ""
			m.clampScroll()
			m.errs.clamp(m.tableHeight())
			m.conns.clamp(m.tableHeight())
			return m, nil
		}
		if m.screen == screenDetail {
			return m.updateDetail(msg)
		}
		switch msg.String() {
		case "tab":
			return m, m.switchTab(1)
		case "shift+tab":
			return m, m.switchTab(-1)
		}
		switch m.tab {
		case tabErrors:
			return m.updateErrs(msg)
		case tabConnections:
			return m.updateConns(msg)
		}
		return m.updateList(msg)
	}

	if m.editing {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) detailNeedsRefresh(now time.Time) bool {
	if m.detail == nil {
		return m.detailErr != nil && now.Sub(m.detailErrAt) >= m.interval
	}
	if m.detail.Operation.Finished() {
		return false
	}
	last := m.detailOK
	if m.detailErrAt.After(last) {
		last = m.detailErrAt
	}
	return now.Sub(last) >= m.interval
}

func (m Model) updateList(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "pgup", "ctrl+b":
		m.move(-m.tableHeight())
	case "pgdown", "ctrl+f", "space":
		m.move(m.tableHeight())
	case "home", "g":
		m.move(-len(m.visible))
	case "end", "G":
		m.move(len(m.visible))
	case "enter":
		if op, ok := m.selected(); ok {
			return m, m.openDetail(op.ID)
		}
	case "y":
		if op, ok := m.selected(); ok {
			return m, m.copyText("operation ID", op.ID)
		}
	case "Y":
		if op, ok := m.selected(); ok {
			return m, m.copyText("operation JSON", m.operationJSON(op, nil))
		}
	case "O":
		if op, ok := m.selected(); ok {
			return m, m.openInDashboard(op)
		}
	case "e":
		m.f.errorsOnly = !m.f.errorsOnly
		m.f.state = ""
		if !m.f.errorsOnly {
			m.f.group, m.f.groupText = "", ""
		}
		return m, m.resetQuery()
	case "s":
		m.f.errorsOnly = false
		m.f.group, m.f.groupText = "", ""
		m.f.state = next(stateChoices, m.f.state)
		return m, m.resetQuery()
	case "t":
		m.f.typ = next(typeChoices, m.f.typ)
		return m, m.resetQuery()
	case "p":
		m.f.period = (m.f.period + 1) % len(periods)
		return m, m.resetQuery()
	case "/":
		return m, m.startEditing("filter › ", "github   or   int:github conn:acme-prod   (Enter apply, Esc cancel)", m.filterText())
	case "c":
		m.f = filters{period: defaultPeriod}
		return m, m.resetQuery()
	case "r":
		return m, m.refresh()
	case "n":
		return m, m.loadMore()
	case "a":
		m.auto = !m.auto
		if m.auto {
			m.failures = 0
			return m, m.refresh()
		}
	case "+", "=":
		m.interval += time.Second
	case "-", "_":
		m.interval = max(minInterval, m.interval-time.Second)
	}
	return m, m.maybeLoadMore()
}

func (m Model) updateFilterInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		m.editing = false
		m.input.Blur()
		switch {
		case m.screen == screenDetail:
			m.findQuery = strings.TrimSpace(m.input.Value())
			m.applyFind(true)
			if m.findQuery != "" && m.findCount == 0 {
				m.setFlash(false, "No matches for “"+m.findQuery+"”")
			}
			return m, nil
		case m.tab == tabConnections:
			m.conns.search = strings.TrimSpace(m.input.Value())
			return m, m.resetConns()
		case m.tab == tabErrors:
			m.f.integrations, m.f.connections = parseFilter(m.input.Value())
			return m, tea.Batch(m.resetErrs(), m.resetQuery())
		}
		m.f.integrations, m.f.connections = parseFilter(m.input.Value())
		return m, m.resetQuery()
	case "esc":
		m.editing = false
		m.input.Blur()
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) updateDetail(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "backspace", "left":
		if msg.String() == "esc" && m.findQuery != "" {
			m.findQuery = ""
			m.applyFind(false)
			return m, nil
		}
		m.screen = screenList
		m.detailID, m.detail, m.detailErr = "", nil, nil
		m.findQuery, m.findCount = "", 0
		m.vp.ClearHighlights()
		return m, nil
	case "/":
		return m, m.startEditing("find › ", "text in this operation and its messages   (Enter search, Esc cancel)", m.findQuery)
	case "n":
		m.vp.HighlightNext()
		return m, nil
	case "N":
		m.vp.HighlightPrevious()
		return m, nil
	case "y":
		return m, m.copyText("operation ID", m.detailID)
	case "Y":
		if m.detail != nil {
			return m, m.copyText("operation JSON", m.operationJSON(m.detail.Operation, m.detail.Messages))
		}
		return m, nil
	case "O":
		if m.detail != nil {
			return m, m.openInDashboard(m.detail.Operation)
		}
		return m, nil
	case "a":
		m.auto = !m.auto
		return m, nil
	case "h":
		m.showHeaders = !m.showHeaders
		m.renderDetail()
		return m, nil
	case "r":
		if !m.detailLoading {
			m.detailLoading = true
			return m, m.fetchDetail(m.detailID)
		}
		return m, nil
	case "g", "home":
		m.vp.GotoTop()
		return m, nil
	case "G", "end":
		m.vp.GotoBottom()
		return m, nil
	}
	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(msg)
	return m, cmd
}

func (m *Model) startEditing(prompt, placeholder, value string) tea.Cmd {
	m.editing = true
	m.input.Prompt = prompt
	m.input.Placeholder = placeholder
	m.input.SetValue(value)
	m.input.CursorEnd()
	return m.input.Focus()
}

// switchTab moves to the next (dir 1) or previous (dir -1) tab and loads
// it when its data is missing, stale or for other filters.
func (m *Model) switchTab(dir int) tea.Cmd {
	m.tab = tab((int(m.tab) + dir + int(tabCount)) % int(tabCount))
	h := m.tableHeight()
	stale := func(started time.Time) bool { return m.auto && m.now().Sub(started) >= m.interval }
	switch m.tab {
	case tabErrors:
		m.errs.clamp(h)
		if !m.errs.loaded && !m.errs.loading || m.errs.loaded && m.errs.sig != m.errSig() {
			return m.resetErrs()
		}
		if stale(m.errs.started) {
			return m.refreshErrs()
		}
	case tabConnections:
		m.conns.clamp(h)
		if !m.conns.loaded || stale(m.conns.started) {
			return m.refreshConns()
		}
	default:
		m.clampScroll()
		if stale(m.started) {
			return m.refresh()
		}
	}
	return nil
}

// backoff stretches the refresh interval after consecutive failures, e.g.
// when Nango rate-limits the client: 5s, 10s, 20s, 40s, then at most 1m.
func backoff(interval time.Duration, failures int) time.Duration {
	d := interval
	for i := 0; i < failures && d < maxBackoff; i++ {
		d *= 2
	}
	return min(d, max(maxBackoff, interval))
}

func (m *Model) openDetail(id string) tea.Cmd {
	m.screen = screenDetail
	m.detailID = id
	m.detail, m.detailErr = nil, nil
	m.detailLoading = true
	m.layoutDetail()
	m.renderDetail()
	m.vp.GotoTop()
	return m.fetchDetail(id)
}

// parseFilter reads "github slack" or "int:github conn:acme-prod,globex".
// Bare words are integration IDs. Matching is exact, as in the MCP filter.
func parseFilter(s string) (integrations, connections []string) {
	for _, tok := range strings.Fields(s) {
		key, val, ok := strings.Cut(tok, ":")
		if !ok {
			key, val = "int", tok
		}
		for _, v := range strings.Split(val, ",") {
			if v == "" {
				continue
			}
			switch key {
			case "conn", "connection", "c":
				if !slices.Contains(connections, v) {
					connections = append(connections, v)
				}
			default:
				if !slices.Contains(integrations, v) {
					integrations = append(integrations, v)
				}
			}
		}
	}
	return integrations, connections
}

func (m Model) filterText() string {
	var parts []string
	if len(m.f.integrations) > 0 {
		parts = append(parts, "int:"+strings.Join(m.f.integrations, ","))
	}
	if len(m.f.connections) > 0 {
		parts = append(parts, "conn:"+strings.Join(m.f.connections, ","))
	}
	return strings.Join(parts, " ")
}

func next(choices []string, cur string) string {
	i := slices.Index(choices, cur)
	return choices[(i+1)%len(choices)]
}

// rebuild recomputes visible rows, keeping the selected operation selected.
func (m *Model) rebuild() {
	var selID string
	if op, ok := m.selected(); ok {
		selID = op.ID
	}
	m.visible = m.visible[:0]
	for _, op := range m.store.Operations() {
		if m.f.typ != "" && op.Type != m.f.typ {
			continue
		}
		if m.f.group != "" && !m.inGroup(op) {
			continue
		}
		m.visible = append(m.visible, op)
	}
	if selID != "" {
		if i := slices.IndexFunc(m.visible, func(op logs.Operation) bool { return op.ID == selID }); i >= 0 {
			// Keep the selected operation selected. At the top of the list new
			// rows stay in view; further down the selection keeps its screen row.
			if m.offset > 0 {
				m.offset += i - m.cursor
			}
			m.cursor = i
		}
	}
	m.clampScroll()
}

func (m Model) selected() (logs.Operation, bool) {
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return logs.Operation{}, false
	}
	return m.visible[m.cursor], true
}

func (m *Model) move(delta int) {
	m.cursor += delta
	m.clampScroll()
}

func (m *Model) clampScroll() {
	n := len(m.visible)
	m.cursor = max(0, min(m.cursor, n-1))
	h := m.tableHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
	m.offset = max(0, min(m.offset, n-h))
}

// maybeLoadMore fetches the next older page when the cursor reaches the end.
func (m *Model) maybeLoadMore() tea.Cmd {
	if len(m.visible) == 0 || m.cursor < len(m.visible)-1 {
		return nil
	}
	return m.loadMore()
}

func (m *Model) loadMore() tea.Cmd {
	if m.next == "" || m.more || m.loading {
		return nil
	}
	m.more = true
	return m.fetchMore()
}
