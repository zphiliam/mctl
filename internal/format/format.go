package format

import "fmt"

// Bytes formats b as a human-readable byte size using IEC units (KiB rounded
// to KB style, e.g. "1.2 MB"). Sub-1024 values are returned as "%d B".
func Bytes(b int64) string {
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
