package ui

import (
	"encoding/json"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"

	"github.com/w512/intop/internal/logs"
	"github.com/w512/intop/internal/redact"
)

const flashFor = 3 * time.Second

// setFlash shows a short status message in place of the key help.
func (m *Model) setFlash(ok bool, s string) {
	m.flash, m.flashOK, m.flashAt = s, ok, m.now()
}

func (m Model) flashActive() bool {
	return m.flash != "" && m.now().Sub(m.flashAt) < flashFor
}

// footer is the key help, or a recent status message.
func (m Model) footer(keys [][2]string) string {
	if m.flashActive() {
		st := styleOK
		if !m.flashOK {
			st = styleWarn
		}
		return fit(" "+st.Render(m.flash), m.width)
	}
	return m.helpLine(keys)
}

// copyText puts s on the system clipboard. Without one (for example over
// SSH) it asks the terminal to do it with OSC 52.
func (m *Model) copyText(what, s string) tea.Cmd {
	if s == "" {
		m.setFlash(false, "Nothing to copy")
		return nil
	}
	if err := m.cfg.Clipboard(s); err != nil {
		m.setFlash(true, "Copied "+what+" through the terminal (OSC 52)")
		return tea.SetClipboard(s)
	}
	m.setFlash(true, "Copied "+what)
	return nil
}

// operationJSON is the operation, and its messages when loaded, as indented
// JSON. Secrets are always masked; personal data follows the u toggle, so
// the copy matches the screen.
func (m *Model) operationJSON(op logs.Operation, msgs []logs.Message) string {
	var v any = op.Raw
	if msgs != nil {
		raw := make([]any, 0, len(msgs))
		for _, msg := range msgs {
			raw = append(raw, msg.Raw)
		}
		v = map[string]any{"operation": op.Raw, "messages": raw}
	}
	b, err := json.MarshalIndent(m.private(redact.Value(v)), "", "  ")
	if err != nil {
		return ""
	}
	return redact.Text(string(b))
}

// dashboardURL links to the operation in the Nango dashboard, the same way
// Nango's own Slack notifications do.
func dashboardURL(base, env string, op logs.Operation) string {
	q := url.Values{}
	q.Set("operationId", op.ID)
	if !op.CreatedAt.IsZero() {
		end := op.CreatedAt
		if op.EndedAt.After(end) {
			end = op.EndedAt
		}
		q.Set("from", op.CreatedAt.Add(-time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"))
		q.Set("to", end.Add(time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	return strings.TrimRight(base, "/") + "/" + url.PathEscape(env) + "/logs?" + q.Encode()
}

func (m *Model) openInDashboard(op logs.Operation) tea.Cmd {
	if m.cfg.DashboardURL == "" {
		m.setFlash(false, "No dashboard for demo data")
		return nil
	}
	env := op.EnvironmentName
	if env == "" {
		m.setFlash(false, "The operation does not name its environment, so there is no dashboard link")
		return nil
	}
	u := dashboardURL(m.cfg.DashboardURL, env, op)
	if err := m.cfg.OpenURL(u); err != nil {
		m.setFlash(false, "Could not open a browser; link copied instead")
		return m.copyText("link", u)
	}
	m.setFlash(true, "Opened in the Nango dashboard")
	return nil
}

func systemClipboard(s string) error {
	if clipboard.Unsupported {
		return errNoClipboard
	}
	return clipboard.WriteAll(s)
}

type clipboardError string

func (e clipboardError) Error() string { return string(e) }

const errNoClipboard = clipboardError("no system clipboard")

func openBrowser(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
