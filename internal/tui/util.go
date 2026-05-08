package tui

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// restartActiveMihomo restarts mihomo in whichever mode (user or system) is
// currently active. Returns (restarted, err): restarted=false means no active
// instance was found, in which case err is nil and the caller should skip.
func restartActiveMihomo() (bool, error) {
	if exec.Command("systemctl", "--user", "is-active", "mihomo").Run() == nil {
		out, err := exec.Command("systemctl", "--user", "restart", "mihomo").CombinedOutput()
		if err != nil {
			return true, fmt.Errorf("%s", strings.TrimSpace(string(out)))
		}
		return true, nil
	}
	if exec.Command("systemctl", "is-active", "mihomo").Run() == nil {
		out, err := exec.Command("systemctl", "restart", "mihomo").CombinedOutput()
		if err != nil {
			return true, fmt.Errorf("%s", strings.TrimSpace(string(out)))
		}
		return true, nil
	}
	return false, nil
}

type clearFlashMsg struct{}

// quietDownload downloads url to dest without printing progress.
// Auto-decompresses .gz URLs if dest doesn't end with .gz.
func quietDownload(url, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url) //nolint:noctx
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, resp.Status)
	}

	tmp := dest + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)

	var reader io.Reader = resp.Body
	if strings.HasSuffix(url, ".gz") && !strings.HasSuffix(dest, ".gz") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			f.Close()
			return err
		}
		defer gz.Close()
		reader = gz
	}

	if _, err = io.Copy(f, reader); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	return os.Rename(tmp, dest)
}

func timeAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}


