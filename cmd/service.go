package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/spf13/cobra"
	"mctl/internal/config"
)

type serviceData struct {
	BinPath   string
	ConfigDir string
	User      string
	Group     string
}

func buildServiceData(cmd *cobra.Command, cfg *config.Config) serviceData {
	binPath, _ := cmd.Flags().GetString("bin")
	if binPath == "" {
		binPath = cfg.MihomoPath
	}
	confDir, _ := cmd.Flags().GetString("config-dir")
	if confDir == "" {
		confDir = cfg.ConfigDir
	}
	user, _ := cmd.Flags().GetString("user")
	if user == "" {
		user = cfg.Service.User
	}
	group, _ := cmd.Flags().GetString("group")
	if group == "" {
		group = cfg.Service.Group
	}
	return serviceData{BinPath: binPath, ConfigDir: confDir, User: user, Group: group}
}

func isUserService(cmd *cobra.Command, cfg *config.Config) bool {
	system, _ := cmd.Flags().GetBool("system")
	if system {
		return false
	}
	userSvc, _ := cmd.Flags().GetBool("user-service")
	if userSvc {
		return true
	}
	return cfg.Service.UserService
}

func userServiceDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "systemd", "user"), nil
}

// requireRoot returns an error if the process is not running as root.
func requireRoot() error {
	if os.Getuid() != 0 {
		return fmt.Errorf("system service requires root — re-run with: sudo mctl %s", strings.Join(os.Args[1:], " "))
	}
	return nil
}

// detectServiceMode returns true for user service, false for system service.
// Priority: whichever is active → whichever file exists → config default.
// When both files exist but only one is active, the active one wins.
func detectServiceMode(cfg *config.Config) bool {
	// 1. Check which instance systemctl reports as active (exit 0 = active)
	if exec.Command("systemctl", "--user", "is-active", "mihomo").Run() == nil {
		return true
	}
	if exec.Command("systemctl", "is-active", "mihomo").Run() == nil {
		return false
	}
	// 2. Neither active — fall back to which service file exists
	home, _ := os.UserHomeDir()
	userFileExists := fileExists(filepath.Join(home, ".config", "systemd", "user", "mihomo.service"))
	systemFileExists := fileExists("/etc/systemd/system/mihomo.service")
	if userFileExists && !systemFileExists {
		return true
	}
	if systemFileExists && !userFileExists {
		return false
	}
	// 3. Both or neither exist — use config
	return cfg.Service.UserService
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// enableLinger enables systemd linger for the current user so the user service
// persists after logout. No sudo required.
func enableLinger() error {
	u, err := user.Current()
	if err != nil {
		return fmt.Errorf("get current user: %w", err)
	}
	out, err := exec.Command("loginctl", "enable-linger", u.Username).CombinedOutput()
	if err != nil {
		return fmt.Errorf("loginctl enable-linger: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// svcArgs prepends --user when in user mode.
func svcArgs(userMode bool, args ...string) []string {
	if userMode {
		return append([]string{"--user"}, args...)
	}
	return args
}

var serviceCmd = &cobra.Command{
	Use:   "service",
	Short: "Manage mihomo systemd service",
}

var serviceGenCmd = &cobra.Command{
	Use:   "gen",
	Short: "Generate systemd service file",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		data := buildServiceData(cmd, cfg)
		userSvc := isUserService(cmd, cfg)

		tmplStr := config.SystemServiceTemplate
		if userSvc {
			tmplStr = config.UserServiceTemplate
		}
		tmpl, err := template.New("service").Parse(tmplStr)
		if err != nil {
			return err
		}

		output, _ := cmd.Flags().GetString("output")
		if output == "" {
			fmt.Fprintf(os.Stderr, "# mode: %s\n", serviceMode(userSvc))
			return tmpl.Execute(os.Stdout, data)
		}

		f, err := os.Create(output)
		if err != nil {
			return fmt.Errorf("create output file: %w", err)
		}
		defer f.Close()

		if err := tmpl.Execute(f, data); err != nil {
			return err
		}
		fmt.Printf("Service file written to: %s  (%s)\n", output, serviceMode(userSvc))
		return nil
	},
}

var serviceInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install mihomo.service to the appropriate systemd directory",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		data := buildServiceData(cmd, cfg)
		userSvc := isUserService(cmd, cfg)

		if !userSvc {
			if err := requireRoot(); err != nil {
				return err
			}
		}

		var dest string
		if userSvc {
			dir, err := userServiceDir()
			if err != nil {
				return err
			}
			dest = filepath.Join(dir, "mihomo.service")
		} else {
			dest = "/etc/systemd/system/mihomo.service"
		}

		tmplStr := config.SystemServiceTemplate
		if userSvc {
			tmplStr = config.UserServiceTemplate
		}
		tmpl, err := template.New("service").Parse(tmplStr)
		if err != nil {
			return err
		}

		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return fmt.Errorf("create systemd dir: %w", err)
		}

		f, err := os.Create(dest)
		if err != nil {
			return fmt.Errorf("create service file (need root?): %w", err)
		}
		defer f.Close()

		if err := tmpl.Execute(f, data); err != nil {
			return err
		}

		fmt.Printf("Service file installed: %s\n", dest)

		// daemon-reload
		reloadArgs := svcArgs(userSvc, "daemon-reload")
		if out, err := exec.Command("systemctl", reloadArgs...).CombinedOutput(); err != nil {
			fmt.Printf("  ⚠  daemon-reload: %s\n", strings.TrimSpace(string(out)))
		} else {
			fmt.Println("  daemon-reload OK")
		}

		// enable
		enableArgs := svcArgs(userSvc, "enable", "mihomo")
		if out, err := exec.Command("systemctl", enableArgs...).CombinedOutput(); err != nil {
			fmt.Printf("  ⚠  enable: %s\n", strings.TrimSpace(string(out)))
		} else {
			fmt.Println("  enabled")
		}

		if userSvc {
			if err := enableLinger(); err != nil {
				fmt.Printf("  ⚠  linger: %v\n", err)
			} else {
				fmt.Println("  linger enabled (auto-start at boot)")
			}
			fmt.Println()
			fmt.Printf("Next step — grant capabilities to the binary:\n")
			fmt.Printf("  sudo setcap cap_net_admin,cap_net_raw,cap_net_bind_service+eip %s\n", data.BinPath)
		}
		return nil
	},
}

