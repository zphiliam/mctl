package cmd

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"mctl/internal/config"
)

const mihomoRepo = "MetaCubeX/mihomo"

type ghRelease struct {
	TagName string    `json:"tag_name"`
	Assets  []ghAsset `json:"assets"`
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// detectCountry queries ip-api.com and returns the ISO country code (e.g. "CN").
// geoProviders is the list of IP geolocation services tried concurrently.
// Each returns an ISO country code. Services accessible in China are listed first.
var geoProviders = []struct {
	url   string
	parse func([]byte) string
}{
	{
		// ip.sb — Chinese service, accessible in CN and globally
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
		// ip-api.com — fast globally, but blocked in CN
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

// detectCountry queries multiple geolocation APIs concurrently (bypassing any
// local proxy) and returns the first valid ISO country code received.
// Returns "" if all services fail within the timeout.
func detectCountry() string {
	// Direct transport — bypasses HTTP_PROXY/HTTPS_PROXY so we get the machine's
	// real location, not the proxy node's location.
	direct := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
		},
	}

	type result struct{ country string }
	ch := make(chan result, len(geoProviders))

	for _, p := range geoProviders {
		p := p
		go func() {
			resp, err := direct.Get(p.url)
			if err != nil {
				ch <- result{}
				return
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				ch <- result{}
				return
			}
			ch <- result{country: p.parse(body)}
		}()
	}

	for range geoProviders {
		if r := <-ch; r.country != "" {
			return r.country
		}
	}
	return ""
}

// applyProxy prepends the proxy base URL to a GitHub download URL if proxy is set.
// proxy should end with "/", e.g. "https://ghfast.top/"
func applyProxy(downloadURL, proxy string) string {
	if proxy == "" {
		return downloadURL
	}
	// Ensure proxy ends with /
	if !strings.HasSuffix(proxy, "/") {
		proxy += "/"
	}
	return proxy + downloadURL
}

var installCmd = &cobra.Command{
	Use:   "install",
	Short: "Install mihomo binary",
	Long: `Download and install the latest (or specified) mihomo binary.
Detects current OS/arch automatically.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		version, _ := cmd.Flags().GetString("version")
		dest, _ := cmd.Flags().GetString("path")

		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if dest == "" {
			dest = cfg.MihomoPath
		}

		// Determine whether to use a GitHub proxy
		proxy := cfg.GithubProxy
		forceProxy, _ := cmd.Flags().GetBool("proxy")
		noproxy, _ := cmd.Flags().GetBool("no-proxy")
		switch {
		case noproxy:
			proxy = ""
			fmt.Println("Proxy: disabled (--no-proxy)")
		case forceProxy:
			fmt.Printf("Proxy: %s (--proxy)\n", proxy)
		case proxy != "":
			fmt.Print("Detecting location... ")
			country := detectCountry()
			switch country {
			case "CN":
				fmt.Printf("CN, using proxy: %s\n", proxy)
			case "":
				fmt.Printf("detection failed, assuming CN, using proxy: %s\n", proxy)
			default:
				fmt.Printf("%s, direct download\n", country)
				proxy = ""
			}
		}
		fmt.Println()

		// Fetch release info
		release, err := fetchRelease(version)
		if err != nil {
			return err
		}

		fmt.Printf("Installing mihomo %s\n", release.TagName)

		// Find matching asset
		asset, err := findAsset(release.Assets)
		if err != nil {
			return err
		}

		fmt.Printf("Asset: %s\n", asset.Name)
		fmt.Printf("Dest:  %s\n\n", dest)

		// Download to temp file
		tmpDir := os.TempDir()
		tmpFile := filepath.Join(tmpDir, asset.Name)
		defer os.Remove(tmpFile)

		downloadURL := applyProxy(asset.BrowserDownloadURL, proxy)
		fmt.Printf("Downloading...\n")
		if err := downloadBinary(downloadURL, tmpFile); err != nil {
			return fmt.Errorf("download: %w", err)
		}
		fmt.Println()

		// Install
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return fmt.Errorf("create dir: %w", err)
		}

		binData, err := extractBinary(tmpFile, asset.Name)
		if err != nil {
			return fmt.Errorf("extract: %w", err)
		}

		if err := os.WriteFile(dest, binData, 0755); err != nil {
			return fmt.Errorf("install binary (need root?): %w", err)
		}

		fmt.Printf("mihomo %s installed to %s\n", release.TagName, dest)

		// Persist path in config
		cfg.MihomoPath = dest
		_ = cfg.Save()

		return nil
	},
}

func fetchRelease(version string) (*ghRelease, error) {
	var url string
	if version == "" || version == "latest" {
		url = fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", mihomoRepo)
	} else {
		url = fmt.Sprintf("https://api.github.com/repos/%s/releases/tags/%s", mihomoRepo, version)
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
		return nil, fmt.Errorf("github API returned HTTP %d", resp.StatusCode)
	}

	var release ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, fmt.Errorf("decode release: %w", err)
	}
	return &release, nil
}

func findAsset(assets []ghAsset) (*ghAsset, error) {
	goos := runtime.GOOS
	goarch := runtime.GOARCH

	// Map Go arch to mihomo naming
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

	// Try to find non-compatible build first, then compatible
	for _, suffix := range []string{"", "-compatible"} {
		for _, arch := range archNames {
			for _, a := range assets {
				name := strings.ToLower(a.Name)
				// skip checksum files
				if strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, ".sha256") {
					continue
				}
				if strings.Contains(name, goos) && strings.Contains(name, arch) &&
					!strings.Contains(name, "compatible") == (suffix == "") {
					return &a, nil
				}
			}
		}
	}

	// Print available assets for debugging
	fmt.Fprintf(os.Stderr, "Available assets for %s/%s:\n", goos, goarch)
	for _, a := range assets {
		if !strings.HasSuffix(a.Name, ".txt") && !strings.HasSuffix(a.Name, ".sha256") {
			fmt.Fprintf(os.Stderr, "  %s\n", a.Name)
		}
	}
	return nil, fmt.Errorf("no asset found for %s/%s", goos, goarch)
}

func downloadBinary(url, dest string) error {
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(url)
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

	total := resp.ContentLength
	written := int64(0)
	buf := make([]byte, 32*1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			written += int64(n)
			if total > 0 {
				fmt.Printf("\r  %s / %s (%.0f%%)",
					humanBytes(written), humanBytes(total),
					float64(written)/float64(total)*100)
			} else {
				fmt.Printf("\r  %s", humanBytes(written))
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func humanBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

// extractBinary reads the binary from a .gz or .tar.gz file, or returns raw bytes.
func extractBinary(path, assetName string) ([]byte, error) {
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
			// Find the binary (not a directory, not a .txt)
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

	// Plain binary
	return io.ReadAll(f)
}

func init() {
	installCmd.Flags().StringP("version", "v", "latest", "mihomo version to install (e.g. v1.18.0)")
	installCmd.Flags().StringP("path", "p", "", "install path (default from config)")
	installCmd.Flags().Bool("proxy", false, "force use github_proxy even outside China")
	installCmd.Flags().Bool("no-proxy", false, "disable github_proxy, download directly")
}
