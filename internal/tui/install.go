package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"mctl/internal/config"
	"mctl/internal/format"
	"mctl/internal/mihomo"
)

type installVersionMsg struct {
	current string
	latest  string
	asset   *mihomo.Asset
	proxy   string
	err     error
}

type installDoneMsg struct {
	version string
	err     error
}

type installProgressTick struct{}

type installModel struct {
	cfg        *config.Config
	currentVer string
	latestVer  string
	asset      *mihomo.Asset
	proxy      string
	checking   bool
	installing bool
	dlWritten  *atomic.Int64
	dlTotal    *atomic.Int64
	flash      string
	flashErr   bool
	spin       spinner.Model
	w, h       int
}

func newInstallModel(cfg *config.Config) installModel {
	s := spinner.New()
	s.Spinner = spinner.MiniDot
	s.Style = styleBlue

	return installModel{
		cfg:       cfg,
		checking:  true,
		spin:      s,
		dlWritten: &atomic.Int64{},
		dlTotal:   &atomic.Int64{},
	}
}

func (m installModel) Init() tea.Cmd {
	return tea.Batch(m.spin.Tick, checkVersionCmd(m.cfg))
}

func (m installModel) Update(msg tea.Msg) (pageModel, tea.Cmd) {
	switch msg := msg.(type) {
	case installVersionMsg:
		m.checking = false
		if msg.err != nil {
			m.flash = "Version check failed: " + msg.err.Error()
			m.flashErr = true
			return m, clearFlashCmdTyped()
		}
		m.currentVer = msg.current
		m.latestVer = msg.latest
		m.asset = msg.asset
		m.proxy = msg.proxy
		return m, nil

	case installDoneMsg:
		m.installing = false
		if msg.err != nil {
			m.flash = "Install failed: " + msg.err.Error()
			m.flashErr = true
			return m, clearFlashCmdTyped()
		}
		m.flash = fmt.Sprintf("✓ Installed %s", msg.version)
		m.flashErr = false
		m.currentVer = msg.version
		return m, tea.Batch(
			clearFlashCmdTyped(),
			emitMsg(binaryUpdatedMsg{version: msg.version}),
			emitMsg(svcChangedMsg{}),
		)

	case installProgressTick:
		if m.installing {
			return m, progressTickCmd()
		}
		return m, nil

	case clearFlashMsg:
		m.flash = ""
		return m, nil

	case spinner.TickMsg:
		if m.checking || m.installing {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}

	case tea.KeyMsg:
		switch msg.String() {
		case "r", "c":
			m.checking = true
			m.flash = ""
			return m, tea.Batch(m.spin.Tick, checkVersionCmd(m.cfg))
		case "enter":
			if !m.checking && !m.installing && m.asset != nil {
				m.installing = true
				m.dlWritten.Store(0)
				m.dlTotal.Store(0)
				return m, tea.Batch(
					m.spin.Tick,
					progressTickCmd(),
					doInstallCmd(m.cfg, m.asset, m.latestVer, m.proxy, m.dlWritten, m.dlTotal),
				)
			}
		}
	}
	return m, nil
}

func progressTickCmd() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg {
		return installProgressTick{}
	})
}