// runServiceAction runs `systemctl [--user] <action> mihomo`, escalating to
// root if the active mode is system. action is "start", "stop", "restart",
// "reload", etc.
func runServiceAction(cfg *config.Config, action string) error {
	userMode := detectServiceMode(cfg)
	if !userMode {
		if err := requireRoot(); err != nil {
			return err
		}
	}
	out, err := exec.Command("systemctl", svcArgs(userMode, action, "mihomo")...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s failed: %s", action, strings.TrimSpace(string(out)))
	}
	return nil
}

// isServiceActive reports whether mihomo (in either user or system mode) is
// currently active. Returns the mode that is active, or (false, false) if
// neither is.
func isServiceActive() (userMode bool, active bool) {
	if exec.Command("systemctl", "--user", "is-active", "mihomo").Run() == nil {
		return true, true
	}
	if exec.Command("systemctl", "is-active", "mihomo").Run() == nil {
		return false, true
	}
	return false, false
}

var startCmd = &cobra.Command{
	Use:   "start",
	Short: "Start the mihomo service",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if err := runServiceAction(cfg, "start"); err != nil {
			return err
		}
		fmt.Println("mihomo started")
		return nil
	},
}

var stopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Stop the mihomo service",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if err := runServiceAction(cfg, "stop"); err != nil {
			return err
		}
		fmt.Println("mihomo stopped")
		return nil
	},
}

var restartCmd = &cobra.Command{
	Use:   "restart",
	Short: "Restart the mihomo service",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if err := runServiceAction(cfg, "restart"); err != nil {
			return err
		}
		fmt.Println("mihomo restarted")
		return nil
	},
}

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show mihomo service status",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		userMode := detectServiceMode(cfg)
		mode := "system"
		if userMode {
			mode = "user"
		}

		activeOut, _ := exec.Command("systemctl", svcArgs(userMode, "is-active", "mihomo")...).Output()
		enabledOut, _ := exec.Command("systemctl", svcArgs(userMode, "is-enabled", "mihomo")...).Output()

		active := strings.TrimSpace(string(activeOut))
		enabled := strings.TrimSpace(string(enabledOut))
		if active == "" {
			active = "not installed"
		}
		if enabled == "" {
			enabled = "unknown"
		}

		fmt.Printf("Status:   %s  (%s service)\n", active, mode)
		fmt.Printf("Enabled:  %s\n", enabled)
		return nil
	},
}

func serviceMode(userSvc bool) string {
	if userSvc {
		return "user service"
	}
	return "system service"
}

func init() {
	for _, c := range []*cobra.Command{serviceGenCmd, serviceInstallCmd} {
		c.Flags().String("bin", "", "mihomo binary path (default from config)")
		c.Flags().String("config-dir", "", "mihomo config directory (default from config)")
		c.Flags().String("user", "", "service User= (system service only)")
		c.Flags().String("group", "", "service Group= (system service only)")
		c.Flags().Bool("user-service", false, "force user service mode")
		c.Flags().Bool("system", false, "force system service mode (needs root)")
		// alias --user-service as --user for convenience, but --user is taken by User=
		// so expose it as a bool flag named differently
	}
	serviceGenCmd.Flags().StringP("output", "o", "", "write to file instead of stdout")

	serviceCmd.AddCommand(serviceGenCmd, serviceInstallCmd)
	rootCmd.AddCommand(startCmd, stopCmd, restartCmd, statusCmd)
}
