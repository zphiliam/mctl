package download

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// File downloads url to destPath, showing a progress bar.
// If url ends with .gz and destPath does not, it auto-decompresses.
func File(url, destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return fmt.Errorf("create dir: %w", err)
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url) //nolint:noctx
	if err != nil {
		return fmt.Errorf("http get: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, url)
	}

	tmp := destPath + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("create tmp file: %w", err)
	}
	defer func() {
		f.Close()
		os.Remove(tmp)
	}()

	var reader io.Reader = resp.Body
	total := resp.ContentLength

	// Auto-decompress gzip responses when destPath doesn't end with .gz
	isGzip := strings.HasSuffix(url, ".gz") && !strings.HasSuffix(destPath, ".gz")
	if isGzip {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return fmt.Errorf("gzip reader: %w", err)
		}
		defer gz.Close()
		reader = gz
		total = -1 // unknown after decompression
	}

	pr := &progressReader{r: reader, total: total, label: filepath.Base(destPath)}
	if _, err = io.Copy(f, pr); err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	fmt.Println() // newline after progress

	if err := f.Close(); err != nil {
		return fmt.Errorf("close tmp file: %w", err)
	}

	return os.Rename(tmp, destPath)
}

type progressReader struct {
	r       io.Reader
	total   int64
	written int64
	label   string
	last    time.Time
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	p.written += int64(n)

	now := time.Now()
	if now.Sub(p.last) >= 200*time.Millisecond || err == io.EOF {
		p.last = now
		p.print()
	}
	return n, err
}

func (p *progressReader) print() {
	if p.total > 0 {
		pct := float64(p.written) / float64(p.total) * 100
		fmt.Printf("\r  %-30s %s / %s (%.0f%%)",
			p.label,
			humanBytes(p.written),
			humanBytes(p.total),
			pct,
		)
	} else {
		fmt.Printf("\r  %-30s %s", p.label, humanBytes(p.written))
	}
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
