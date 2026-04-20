package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"mctl/internal/config"
)

type geoEntry struct {
	file    config.GeoFile
	exists  bool
	size    int64
	modtime time.Time
}

type geoUpdatedMsg struct {
	name string
	err  error
}

type geoModel struct {
	cfg      *config.Config
	entries  []geoEntry
	cursor   int
	updating map[string]bool
	flash    string
	flashErr bool
	spin     spinner.Model
	w, h     int
}

func newGeoModel(cfg *config.Config) geoModel {
	s := spinner.New()
	s.Spinner = spinner.MiniDot
	s.Style = styleYellow

	return geoModel{
		cfg:      cfg,
		entries:  loadGeoEntries(cfg),
		updating: make(map[string]bool),
		spin:     s,
	}
}

func loadGeoEntries(cfg *config.Config) []geoEntry {
	dir := cfg.GeoData.Dir
	entries := make([]geoEntry, len(cfg.GeoData.Files))
	for i, f := range cfg.GeoData.Files {
		path := filepath.Join(dir, f.Name)
		e := geoEntry{file: f}
		if info, err := os.Stat(path); err == nil {
			e.exists = true
			e.size = info.Size()
			e.modtime = info.ModTime()
		}
		entries[i] = e
	}
	return entries
}

func (m geoModel) Init() tea.Cmd {
	return nil
}

func (m geoModel) Update(msg tea.Msg) (pageModel, tea.Cmd) {
	switch msg := msg.(type) {
	case geoUpdatedMsg:
		delete(m.updating, msg.name)
		m.entries = loadGeoEntries(m.cfg)
		if msg.err != nil {
			m.flash = "Update failed: " + msg.err.Error()
			m.flashErr = true
		} else {
			m.flash = "✓ Updated: " + msg.name
			m.flashErr = false
		}
		return m, clearFlashCmdTyped()

	case clearFlashMsg:
		m.flash = ""
		return m, nil

	case spinner.TickMsg:
		if len(m.updating) > 0 {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}

	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.entries)-1 {
				m.cursor++
			}
		case "enter", "u":
			if len(m.entries) > 0 {
				return m, m.startUpdate(m.entries[m.cursor].file.Name)
			}
		case "U":
			return m, m.startUpdateAll()
		}
	}
	return m, nil
}

func (m geoModel) startUpdate(name string) tea.Cmd {
	m.updating[name] = true
	return tea.Batch(m.spin.Tick, updateGeoCmd(m.cfg, name))
}

func (m geoModel) startUpdateAll() tea.Cmd {
	if len(m.entries) == 0 {
		return nil
	}
	cmds := make([]tea.Cmd, 0, len(m.entries)+1)
	for _, e := range m.entries {
		m.updating[e.file.Name] = true
		cmds = append(cmds, updateGeoCmd(m.cfg, e.file.Name))
	}
	cmds = append(cmds, m.spin.Tick)
	return tea.Batch(cmds...)
}

func (m geoModel) View(w, h int) string {
	m.w, m.h = w, h
	var sb strings.Builder

	sb.WriteString(styleSection.Render("Geodata Files") + "\n")
	sb.WriteString(hline(min(w, 60)) + "\n\n")

	if len(m.entries) == 0 {
		sb.WriteString(styleMuted.Render("  No geodata files configured.") + "\n")
		return sb.String()
	}

	for i, e := range m.entries {
		cursor := "  "
		if i == m.cursor {
			cursor = styleYellow.Render("▶ ")
		}

		// Status
		var statusStr string
		if m.updating[e.file.Name] {
			statusStr = styleYellow.Render(m.spin.View() + " updating...")
		} else if !e.exists {
			statusStr = styleRed.Render("missing")
		} else {
			statusStr = styleGreen.Render("ok") +
				"  " + styleMuted.Render(humanBytes(e.size)) +
				"  " + styleDimStyle.Render(timeAgo(e.modtime))
		}

		name := e.file.Name
		if !e.exists {
			name = styleRed.Render(name)
		}

		line := fmt.Sprintf("%s%-20s  %s", cursor, name, statusStr)
		if i == m.cursor {
			line = styleRowSelected.Width(w).Render(line)
		}
		sb.WriteString(line + "\n")
	}

	if m.flash != "" {
		sb.WriteString("\n")
		if m.flashErr {
			sb.WriteString("  " + styleFlashErr.Render(m.flash))
		} else {
			sb.WriteString("  " + styleFlashOK.Render(m.flash))
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

func (m geoModel) Help() string {
	return kh("enter/u", "update selected") + "  " + kh("U", "update all")
}

func (m geoModel) Editing() bool   { return false }
func (m geoModel) HasCursor() bool { return len(m.entries) > 0 }

func updateGeoCmd(cfg *config.Config, name string) tea.Cmd {
	return func() tea.Msg {
		for _, f := range cfg.GeoData.Files {
			if f.Name == name {
				dest := filepath.Join(cfg.GeoData.Dir, f.Name)
				if err := quietDownload(f.URL, dest); err != nil {
					return geoUpdatedMsg{name: name, err: err}
				}
				return geoUpdatedMsg{name: name}
			}
		}
		return geoUpdatedMsg{name: name, err: fmt.Errorf("file not found in config")}
	}
}

