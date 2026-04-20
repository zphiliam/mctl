package tui

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"mctl/internal/config"
)

type ghRelease struct {
	TagName string    `json:"tag_name"`
	Assets  []ghAsset `json:"assets"`
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type installVersionMsg struct {
	current string
	latest  string
	asset   *ghAsset
	proxy   string
	err     error
}

type installDoneMsg struct {
	version string
	err     error
}

type installModel struct {
	cfg        *config.Config
	currentVer string
	latestVer  string
	asset      *ghAsset
	proxy      string
	checking   bool
	installing bool
	flash      string
	flashErr   bool
	spin       spinner.Model
	w, h       int
}

func newInstallModel(cfg *config.Config) installModel {
	s := spinner.New()
	s.Spinner = spinner.MiniDot
	s.Style = styleBlue

	return installModel{cfg: cfg, checking: true, spin: s}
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
		} else {
			m.flash = fmt.Sprintf("✓ Installed %s", msg.version)
			m.flashErr = false
			m.currentVer = msg.version
		}
		return m, clearFlashCmdTyped()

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
				return m, tea.Batch(m.spin.Tick, doInstallCmd(m.cfg, m.asset, m.latestVer, m.proxy))
			}
		}
	}
	return m, nil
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

	// Current version
	curVer := m.currentVer
	if curVer == "" {
		curVer = styleRed.Render("not installed")
	} else {
		curVer = styleGreen.Render(curVer)
	}
	sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Installed"), curVer))
	sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Path"), styleDimStyle.Render(m.cfg.MihomoPath)))

	// Latest version
	latVer := m.latestVer
	if latVer == "" {
		latVer = styleRed.Render("unknown")
	} else if latVer == m.currentVer {
		latVer = styleGreen.Render(latVer) + "  " + styleMuted.Render("(up to date)")
	} else {
		latVer = styleYellow.Render(latVer) + "  " + styleGreen.Render("← update available")
	}
	sb.WriteString(fmt.Sprintf("  %-14s %s\n\n", styleMuted.Render("Latest"), latVer))

	// Install info
	if m.asset != nil {
		sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Asset"), styleDimStyle.Render(m.asset.Name)))
	}
	if m.proxy != "" {
		sb.WriteString(fmt.Sprintf("  %-14s %s\n", styleMuted.Render("Proxy"), styleDimStyle.Render(m.proxy)))
	}

	sb.WriteString("\n")
	if m.installing {
		sb.WriteString(fmt.Sprintf("  %s  Installing %s...\n", m.spin.View(), m.latestVer))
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

func (m installModel) Editing() bool   { return false }
func (m installModel) HasCursor() bool { return false }

// ── Tea commands ──────────────────────────────────────────────────

func checkVersionCmd(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		var current string
		if out, err := exec.Command(cfg.MihomoPath, "-v").Output(); err == nil {
			line := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
			current = strings.TrimSpace(line)
		}

		rel, err := fetchGHRelease("")
		if err != nil {
			return installVersionMsg{current: current, err: err}
		}

		asset, err := findGHAsset(rel.Assets)
		if err != nil {
			return installVersionMsg{current: current, latest: rel.TagName, err: err}
		}

		// Determine proxy
		proxy := ""
		if cfg.GithubProxy != "" {
			// Quick country check (bypass local proxy)
			country := detectCountryQuick()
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

func doInstallCmd(cfg *config.Config, asset *ghAsset, version, proxy string) tea.Cmd {
	return func() tea.Msg {
		downloadURL := asset.BrowserDownloadURL
		if proxy != "" {
			if !strings.HasSuffix(proxy, "/") {
				proxy += "/"
			}
			downloadURL = proxy + downloadURL
		}

		tmpDir := os.TempDir()
		tmpFile := filepath.Join(tmpDir, asset.Name)
		defer os.Remove(tmpFile)

		if err := downloadBinaryQuiet(downloadURL, tmpFile); err != nil {
			return installDoneMsg{version: version, err: fmt.Errorf("download: %w", err)}
		}

		binData, err := extractBinaryData(tmpFile, asset.Name)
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

func fetchGHRelease(version string) (*ghRelease, error) {
	const repo = "MetaCubeX/mihomo"
	var url string
	if version == "" || version == "latest" {
		url = fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	} else {
		url = fmt.Sprintf("https://api.github.com/repos/%s/releases/tags/%s", repo, version)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github api: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github API HTTP %d", resp.StatusCode)
	}

	var rel ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("decode release: %w", err)
	}
	return &rel, nil
}

func findGHAsset(assets []ghAsset) (*ghAsset, error) {
	goos := runtime.GOOS
	goarch := runtime.GOARCH

	archMap := map[string][]string{
		"amd64": {"amd64"},
		"arm64": {"arm64"},
		"arm":   {"armv7", "armv6"},
		"386":   {"386"},
	}
	archNames, ok := archMap[goarch]
	if !ok {
		return nil, fmt.Errorf("unsupported arch: %s", goarch)
	}

	for _, suffix := range []string{"", "-compatible"} {
		for _, arch := range archNames {
			for i := range assets {
				a := &assets[i]
				name := strings.ToLower(a.Name)
				if strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, ".sha256") {
					continue
				}
				if strings.Contains(name, goos) && strings.Contains(name, arch) &&
					!strings.Contains(name, "compatible") == (suffix == "") {
					return a, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("no asset found for %s/%s", goos, goarch)
}

func downloadBinaryQuiet(url, dest string) error {
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(url) //nolint:noctx
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = io.Copy(f, resp.Body)
	return err
}

func extractBinaryData(path, assetName string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	lower := strings.ToLower(assetName)

	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if hdr.Typeflag == tar.TypeReg && !strings.HasSuffix(hdr.Name, ".txt") {
				return io.ReadAll(tr)
			}
		}
		return nil, fmt.Errorf("binary not found in archive")
	}

	if strings.HasSuffix(lower, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		return io.ReadAll(gz)
	}

	return io.ReadAll(f)
}

func detectCountryQuick() string {
	type provider struct {
		url   string
		parse func([]byte) string
	}
	providers := []provider{
		{
			url: "https://api.ip.sb/geoip",
			parse: func(b []byte) string {
				var v struct {
					CountryCode string `json:"country_code"`
				}
				json.Unmarshal(b, &v)
				return v.CountryCode
			},
		},
		{
			url: "http://ip-api.com/json/?fields=countryCode",
			parse: func(b []byte) string {
				var v struct {
					CountryCode string `json:"countryCode"`
				}
				json.Unmarshal(b, &v)
				return v.CountryCode
			},
		},
	}

	direct := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}

	type result struct{ country string }
	ch := make(chan result, len(providers))

	for _, p := range providers {
		p := p
		go func() {
			resp, err := direct.Get(p.url)
			if err != nil {
				ch <- result{}
				return
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			ch <- result{country: p.parse(body)}
		}()
	}

	for range providers {
		if r := <-ch; r.country != "" {
			return r.country
		}
	}
	return ""
}