func (m installModel) View(w, h int) string {
	m.w, m.h = w, h
	var sb strings.Builder

	sb.WriteString(styleSection.Render("Mihomo Binary") + "\n")
	sb.WriteString(hline(min(w, 60)) + "\n\n")

	if m.checking {
		sb.WriteString(fmt.Sprintf("  %s  Checking versions...\n", m.spin.View()))
		return sb.String()
	}

	curVer := m.currentVer
	if curVer == "" {
		curVer = styleRed.Render("not installed")
	} else {
		curVer = styleGreen.Render(curVer)
	}
	sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Installed"), curVer))
	sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Path"), styleDimStyle.Render(m.cfg.MihomoPath)))

	latVer := m.latestVer
	if latVer == "" {
		latVer = styleRed.Render("unknown")
	} else if latVer == m.currentVer {
		latVer = styleGreen.Render(latVer) + "  " + styleMuted.Render("(up to date)")
	} else {
		latVer = styleYellow.Render(latVer) + "  " + styleGreen.Render("← update available")
	}
	sb.WriteString(fmt.Sprintf("  %-14s %s\n\n", styleMuted.Render("Latest"), latVer))

	if m.asset != nil {
		sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Asset"), styleDimStyle.Render(m.asset.Name)))
	}
	if m.proxy != "" {
		sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Proxy"), styleDimStyle.Render(m.proxy)))
	}

	sb.WriteString("\n")
	if m.installing {
		written := m.dlWritten.Load()
		total := m.dlTotal.Load()
		var prog string
		switch {
		case total > 0 && written >= total:
			prog = "extracting & installing..."
		case total > 0:
			pct := float64(written) / float64(total) * 100
			prog = fmt.Sprintf("%s / %s (%.0f%%)", format.Bytes(written), format.Bytes(total), pct)
		case written > 0:
			prog = format.Bytes(written)
		default:
			prog = "starting..."
		}
		sb.WriteString(fmt.Sprintf("  %s  Installing %s  %s\n",
			m.spin.View(), m.latestVer, styleMuted.Render(prog)))
	} else if m.asset != nil {
		if m.latestVer != m.currentVer {
			sb.WriteString("  " + kh("enter", fmt.Sprintf("install %s", m.latestVer)) + "\n")
		} else {
			sb.WriteString("  " + kh("enter", fmt.Sprintf("reinstall %s", m.latestVer)) + "\n")
		}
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

func (m installModel) Help() string {
	return kh("enter", "install/update") + "  " + kh("c", "check latest")
}

func (m installModel) Editing() bool { return false }

func checkVersionCmd(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		var current string
		if out, err := exec.Command(cfg.MihomoPath, "-v").Output(); err == nil {
			line := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
			current = strings.TrimSpace(line)
		}

		rel, err := mihomo.FetchRelease("")
		if err != nil {
			return installVersionMsg{current: current, err: err}
		}

		asset, err := mihomo.FindAsset(rel.Assets)
		if err != nil {
			return installVersionMsg{current: current, latest: rel.TagName, err: err}
		}

		proxy := ""
		if cfg.GithubProxy != "" {
			country := mihomo.DetectCountry()
			if country == "CN" || country == "" {
				proxy = cfg.GithubProxy
			}
		}

		return installVersionMsg{
			current: current,
			latest:  rel.TagName,
			asset:   asset,
			proxy:   proxy,
		}
	}
}

func doInstallCmd(cfg *config.Config, asset *mihomo.Asset, version, proxy string, written, total *atomic.Int64) tea.Cmd {
	return func() tea.Msg {
		downloadURL := mihomo.ApplyProxy(asset.BrowserDownloadURL, proxy)

		tmpDir := os.TempDir()
		tmpFile := filepath.Join(tmpDir, asset.Name)
		defer os.Remove(tmpFile)

		err := mihomo.DownloadWithProgress(downloadURL, tmpFile, func(w, t int64) {
			written.Store(w)
			total.Store(t)
		})
		if err != nil {
			return installDoneMsg{version: version, err: fmt.Errorf("download: %w", err)}
		}

		binData, err := mihomo.ExtractBinary(tmpFile, asset.Name)
		if err != nil {
			return installDoneMsg{version: version, err: fmt.Errorf("extract: %w", err)}
		}

		dest := cfg.MihomoPath
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return installDoneMsg{version: version, err: err}
		}
		if err := os.WriteFile(dest, binData, 0755); err != nil {
			return installDoneMsg{version: version, err: fmt.Errorf("install (need root?): %w", err)}
		}

		cfg.MihomoPath = dest
		_ = cfg.Save()

		return installDoneMsg{version: version}
	}
}
