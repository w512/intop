package ui

import (
	"strings"
)

type helpSection struct {
	title string
	keys  [][2]string
}

// helpSections lists the keys of the current screen, then the global ones.
func (m Model) helpSections() []helpSection {
	nav := [2]string{"↑ ↓  j k  pgup pgdn  g G", "move"}
	var s []helpSection
	switch {
	case m.screen == screenDetail:
		s = append(s, helpSection{"Operation details", [][2]string{
			{"↑ ↓  pgup pgdn  g G", "scroll"},
			{"/", "find text in the operation and its messages"},
			{"n  N", "next and previous match"},
			{"esc", "clear the search, then go back"},
			{"h", "show or hide HTTP headers (secrets stay masked)"},
			{"r", "refresh now"},
			{"a", "auto refresh on or off (running operations refresh on their own)"},
			{"y", "copy the operation ID"},
			{"Y", "copy the operation and its messages as JSON"},
			{"O", "open the operation in the Nango dashboard"},
		}})
	case m.tab == tabErrors:
		s = append(s, helpSection{"Errors: failed and timed-out operations grouped by error", [][2]string{
			nav,
			{"enter", "operations in this group"},
			{"o", "details of the newest operation in the group"},
			{"y", "copy the error text"},
			{"O", "open the newest operation in the Nango dashboard"},
			{"p", "period: 15m, 1h, 24h, 7d"},
			{"/", "filter by integration or connection: github  int:github conn:acme-prod"},
			{"c", "clear filters"},
			{"r", "refresh now"},
			{"a", "auto refresh on or off"},
		}})
	case m.tab == tabConnections:
		s = append(s, helpSection{"Connections: broken ones first", [][2]string{
			nav,
			{"enter", "operations of this connection (errors only if it is broken)"},
			{"o", "the operation that recorded the connection's error"},
			{"e", "only connections with errors"},
			{"/", "search by connection ID, end user or integration"},
			{"y", "copy the connection ID"},
			{"c", "clear search"},
			{"n", "load more"},
			{"r", "refresh now"},
			{"a", "auto refresh on or off"},
		}})
	default:
		s = append(s, helpSection{"Operations", [][2]string{
			nav,
			{"enter", "messages of the selected operation"},
			{"e", "errors only (failed, timeout)"},
			{"s", "cycle states"},
			{"t", "cycle operation types"},
			{"p", "period: 15m, 1h, 24h, 7d"},
			{"/", "filter: github  int:github,slack conn:acme-prod"},
			{"c", "clear filters"},
			{"y", "copy the operation ID"},
			{"Y", "copy the operation as JSON"},
			{"O", "open the operation in the Nango dashboard"},
			{"n", "load older operations (also automatic at the end)"},
			{"r", "refresh now"},
			{"a", "auto refresh on or off"},
			{"+ -", "refresh interval"},
		}})
	}
	s = append(s, helpSection{"Everywhere", [][2]string{
		{"tab  shift+tab", "Operations, Errors, Connections"},
		{"u", "show or hide end-user names, emails and organizations"},
		{"x", "hide the warning under the header"},
		{"?", "this help"},
		{"q", "quit"},
	}})
	return s
}

func (m Model) viewHelp() string {
	lines := []string{m.headerLine("help"), ""}
	keyW := 0
	for _, sec := range m.helpSections() {
		for _, k := range sec.keys {
			keyW = max(keyW, len([]rune(k[0])))
		}
	}
	for _, sec := range m.helpSections() {
		lines = append(lines, " "+styleSection.Render(sec.title))
		for _, k := range sec.keys {
			pad := strings.Repeat(" ", keyW-len([]rune(k[0])))
			lines = append(lines, fit("   "+styleKey.Render(k[0])+pad+"  "+k[1], m.width))
		}
		lines = append(lines, "")
	}
	body := max(1, m.height-1)
	if len(lines) > body {
		lines = lines[:body]
	}
	for len(lines) < body {
		lines = append(lines, "")
	}
	lines = append(lines, m.helpLine([][2]string{{"any key", "close"}}))
	return strings.Join(lines, "\n")
}
