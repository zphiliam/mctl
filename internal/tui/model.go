package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	tea "github.com/charmbracelet/bubbletea"

	"mctl/internal/config"
)

const (
	pageStatus  = 0
	pageSubs    = 1
	pageGeo     = 2
	pageService = 3
	pageInstall = 4
	numPages    = 5
)

var navLabels = []string{
	"Status",
	"Subscriptions",
	"Geodata",
	"Service",
	"Install",
}

type pageModel interface {
	Init() tea.Cmd
	Update(tea.Msg) (pageModel, tea.Cmd)
	View(w, h int) string
	Help() string
	Editing() bool
}

// Model is the root Bubble Tea model.
type Model struct {
	cfg          *config.Config
	page         int
	sidebarFocus bool // true = sidebar panel active, false = content panel active
	width        int
	height       int
	ready        bool
	pages        [numPages]pageModel
}

// New creates the root TUI model, starting with sidebar focused.
func New(cfg *config.Config) Model {
	m := Model{cfg: cfg, sidebarFocus: true}
	m.pages[pageStatus] = newStatusModel(cfg)
	m.pages[pageSubs] = newSubsModel(cfg)
	m.pages[pageGeo] = newGeoModel(cfg)
	m.pages[pageService] = newServiceModel(cfg)
	m.pages[pageInstall] = newInstallModel(cfg)
	return m
}

// Run starts the TUI program.
func Run(cfg *config.Config) error {
	p := tea.NewProgram(New(cfg), tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func (m Model) Init() tea.Cmd {
	cmds := make([]tea.Cmd, numPages)
	for i := range m.pages {
		cmds[i] = m.pages[i].Init()
	}
	return tea.Batch(cmds...)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ready = true
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}

		editing := m.pages[m.page].Editing()

		if !editing {
			switch msg.String() {
			case "q":
				return m, tea.Quit

			case "1", "2", "3", "4", "5":
				idx := int(msg.String()[0] - '1')
				if idx >= 0 && idx < numPages {
					m.page = idx
					m.sidebarFocus = false // number key jumps directly into content
					return m, nil
				}

			case "tab":
				m.page = (m.page + 1) % numPages
				return m, nil
			case "shift+tab":
				m.page = (m.page - 1 + numPages) % numPages
				return m, nil

			case "up", "k":
				if m.sidebarFocus {
					m.page = (m.page - 1 + numPages) % numPages
					return m, nil
				}
			case "down", "j":
				if m.sidebarFocus {
					m.page = (m.page + 1) % numPages
					return m, nil
				}

			case "right", "l", "enter":
				if m.sidebarFocus {
					m.sidebarFocus = false
					return m, nil
				}
			case "left", "h":
				if !m.sidebarFocus {
					m.sidebarFocus = true
					return m, nil
				}
			}
		}

		// Deliver key to content page only when content is focused or a form is open
		if !m.sidebarFocus || editing {
			newPage, cmd := m.pages[m.page].Update(msg)
			m.pages[m.page] = newPage
			return m, cmd
		}
		return m, nil
	}

	// Non-key messages (spinner ticks, async results) go to ALL pages
	var cmds []tea.Cmd
	for i := range m.pages {
		newPage, cmd := m.pages[i].Update(msg)
		m.pages[i] = newPage
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	return m, tea.Batch(cmds...)
}

func (m Model) View() string {
	if !m.ready {
		return "\n  Loading..."
	}

	cw, ch := m.contentDims()
	sidebar := m.renderSidebar(ch)
	pageView := m.pages[m.page].View(cw, ch)
	divider := vline(ch + 2)

	body := lipgloss.JoinHorizontal(lipgloss.Top,
		sidebar,
		divider,
		lipgloss.NewStyle().PaddingLeft(2).Width(cw+2).Render(pageView),
	)

	hdiv := hline(m.width)
	return strings.Join([]string{
		m.renderHeader(),
		hdiv,
		body,
		hdiv,
		m.renderFooter(),
	}, "\n")
}

func (m Model) contentDims() (int, int) {
	// sidebar(22) + divider(1) + content-padding(2) + right-margin(1)
	w := m.width - sidebarWidth - 4
	// header(1) + hdiv(1) + hdiv(1) + footer(1) + extra(2)
	h := m.height - 6
	if w < 20 {
		w = 20
	}
	if h < 5 {
		h = 5
	}
	return w, h
}

func (m Model) renderHeader() string {
	title := styleBold.Render("  mctl") + " " + styleMuted.Render("— Mihomo Control")
	var hintText string
	if m.sidebarFocus {
		hintText = "↑↓ switch  → enter  tab cycle  q quit  "
	} else {
		hintText = "← sidebar  ↑↓ navigate  tab cycle  q quit  "
	}
	hints := styleMuted.Render(hintText)
	space := m.width - lipgloss.Width(title) - lipgloss.Width(hints)
	if space < 0 {
		space = 0
	}
	return title + strings.Repeat(" ", space) + hints
}

func (m Model) renderSidebar(h int) string {
	var rows []string
	for i, label := range navLabels {
		if i == m.page {
			if m.sidebarFocus {
				// Sidebar focused: bright highlight with arrow
				text := fmt.Sprintf("▶ %d  %s", i+1, label)
				rows = append(rows, styleNavActive.Width(sidebarWidth).Render(text))
			} else {
				// Content focused: show current page without background
				text := fmt.Sprintf("  %d  %s", i+1, label)
				rows = append(rows, styleNavCurrent.Width(sidebarWidth).Render(text))
			}
		} else {
			text := fmt.Sprintf("  %d  %s", i+1, label)
			rows = append(rows, styleNavItem.Width(sidebarWidth).Render(text))
		}
	}
	content := strings.Join(rows, "\n")
	return styleSidebar.Width(sidebarWidth).Height(h + 2).Render(content)
}

func (m Model) renderFooter() string {
	help := m.pages[m.page].Help()
	return styleMuted.Render("  " + help)
}
