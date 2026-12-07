package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// missing marks a field the API did not return.
const missing = "—"

func orMissing(s string) string {
	if s == "" {
		return missing
	}
	return s
}

// fmtDuration renders 340ms, 1.2s, 2m05s.
func fmtDuration(d time.Duration) string {
	switch {
	case d < 0:
		return missing
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < 10*time.Second:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

// fmtInterval renders a refresh interval: 5s, 1m30s.
func fmtInterval(d time.Duration) string {
	s := d.Round(time.Second).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	return s
}

// fmtAgo renders "just now", "12s ago", "3m ago".
func fmtAgo(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < 2*time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh ago", int(d.Hours()))
}

// fmtListTime shows the time of day for today and the date otherwise.
func fmtListTime(now, t time.Time) string {
	if t.IsZero() {
		return missing
	}
	t = t.Local()
	ny, nm, nd := now.Local().Date()
	ty, tm, td := t.Date()
	if ny == ty && nm == tm && nd == td {
		return t.Format("15:04:05")
	}
	return t.Format("Jan 02 15:04")
}

func fmtFullTime(t time.Time) string {
	if t.IsZero() {
		return missing
	}
	return t.Local().Format("2006-01-02 15:04:05.000")
}

// fit pads or truncates s to exactly w cells.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) > w {
		return ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

// compactJSON renders a value on one line.
func compactJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// indentJSON renders a value over several lines.
func indentJSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// wrapIndent wraps text to width and indents every line after the first.
func wrapIndent(text string, width int, indent string) string {
	if width <= len(indent)+10 {
		return text
	}
	wrapped := ansi.Wrap(text, width-len(indent), " ,/&?")
	lines := strings.Split(wrapped, "\n")
	for i := range lines {
		lines[i] = indent + lines[i]
	}
	return strings.Join(lines, "\n")
}
