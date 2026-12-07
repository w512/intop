package ui

import (
	"charm.land/lipgloss/v2"

	"github.com/w512/intop/internal/logs"
)

// ANSI palette indices keep colours consistent with the user's terminal theme.
var (
	colRed    = lipgloss.Color("1")
	colGreen  = lipgloss.Color("2")
	colYellow = lipgloss.Color("3")
	colBlue   = lipgloss.Color("4")
	colCyan   = lipgloss.Color("6")
	colGray   = lipgloss.Color("8")
	colOrange = lipgloss.Color("208")

	styleTitle    = lipgloss.NewStyle().Bold(true).Foreground(colCyan)
	styleDim      = lipgloss.NewStyle().Foreground(colGray)
	styleBold     = lipgloss.NewStyle().Bold(true)
	styleHeader   = lipgloss.NewStyle().Bold(true).Underline(true)
	styleSelected = lipgloss.NewStyle().Reverse(true)
	styleKey      = lipgloss.NewStyle().Bold(true).Foreground(colCyan)
	styleWarn     = lipgloss.NewStyle().Foreground(colYellow)
	styleError    = lipgloss.NewStyle().Foreground(colRed)
	styleOK       = lipgloss.NewStyle().Foreground(colGreen)
	styleDemo     = lipgloss.NewStyle().Foreground(colYellow).Bold(true)
	styleSection  = lipgloss.NewStyle().Bold(true).Foreground(colBlue)
	styleRule     = lipgloss.NewStyle().Foreground(colGray)
	styleTab      = lipgloss.NewStyle().Bold(true).Reverse(true)

	styleMatch        = lipgloss.NewStyle().Background(colYellow).Foreground(lipgloss.Color("0"))
	styleMatchCurrent = lipgloss.NewStyle().Background(colOrange).Foreground(lipgloss.Color("0")).Bold(true)
)

func stateStyle(state string) lipgloss.Style {
	switch state {
	case logs.StateSuccess:
		return lipgloss.NewStyle().Foreground(colGreen)
	case logs.StateFailed:
		return lipgloss.NewStyle().Foreground(colRed).Bold(true)
	case logs.StateTimeout:
		return lipgloss.NewStyle().Foreground(colOrange).Bold(true)
	case logs.StateRunning:
		return lipgloss.NewStyle().Foreground(colCyan)
	case logs.StateCancelled:
		return lipgloss.NewStyle().Foreground(colYellow)
	case logs.StateWaiting:
		return lipgloss.NewStyle().Foreground(colGray)
	}
	return lipgloss.NewStyle()
}

func levelStyle(level string) lipgloss.Style {
	switch level {
	case "error":
		return lipgloss.NewStyle().Foreground(colRed).Bold(true)
	case "warn":
		return lipgloss.NewStyle().Foreground(colYellow)
	case "debug":
		return lipgloss.NewStyle().Foreground(colGray)
	}
	return lipgloss.NewStyle().Foreground(colBlue)
}

func codeStyle(code int) lipgloss.Style {
	switch {
	case code >= 500:
		return lipgloss.NewStyle().Foreground(colRed).Bold(true)
	case code >= 400:
		return lipgloss.NewStyle().Foreground(colOrange).Bold(true)
	case code >= 300:
		return lipgloss.NewStyle().Foreground(colYellow)
	case code >= 200:
		return lipgloss.NewStyle().Foreground(colGreen)
	}
	return lipgloss.NewStyle()
}
