package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
	"mctl/internal/config"
	"mctl/internal/format"
)

type drResult struct {
	ok   bool
	warn bool
	msg  string
	hint string
}

func drPass(msg string) drResult       { return drResult{ok: true, msg: msg} }
func drWarn(msg, hint string) drResult { return drResult{ok: true, warn: true, msg: msg, hint: hint} }
func drFail(msg, hint string) drResult { return drResult{msg: msg, hint: hint} }

func printDr(r drResult, errs, warns *int) {
	switch {
	case !r.ok:
		fmt.Printf("  ✗  %s\n", r.msg)
		if r.hint != "" {
			fmt.Printf("       → %s\n", r.hint)
		}
		*errs++
	case r.warn:
		fmt.Printf("  ⚠  %s\n", r.msg)
		if r.hint != "" {
			fmt.Printf("       → %s\n", r.hint)
		}
		*warns++
	default:
		fmt.Printf("  ✓  %s\n", r.msg)
	}
}

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check mihomo setup: binary, config, geodata, and service",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return fmt.Errorf("load config: %w", err)
		}

		var errs, warns int
		pr := func(r drResult) { printDr(r, &errs, &warns) }

		// ── Binary ────────────────────────────────────────────────
		fmt.Println("\nBinary")
		binExists := false
		if info, err := os.Stat(cfg.MihomoPath); err != nil {
			pr(drFail(cfg.MihomoPath+" not found", "mctl install"))
		} else {
			binExists = true
			ver := ""
			if out, err := exec.Command(cfg.MihomoPath, "-v").Output(); err == nil {
				ver = "  " + strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
			}
			pr(drPass(cfg.MihomoPath + ver))
			if info.Mode()&0111 == 0 {
				pr(drFail("not executable", "chmod +x "+cfg.MihomoPath))
			} else {
				pr(drPass("executable"))
			}
		}

		// Net capabilities only matter for user service using TUN/tproxy
		userMode := detectServiceMode(cfg)
		if binExists && userMode {
			if needsNetCaps(cfg) {
				pr(drCheckCaps(cfg.MihomoPath))
			} else {
				pr(drPass("net capabilities not required (no TUN/tproxy in config)"))
			}
		}

		// ── Config ───────────────────────────────────────────────
		fmt.Println("\nConfig")
		if !fileExists(cfg.ConfigDir) {
			pr(drFail("config dir missing: "+cfg.ConfigDir, "mkdir -p "+cfg.ConfigDir))
		} else {
			pr(drPass("config dir: " + cfg.ConfigDir))
		}
		pr(drCheckActiveConfig(cfg))

		// ── Subscriptions ────────────────────────────────────────
		fmt.Println("\nSubscriptions")
		if len(cfg.Subscriptions) == 0 {
			pr(drWarn("no subscriptions configured", "mctl sub add <name> <url>"))
		} else {
			pr(drPass(fmt.Sprintf("%d subscription(s) configured", len(cfg.Subscriptions))))
			for _, s := range cfg.Subscriptions {
				p := filepath.Join(cfg.ConfigDir, s.Output)
				info, err := os.Stat(p)
				if err != nil {
					pr(drWarn(fmt.Sprintf("%-20s not downloaded", s.Name), "mctl sub update "+s.Name))
				} else {
					pr(drPass(fmt.Sprintf("%-20s %s,  %s", s.Name, format.Bytes(info.Size()), drAge(info.ModTime()))))
				}
			}
		}

		// ── Geodata ───────────────────────────────────────────────
		fmt.Println("\nGeodata")
		for _, f := range cfg.GeoData.Files {
			p := filepath.Join(cfg.GeoData.Dir, f.Name)
			info, err := os.Stat(p)
			if err != nil {
				pr(drWarn(fmt.Sprintf("%-15s missing", f.Name), "mctl geo update"))
			} else {
				pr(drPass(fmt.Sprintf("%-15s %s", f.Name, format.Bytes(info.Size()))))
			}
		}

		// ── Service ───────────────────────────────────────────────
		mode := "system"
		if userMode {
			mode = "user"
		}
		fmt.Printf("\nService  (%s)\n", mode)

		pr(drCheckServiceFile(userMode))

		if _, err := exec.LookPath("systemctl"); err != nil {
			pr(drFail("systemctl not in PATH — cannot query service state", ""))
		} else {
			activeOut, _ := exec.Command("systemctl", svcArgs(userMode, "is-active", "mihomo")...).Output()
			activeStatus := strings.TrimSpace(string(activeOut))
			switch activeStatus {
			case "active":
				pr(drPass("active"))
			case "":
				pr(drFail("systemctl produced no status (unit may not exist)", "mctl service install"))
			default:
				pr(drWarn("not running ("+activeStatus+")", "mctl start"))
			}

			enabledOut, enabledErr := exec.Command("systemctl", svcArgs(userMode, "is-enabled", "mihomo")...).Output()
			enabledStatus := strings.TrimSpace(string(enabledOut))
			switch {
			case enabledStatus == "enabled":
				pr(drPass("enabled"))
			case enabledStatus == "":
				if enabledErr != nil {
					pr(drFail("is-enabled failed: "+enabledErr.Error(), "mctl service install"))
				} else {
					pr(drWarn("enabled status unknown", ""))
				}
			default:
				pr(drWarn("not enabled — won't auto-start on boot",
					"systemctl "+strings.Join(svcArgs(userMode, "enable", "mihomo"), " ")))
			}
		}

		if userMode {
			pr(drCheckLinger())
		}

		// ── Controller ────────────────────────────────────────────
		if cfg.Controller.Listen != "" {
			fmt.Println("\nController")
			pr(drCheckController(cfg))
		}

		// ── Summary ───────────────────────────────────────────────
		fmt.Println()
		switch {
		case errs == 0 && warns == 0:
			fmt.Println("Everything looks good ✓")
		case errs == 0:
			fmt.Printf("All checks passed, %d warning(s)\n", warns)
		default:
			fmt.Printf("%d error(s), %d warning(s)\n", errs, warns)
		}

		if errs > 0 {
			return fmt.Errorf("%d check(s) failed", errs)
		}
		return nil
	},
}

