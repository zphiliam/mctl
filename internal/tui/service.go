package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"mctl/internal/config"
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

func (m serviceModel) Editing() bool   { return false }
func (m serviceModel) HasCursor() bool { return false }

// ── Tea commands ──────────────────────────────────────────────────

func loadSvcCmd(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		info := svcInfo{}

		// Try user service first
		if out, err := exec.Command("systemctl", "--user", "is-active", "mihomo").Output(); err == nil {
			info.status = strings.TrimSpace(string(out))
			info.active = info.status == "active"
			info.mode = "user"
		} else if out2, err2 := exec.Command("systemctl", "is-active", "mihomo").Output(); err2 == nil {
			info.status = strings.TrimSpace(string(out2))
			info.active = info.status == "active"
			info.mode = "system"
		} else {
			info.status = "not installed"
			return svcLoadedMsg{info: info}
		}

		// Check if enabled
		var enableArgs []string
		if info.mode == "user" {
			enableArgs = []string{"--user", "is-enabled", "mihomo"}
		} else {
			enableArgs = []string{"is-enabled", "mihomo"}
		}
		if out, err := exec.Command("systemctl", enableArgs...).Output(); err == nil {
			info.enabled = strings.TrimSpace(string(out)) == "enabled"
		}

		return svcLoadedMsg{info: info}
	}
}

func runSvcCmd(cfg *config.Config, action string) tea.Cmd {
	return func() tea.Msg {
		// Determine user vs system
		userMode := cfg.Service.UserService
		var args []string
		if userMode {
			args = []string{"--user", action, "mihomo"}
		} else {
			args = []string{action, "mihomo"}
		}

		out, err := exec.Command("systemctl", args...).CombinedOutput()
		if err != nil {
			return svcCmdMsg{action: action, err: fmt.Errorf("%s: %s", err.Error(), strings.TrimSpace(string(out)))}
		}
		return svcCmdMsg{action: action}
	}
}

const userServiceTemplate = `[Unit]
Description=mihomo Daemon, Another Clash Kernel.
After=network.target NetworkManager.service systemd-networkd.service iwd.service

[Service]
Type=simple
LimitNPROC=500
LimitNOFILE=1000000
Restart=always
RestartSec=5s
ExecStart={{.BinPath}} -d {{.ConfigDir}}
ExecReload=/bin/kill -HUP $MAINPID

[Install]
WantedBy=default.target
`

const systemServiceTemplate = `[Unit]
Description=mihomo Daemon, Another Clash Kernel.
After=network.target NetworkManager.service systemd-networkd.service iwd.service

[Service]
Type=simple
LimitNPROC=500
LimitNOFILE=1000000
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_SYS_TIME CAP_SYS_PTRACE CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_SYS_TIME CAP_SYS_PTRACE CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE
Restart=always
RestartSec=5s
ExecStartPre=/bin/sleep 1s
ExecStart={{.BinPath}} -d {{.ConfigDir}}
ExecReload=/bin/kill -HUP $MAINPID
{{- if .User}}
User={{.User}}
{{- end}}
{{- if .Group}}
Group={{.Group}}
{{- end}}

[Install]
WantedBy=multi-user.target
`

func (m serviceModel) installServiceCmd() tea.Cmd {
	return func() tea.Msg {
		cfg := m.cfg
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

		var tmplStr, destDir string
		if cfg.Service.UserService {
			tmplStr = userServiceTemplate
			home, _ := os.UserHomeDir()
			destDir = filepath.Join(home, ".config", "systemd", "user")
		} else {
			tmplStr = systemServiceTemplate
			destDir = "/etc/systemd/system"
		}

		if err := os.MkdirAll(destDir, 0755); err != nil {
			return svcCmdMsg{action: "install", err: err}
		}

		tmpl, err := template.New("svc").Parse(tmplStr)
		if err != nil {
			return svcCmdMsg{action: "install", err: err}
		}

		destPath := filepath.Join(destDir, "mihomo.service")
		f, err := os.Create(destPath)
		if err != nil {
			return svcCmdMsg{action: "install", err: err}
		}
		defer f.Close()

		if err := tmpl.Execute(f, data); err != nil {
			return svcCmdMsg{action: "install", err: err}
		}

		// daemon-reload
		var reloadArgs []string
		if cfg.Service.UserService {
			reloadArgs = []string{"--user", "daemon-reload"}
		} else {
			reloadArgs = []string{"daemon-reload"}
		}
		if out, err := exec.Command("systemctl", reloadArgs...).CombinedOutput(); err != nil {
			return svcCmdMsg{action: "install", err: fmt.Errorf("daemon-reload: %s", strings.TrimSpace(string(out)))}
		}

		return svcCmdMsg{action: "install service"}
	}
}

