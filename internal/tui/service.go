package tui

import (
	"fmt"
	"os"
	"os/exec"
	osuser "os/user"
	"strings"
	"text/template"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"mctl/internal/config"
	"mctl/internal/systemd"
)

type svcInfo struct {
	active  bool
	status  string // "active", "inactive", "failed", "not installed", ...
	enabled bool
	mode    string // "user" | "system"
}

type svcLoadedMsg struct{ info svcInfo }
type svcCmdMsg struct {
	action string
	err    error
}

type serviceModel struct {
	cfg      *config.Config
	info     svcInfo
	loading  bool
	running  string // currently executing action
	flash    string
	flashErr bool
	spin     spinner.Model
	w, h     int
}

func newServiceModel(cfg *config.Config) serviceModel {
	s := spinner.New()
	s.Spinner = spinner.MiniDot
	s.Style = styleBlue

	return serviceModel{cfg: cfg, loading: true, spin: s}
}

func (m serviceModel) Init() tea.Cmd {
	return tea.Batch(m.spin.Tick, loadSvcCmd(m.cfg))
}

func (m serviceModel) Update(msg tea.Msg) (pageModel, tea.Cmd) {
	switch msg := msg.(type) {
	case svcLoadedMsg:
		m.info = msg.info
		m.loading = false
		m.running = ""
		return m, nil

	case svcChangedMsg:
		// Triggered by other pages (e.g. install completion, sub update restart).
		m.loading = true
		return m, tea.Batch(m.spin.Tick, loadSvcCmd(m.cfg))

	case svcCmdMsg:
		m.running = ""
		if msg.err != nil {
			m.flash = fmt.Sprintf("⚠  %s failed: %s", msg.action, msg.err.Error())
			m.flashErr = true
		} else {
			m.flash = fmt.Sprintf("✓  %s", msg.action)
			m.flashErr = false
		}
		// Reload status
		return m, tea.Batch(clearFlashCmdTyped(), loadSvcCmd(m.cfg))

	case clearFlashMsg:
		m.flash = ""
		return m, nil

	case spinner.TickMsg:
		if m.loading || m.running != "" {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}

	case tea.KeyMsg:
		if m.loading || m.running != "" {
			return m, nil
		}
		switch msg.String() {
		case "r":
			m.loading = true
			return m, tea.Batch(m.spin.Tick, loadSvcCmd(m.cfg))
		case "s":
			return m, m.execSvcAction("start")
		case "x":
			return m, m.execSvcAction("stop")
		case "R":
			return m, m.execSvcAction("restart")
		case "L":
			return m, m.execSvcAction("reload")
		case "e":
			return m, m.execSvcAction("enable")
		case "d":
			return m, m.execSvcAction("disable")
		case "i":
			return m, m.installServiceCmd()
		}
	}
	return m, nil
}

func (m serviceModel) execSvcAction(action string) tea.Cmd {
	m.running = action
	return tea.Batch(m.spin.Tick, runSvcCmd(m.cfg, action))
}