// needsNetCaps reads the active mihomo config and returns true if TUN or
// transparent proxy mode is enabled (both require net capabilities).
// Returns true on any read/parse error to be conservative.
func needsNetCaps(cfg *config.Config) bool {
	symlinkPath := filepath.Join(cfg.ConfigDir, config.ActiveConfigName)
	target, err := os.Readlink(symlinkPath)
	if err != nil {
		return true
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(cfg.ConfigDir, target)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return true
	}
	var mc struct {
		TUN struct {
			Enable bool `yaml:"enable"`
		} `yaml:"tun"`
		TProxyPort int `yaml:"tproxy-port"`
		RedirPort  int `yaml:"redir-port"`
	}
	if err := yaml.Unmarshal(data, &mc); err != nil {
		return true
	}
	return mc.TUN.Enable || mc.TProxyPort > 0 || mc.RedirPort > 0
}

func drCheckCaps(binPath string) drResult {
	if _, err := exec.LookPath("getcap"); err != nil {
		return drPass("capabilities check skipped (getcap not available)")
	}
	out, _ := exec.Command("getcap", binPath).Output()
	if strings.Contains(string(out), "cap_net_admin") {
		return drPass("net capabilities set")
	}
	return drFail(
		"net capabilities not set (required for user service)",
		fmt.Sprintf("sudo setcap cap_net_admin,cap_net_raw,cap_net_bind_service+eip %s", binPath),
	)
}

func drCheckActiveConfig(cfg *config.Config) drResult {
	symlinkPath := filepath.Join(cfg.ConfigDir, config.ActiveConfigName)
	target, err := os.Readlink(symlinkPath)
	if err != nil {
		if !fileExists(symlinkPath) {
			return drFail("no active config (config.yaml missing)", "mctl sub use <name>")
		}
		return drPass("config.yaml present (not a symlink)")
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(cfg.ConfigDir, target)
	}
	if !fileExists(target) {
		return drFail(
			fmt.Sprintf("config.yaml → %s (target file missing)", filepath.Base(target)),
			"mctl sub update",
		)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return drFail("cannot read active config", "")
	}
	var m map[string]interface{}
	if err := yaml.Unmarshal(data, &m); err != nil {
		return drFail("config YAML invalid: "+err.Error(), "mctl sub update")
	}
	return drPass(fmt.Sprintf("config.yaml → %s  (valid YAML)", filepath.Base(target)))
}

func drCheckServiceFile(userMode bool) drResult {
	var path string
	if userMode {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, ".config", "systemd", "user", "mihomo.service")
	} else {
		path = "/etc/systemd/system/mihomo.service"
	}
	if !fileExists(path) {
		return drFail("service file not installed", "mctl service install")
	}
	return drPass("service file: " + path)
}

func drCheckLinger() drResult {
	u, err := user.Current()
	if err != nil {
		return drWarn("cannot check linger status", "")
	}
	if fileExists(filepath.Join("/var/lib/systemd/linger", u.Username)) {
		return drPass("linger enabled (auto-start at boot)")
	}
	return drWarn(
		"linger not enabled — service won't start at boot without login",
		"loginctl enable-linger "+u.Username,
	)
}

func drCheckController(cfg *config.Config) drResult {
	// Probe via loopback when mihomo binds to a wildcard address: external
	// reachability is a separate concern and the doctor only verifies the
	// local API is up.
	host := cfg.Controller.Listen
	if strings.HasPrefix(host, "0.0.0.0:") {
		host = "127.0.0.1:" + host[8:]
	} else if strings.HasPrefix(host, "[::]:") {
		host = "127.0.0.1:" + host[5:]
	}
	apiURL := "http://" + host + "/version"
	req, _ := http.NewRequest("GET", apiURL, nil)
	if cfg.Controller.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.Controller.Secret)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return drWarn("controller not reachable ("+cfg.Controller.Listen+")", "mctl start")
	}
	defer resp.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	json.NewDecoder(resp.Body).Decode(&v)
	msg := "controller reachable at http://" + host
	if v.Version != "" {
		msg += "  (mihomo " + v.Version + ")"
	}
	return drPass(msg)
}

func drAge(t time.Time) string {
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

func init() {
	rootCmd.AddCommand(doctorCmd)
}
