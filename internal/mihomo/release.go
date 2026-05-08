package mihomo

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"
)

const repo = "MetaCubeX/mihomo"

type Release struct {
	TagName string  `json:"tag_name"`
	Assets  []Asset `json:"assets"`
}

type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// FetchRelease fetches release metadata from GitHub. Pass "" or "latest" for the latest release.
func FetchRelease(version string) (*Release, error) {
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

	var rel Release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("decode release: %w", err)
	}
	return &rel, nil
}

// FindAsset selects the binary asset matching the current OS/arch.
func FindAsset(assets []Asset) (*Asset, error) {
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

// ExtractBinary reads the binary from a .gz or .tar.gz archive, or returns raw bytes.
func ExtractBinary(path, assetName string) ([]byte, error) {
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

// Download downloads url to dest without printing progress.
func Download(url, dest string) error {
	return DownloadWithProgress(url, dest, nil)
}

// DownloadWithProgress downloads url to dest, calling onProgress (if non-nil)
// with cumulative bytes written and the total content length (-1 if unknown).
// onProgress is called at most every 100ms and once on completion.
func DownloadWithProgress(url, dest string, onProgress func(written, total int64)) error {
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

	var src io.Reader = resp.Body
	if onProgress != nil {
		src = &progressReader{r: resp.Body, total: resp.ContentLength, cb: onProgress}
	}
	_, err = io.Copy(f, src)
	return err
}

type progressReader struct {
	r       io.Reader
	total   int64
	written int64
	last    time.Time
	cb      func(written, total int64)
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	p.written += int64(n)
	now := time.Now()
	if err == io.EOF || now.Sub(p.last) >= 100*time.Millisecond {
		p.last = now
		p.cb(p.written, p.total)
	}
	return n, err
}

// DetectCountry queries geolocation APIs concurrently (bypassing the local proxy) and
// returns the first valid ISO country code received. Returns "" if all services fail.
func DetectCountry() string {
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

// ApplyProxy prepends proxy to a GitHub download URL. proxy should end with "/".
func ApplyProxy(downloadURL, proxy string) string {
	if proxy == "" {
		return downloadURL
	}
	if !strings.HasSuffix(proxy, "/") {
		proxy += "/"
	}
	return proxy + downloadURL
}
