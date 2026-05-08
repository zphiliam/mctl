package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const sidebarWidth = 22

var (
	cGreen  = lipgloss.Color("#00d787")
	cYellow = lipgloss.Color("#ffd700")
	cRed    = lipgloss.Color("#ff5f5f")
	cBlue   = lipgloss.Color("#87afff")
	cPurple = lipgloss.Color("#af87ff")
	cGray   = lipgloss.Color("#767676")
	cDim    = lipgloss.Color("#3a3a3a")
	cWhite  = lipgloss.Color("#e4e4e4")
	cNavBg  = lipgloss.Color("#1a1a4e")
	cRowBg  = lipgloss.Color("#1e1e2e")
)

var (
	styleSidebar = lipgloss.NewStyle().
			PaddingTop(1)

	styleNavItem = lipgloss.NewStyle().
			Foreground(cGray).
			PaddingLeft(3)

	// Active page, sidebar focused: full highlight with arrow
	styleNavActive = lipgloss.NewStyle().
			Bold(true).
			Foreground(cWhite).
			Background(cNavBg).
			PaddingLeft(2)

	// Active page, content focused: bold white, no background
	styleNavCurrent = lipgloss.NewStyle().
			Bold(true).
			Foreground(cWhite).
			PaddingLeft(3)

	styleSection = lipgloss.NewStyle().
			Bold(true).
			Foreground(cPurple)

	styleDimStyle = lipgloss.NewStyle().Foreground(cDim)
	styleGreen    = lipgloss.NewStyle().Foreground(cGreen)
	styleRed      = lipgloss.NewStyle().Foreground(cRed)
	styleYellow   = lipgloss.NewStyle().Foreground(cYellow)
	styleBlue     = lipgloss.NewStyle().Foreground(cBlue)
	styleGray     = lipgloss.NewStyle().Foreground(cGray)
	styleBold     = lipgloss.NewStyle().Bold(true)
	styleKey      = lipgloss.NewStyle().Foreground(cYellow).Bold(true)
	styleMuted    = lipgloss.NewStyle().Foreground(cGray)

	styleRowSelected = lipgloss.NewStyle().
				Background(cRowBg).
				Foreground(cWhite)

	styleFlashOK  = lipgloss.NewStyle().Foreground(cGreen)
	styleFlashErr = lipgloss.NewStyle().Foreground(cRed)

	styleInputLabel = lipgloss.NewStyle().
			Foreground(cPurple).
			Bold(true)

	styleBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cDim).
			Padding(1, 2)
)

func dot(active bool) string {
	if active {
		return styleGreen.Render("●")
	}
	return styleRed.Render("●")
}

// kh renders a single key hint like "[u] update"
func kh(key, desc string) string {
	return styleKey.Render("["+key+"]") + " " + styleMuted.Render(desc)
}

func hline(w int) string {
	if w <= 0 {
		return ""
	}
	return styleDimStyle.Render(strings.Repeat("─", w))
}

func vline(h int) string {
	if h <= 0 {
		return ""
	}
	lines := make([]string, h)
	for i := range lines {
		lines[i] = styleDimStyle.Render("│")
	}
	return strings.Join(lines, "\n")
}
