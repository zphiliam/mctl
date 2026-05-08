package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"mctl/internal/config"
	"mctl/internal/format"
)

var checkCmd = &cobra.Command{
	Use:   "check",
	Short: "Check mihomo installation and configuration status",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		fmt.Println("=== mihomo Status ===")
		fmt.Println()

		// 1. Check binary
		checkBinary(cfg)
		fmt.Println()

		// 2. Check config dir
		checkConfigDir(cfg)
		fmt.Println()

		// 3. Check geodata
		checkGeodata(cfg)
		fmt.Println()

		// 4. Check service (Linux only)
		if runtime.GOOS == "linux" {
			checkService(cfg)
			fmt.Println()
		}

		// 5. Subscriptions
		checkSubscriptions(cfg)

		return nil
	},
}

func checkBinary(cfg *config.Config) {
	fmt.Println("[Binary]")

	// Check configured path
	found := false
	paths := []string{cfg.MihomoPath}

	// Also check PATH
	if p, err := exec.LookPath("mihomo"); err == nil {
		paths = append(paths, p)
	}

	seen := map[string]bool{}
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true

		info, err := os.Stat(p)
		if err != nil {
			fmt.Printf("  %-30s [NOT FOUND]\n", p)
			continue
		}
		found = true

		// Try to get version
		ver := getBinaryVersion(p)
		fmt.Printf("  %-30s %s  (%s)\n", p, ver, info.Mode())
	}

	if !found {
		fmt.Println()
		fmt.Println("  mihomo not found. Run: mctl install")
	}
}

func getBinaryVersion(path string) string {
	out, err := exec.Command(path, "-v").Output()
	if err != nil {
		out, err = exec.Command(path, "--version").Output()
	}
	if err != nil {
		return "(version unknown)"
	}
	line := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
	return line
}

func checkConfigDir(cfg *config.Config) {
	fmt.Printf("[Config Dir] %s\n", cfg.ConfigDir)
	entries, err := os.ReadDir(cfg.ConfigDir)
	if err != nil {
		fmt.Printf("  %v\n", err)
		return
	}
	if len(entries) == 0 {
		fmt.Println("  (empty)")
		return
	}
	for _, e := range entries {
		info, _ := e.Info()
		size := ""
		if info != nil && !e.IsDir() {
			size = fmt.Sprintf("  %s", format.Bytes(info.Size()))
		}
		fmt.Printf("  %s%s\n", e.Name(), size)
	}
}

func checkGeodata(cfg *config.Config) {
	fmt.Printf("[Geodata] dir: %s\n", cfg.GeoData.Dir)
	for _, f := range cfg.GeoData.Files {
		path := filepath.Join(cfg.GeoData.Dir, f.Name)
		info, err := os.Stat(path)
		if err != nil {
			fmt.Printf("  %-20s [MISSING]\n", f.Name)
		} else {
			fmt.Printf("  %-20s %s  (modified: %s)\n",
				f.Name, format.Bytes(info.Size()),
				info.ModTime().Format("2006-01-02 15:04"))
		}
	}
}

func checkService(cfg *config.Config) {
	fmt.Println("[Service]")

	var servicePath string
	var svcArgs []string
	if cfg.Service.UserService {
		home, _ := os.UserHomeDir()
		servicePath = filepath.Join(home, ".config", "systemd", "user", "mihomo.service")
		svcArgs = []string{"--user"}
	} else {
		servicePath = "/etc/systemd/system/mihomo.service"
	}

	if _, err := os.Stat(servicePath); err != nil {
		fmt.Printf("  %s  [NOT INSTALLED]\n", servicePath)
		fmt.Println("  Run: mctl service install")
		return
	}
	fmt.Printf("  %s  [installed]\n", servicePath)

	out, _ := exec.Command("systemctl", append(svcArgs, "is-active", "mihomo")...).Output()
	fmt.Printf("  status:  %s\n", strings.TrimSpace(string(out)))

	out2, _ := exec.Command("systemctl", append(svcArgs, "is-enabled", "mihomo")...).Output()
	fmt.Printf("  enabled: %s\n", strings.TrimSpace(string(out2)))
}

func checkSubscriptions(cfg *config.Config) {
	fmt.Printf("[Subscriptions] (%d)\n", len(cfg.Subscriptions))
	if len(cfg.Subscriptions) == 0 {
		fmt.Println("  None. Add with: mctl sub add <name> <url>")
		return
	}
	for _, s := range cfg.Subscriptions {
		dest := filepath.Join(cfg.ConfigDir, s.Output)
		info, err := os.Stat(dest)
		if err != nil {
			fmt.Printf("  %-15s -> %-25s [NOT DOWNLOADED]\n", s.Name, s.Output)
		} else {
			fmt.Printf("  %-15s -> %-25s (%.1f KB, %s)\n",
				s.Name, s.Output,
				float64(info.Size())/1024,
				info.ModTime().Format("2006-01-02 15:04"))
		}
	}
}
