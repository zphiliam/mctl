package tui

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"mctl/internal/config"
	"mctl/internal/systemd"
)

type statusData struct {
	mihomoVer  string
	svcActive  bool
	svcStatus  string
	svcMode    string // "user" or "system"
	activeSub  string
	controller string
	dashURL    string
}

type statusLoadedMsg struct{ data statusData }

type statusModel struct {
	cfg     *config.Config
	data    statusData
	loading bool
	spin    spinner.Model
	w, h    int
}

func newStatusModel(cfg *config.Config) statusModel {
	s := spinner.New()
	s.Spinner = spinner.MiniDot
	s.Style = styleBlue
	return statusModel{cfg: cfg, loading: true, spin: s}
}

func (m statusModel) Init() tea.Cmd {
	return tea.Batch(m.spin.Tick, loadStatusCmd(m.cfg))
}

func (m statusModel) Update(msg tea.Msg) (pageModel, tea.Cmd) {
	switch msg := msg.(type) {
	case statusLoadedMsg:
		m.data = msg.data
		m.loading = false
		return m, nil

	case binaryUpdatedMsg, svcChangedMsg, subsChangedMsg:
		m.loading = true
		return m, tea.Batch(m.spin.Tick, loadStatusCmd(m.cfg))

	case spinner.TickMsg:
		if m.loading {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}

	case tea.KeyMsg:
		if msg.String() == "r" {
			m.loading = true
			return m, tea.Batch(m.spin.Tick, loadStatusCmd(m.cfg))
		}
	}
	return m, nil
}

func (m statusModel) View(w, h int) string {
	m.w, m.h = w, h
	if m.loading {
		return fmt.Sprintf("\n  %s  Checking status...", m.spin.View())
	}

	d := m.data
	var sb strings.Builder

	// ── Mihomo ──────────────────────────────────────
	sb.WriteString(styleSection.Render("Mihomo") + "\n")
	sb.WriteString(hline(min(w, 44)) + "\n\n")

	binVer := d.mihomoVer
	if binVer == "" {
		binVer = styleRed.Render("not found  ") + styleMuted.Render("run: mctl install")
	} else {
		binVer = styleGreen.Render(binVer)
	}
	sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Version"), binVer))
	sb.WriteString(fmt.Sprintf("  %-14s %s\n\n", styleMuted.Render("Path"), styleDimStyle.Render(m.cfg.MihomoPath)))

	// ── Service ──────────────────────────────────────
	sb.WriteString(styleSection.Render("Service") + "\n")
	sb.WriteString(hline(min(w, 44)) + "\n\n")

	svcDot := dot(d.svcActive)
	var svcText string
	if d.svcActive {
		svcText = styleGreen.Render(d.svcStatus)
	} else {
		svcText = styleRed.Render(d.svcStatus)
	}
	if d.svcMode != "" {
		svcText += "  " + styleMuted.Render("("+d.svcMode+")")
	}
	sb.WriteString(fmt.Sprintf("  %s  %s\n\n", svcDot, svcText))

	// ── Active Subscription ───────────────────────────
	sb.WriteString(styleSection.Render("Active Subscription") + "\n")
	sb.WriteString(hline(min(w, 44)) + "\n\n")

	if d.activeSub != "" {
		sb.WriteString(fmt.Sprintf("  %s  %s\n\n",
			dot(true),
			styleBold.Render(d.activeSub),
		))
	} else {
		sb.WriteString(fmt.Sprintf("  %s  %s\n\n",
			dot(false),
			styleMuted.Render("none — press 2 to manage subscriptions"),
		))
	}

	// ── Controller ────────────────────────────────────
	if d.controller != "" {
		sb.WriteString(styleSection.Render("Controller") + "\n")
		sb.WriteString(hline(min(w, 44)) + "\n\n")
		sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("API"), d.controller))
		sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Dashboard"), styleBlue.Render(d.dashURL)))
	}

	return sb.String()
}

func (m statusModel) Help() string {
	return kh("r", "refresh") + "  " + kh("2", "subscriptions") + "  " + kh("4", "service")
}

func (m statusModel) Editing() bool { return false }

func loadStatusCmd(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		d := statusData{}

		// Mihomo version
		if out, err := exec.Command(cfg.MihomoPath, "-v").Output(); err == nil {
			line := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
			d.mihomoVer = strings.TrimSpace(line)
		}

		// Service status — try user first, then system
		if status, ok := systemd.ActiveStatus(systemd.ModeUser); ok {
			d.svcStatus = status
			d.svcActive = status == "active"
			d.svcMode = "user"
		} else if status, ok := systemd.ActiveStatus(systemd.ModeSystem); ok {
			d.svcStatus = status
			d.svcActive = status == "active"
			d.svcMode = "system"
		} else {
			d.svcStatus = "not installed"
		}

		// Active subscription via symlink
		symlinkPath := filepath.Join(cfg.ConfigDir, "config.yaml")
		if target, err := os.Readlink(symlinkPath); err == nil {
			d.activeSub = strings.TrimSuffix(filepath.Base(target), ".yaml")
		}

		// Controller
		if cfg.Controller.Listen != "" {
			listen := cfg.Controller.Listen
			host := listen
			if strings.HasPrefix(host, "0.0.0.0:") {
				host = "127.0.0.1:" + host[8:]
			} else if strings.HasPrefix(host, "[::]:") {
				host = "127.0.0.1:" + host[5:]
			}
			d.controller = "http://" + host

			parts := strings.SplitN(host, ":", 2)
			hostname, port := parts[0], "9090"
			if len(parts) == 2 {
				port = parts[1]
			}
			q := url.Values{}
			q.Set("hostname", hostname)
			q.Set("port", port)
			if cfg.Controller.Secret != "" {
				q.Set("secret", cfg.Controller.Secret)
			}
			d.dashURL = "https://metacubex.github.io/metacubexd/#/?" + q.Encode()
		}

		return statusLoadedMsg{data: d}
	}
}