func (m serviceModel) View(w, h int) string {
	m.w, m.h = w, h
	var sb strings.Builder

	sb.WriteString(styleSection.Render("Service Control") + "\n")
	sb.WriteString(hline(min(w, 60)) + "\n\n")

	if m.loading {
		sb.WriteString(fmt.Sprintf("  %s  Loading...\n", m.spin.View()))
		return sb.String()
	}

	// Status
	svcDot := dot(m.info.active)
	var statusText string
	if m.info.active {
		statusText = styleGreen.Render(m.info.status)
	} else {
		statusText = styleRed.Render(m.info.status)
	}
	if m.info.mode != "" {
		statusText += "  " + styleMuted.Render("("+m.info.mode+")")
	}

	enabledText := styleMuted.Render("disabled")
	if m.info.enabled {
		enabledText = styleGreen.Render("enabled")
	}

	sb.WriteString(fmt.Sprintf("  %s  %s  ·  %s\n\n", svcDot, statusText, enabledText))

	if m.running != "" {
		sb.WriteString(fmt.Sprintf("  %s  %s...\n\n", m.spin.View(), m.running))
	}

	// Action buttons
	sb.WriteString(styleMuted.Render("  Actions") + "\n")
	sb.WriteString(hline(min(w, 40)) + "\n\n")

	actions := []string{
		kh("s", "start"),
		kh("x", "stop"),
		kh("R", "restart"),
		kh("L", "reload"),
	}
	sb.WriteString("  " + strings.Join(actions, "  ") + "\n\n")

	toggleActions := []string{
		kh("e", "enable"),
		kh("d", "disable"),
		kh("i", "install service"),
		kh("r", "refresh"),
	}
	sb.WriteString("  " + strings.Join(toggleActions, "  ") + "\n")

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

func (m serviceModel) Help() string {
	return kh("s", "start") + "  " + kh("x", "stop") + "  " + kh("R", "restart") +
		"  " + kh("e/d", "enable/disable") + "  " + kh("i", "install") + "  " + kh("r", "refresh")
}

func (m serviceModel) Editing() bool { return false }

// ── Tea commands ──────────────────────────────────────────────────

func cfgFallbackMode(cfg *config.Config) systemd.Mode {
	if cfg.Service.UserService {
		return systemd.ModeUser
	}
	return systemd.ModeSystem
}

func loadSvcCmd(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		info := svcInfo{}

		if !systemd.Available() {
			info.status = "systemctl not available"
			return svcLoadedMsg{info: info}
		}

		// Pick the mode that is *currently* live: active first, then unit-on-disk.
		userStatus, userOK := systemd.ActiveStatus(systemd.ModeUser)
		sysStatus, sysOK := systemd.ActiveStatus(systemd.ModeSystem)

		var mode systemd.Mode
		switch {
		case userOK:
			mode = systemd.ModeUser
			info.status = userStatus
			info.active = userStatus == "active"
		case sysOK:
			mode = systemd.ModeSystem
			info.status = sysStatus
			info.active = sysStatus == "active"
		default:
			info.status = "not installed"
			return svcLoadedMsg{info: info}
		}
		info.mode = mode.String()
		info.enabled = systemd.IsEnabled(mode)
		return svcLoadedMsg{info: info}
	}
}

func runSvcCmd(cfg *config.Config, action string) tea.Cmd {
	return func() tea.Msg {
		mode := systemd.DetectMode(cfgFallbackMode(cfg))
		if err := systemd.Run(mode, action); err != nil {
			return svcCmdMsg{action: action, err: err}
		}
		return svcCmdMsg{action: action}
	}
}

func (m serviceModel) installServiceCmd() tea.Cmd {
	return func() tea.Msg {
		cfg := m.cfg
		mode := cfgFallbackMode(cfg)
		data := struct {
			BinPath   string
			ConfigDir string
			User      string
			Group     string
		}{
			BinPath:   cfg.MihomoPath,
			ConfigDir: cfg.ConfigDir,
			User:      cfg.Service.User,
			Group:     cfg.Service.Group,
		}

		tmplStr := config.SystemServiceTemplate
		if mode.IsUser() {
			tmplStr = config.UserServiceTemplate
		}
		destPath := systemd.UnitPath(mode)

		if err := os.MkdirAll(systemd.UserUnitDir(), 0755); mode.IsUser() && err != nil {
			return svcCmdMsg{action: "install", err: err}
		}

		tmpl, err := template.New("svc").Parse(tmplStr)
		if err != nil {
			return svcCmdMsg{action: "install", err: err}
		}

		f, err := os.Create(destPath)
		if err != nil {
			return svcCmdMsg{action: "install", err: err}
		}
		defer f.Close()

		if err := tmpl.Execute(f, data); err != nil {
			return svcCmdMsg{action: "install", err: err}
		}

		if err := systemd.DaemonReload(mode); err != nil {
			return svcCmdMsg{action: "install", err: err}
		}
		if err := systemd.Run(mode, "enable"); err != nil {
			return svcCmdMsg{action: "install", err: fmt.Errorf("enable: %w", err)}
		}

		if mode.IsUser() {
			if u, err := osuser.Current(); err == nil {
				exec.Command("loginctl", "enable-linger", u.Username).Run()
			}
		}

		return svcCmdMsg{action: "install service"}
	}
}
