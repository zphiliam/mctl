package cmd

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	osuser "os/user"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/spf13/cobra"
	"mctl/internal/config"
	"mctl/internal/systemd"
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

func resolveInstallMode(cmd *cobra.Command, cfg *config.Config) systemd.Mode {
	system, _ := cmd.Flags().GetBool("system")
	if system {
		return systemd.ModeSystem
	}
	userSvc, _ := cmd.Flags().GetBool("user-service")
	if userSvc {
		return systemd.ModeUser
	}
	if cfg.Service.UserService {
		return systemd.ModeUser
	}
	return systemd.ModeSystem
}

func configMode(cfg *config.Config) systemd.Mode {
	if cfg.Service.UserService {
		return systemd.ModeUser
	}
	return systemd.ModeSystem
}

// requireRoot returns an error if the process is not running as root.
func requireRoot() error {
	if os.Getuid() != 0 {
		return fmt.Errorf("system service requires root — re-run with: sudo mctl %s", strings.Join(os.Args[1:], " "))
	}
	return nil
}

// fileExists is shared with doctor.go (same package).
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// enableLinger enables systemd linger for the current user so the user service
// persists after logout. No sudo required.
func enableLinger() error {
	u, err := osuser.Current()
	if err != nil {
		return fmt.Errorf("get current user: %w", err)
	}
	out, err := exec.Command("loginctl", "enable-linger", u.Username).CombinedOutput()
	if err != nil {
		return fmt.Errorf("loginctl enable-linger: %s", strings.TrimSpace(string(out)))
	}
	return nil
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
		mode := resolveInstallMode(cmd, cfg)

		tmplStr := config.SystemServiceTemplate
		if mode.IsUser() {
			tmplStr = config.UserServiceTemplate
		}
		tmpl, err := template.New("service").Parse(tmplStr)
		if err != nil {
			return err
		}

		output, _ := cmd.Flags().GetString("output")
		if output == "" {
			fmt.Fprintf(os.Stderr, "# mode: %s service\n", mode)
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
		fmt.Printf("Service file written to: %s  (%s service)\n", output, mode)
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
		mode := resolveInstallMode(cmd, cfg)

		if !mode.IsUser() {
			if err := requireRoot(); err != nil {
				return err
			}
		}

		var dest string
		if mode.IsUser() {
			dest = systemd.UserUnitPath()
		} else {
			dest = systemd.SystemUnitPath
		}

		tmplStr := config.SystemServiceTemplate
		if mode.IsUser() {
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

		if err := systemd.DaemonReload(mode); err != nil {
			fmt.Printf("  ⚠  %v\n", err)
		} else {
			fmt.Println("  daemon-reload OK")
		}

		if err := systemd.Run(mode, "enable"); err != nil {
			fmt.Printf("  ⚠  enable: %v\n", err)
		} else {
			fmt.Println("  enabled")
		}

		if mode.IsUser() {
			if err := enableLinger(); err != nil {
				fmt.Printf("  ⚠  linger: %v\n", err)
			} else {
				fmt.Println("  linger enabled (auto-start at boot)")
			}
			fmt.Println()
			if err := maybeRunSetcap(data.BinPath); err != nil {
				fmt.Printf("  ⚠  setcap: %v\n", err)
				fmt.Printf("  Run manually: sudo setcap cap_net_admin,cap_net_raw,cap_net_bind_service+eip %s\n", data.BinPath)
			}
		}
		return nil
	},
}

// maybeRunSetcap offers to run `sudo setcap` on the mihomo binary, which is
// required for the user service to use raw sockets, TUN, etc. Skips silently
// when stdin is not a TTY (e.g. piped install scripts).
func maybeRunSetcap(binPath string) error {
	if _, err := os.Stat(binPath); err != nil {
		fmt.Printf("Skipping setcap: binary not found at %s\n", binPath)
		return nil
	}
	if !isStdinTTY() {
		fmt.Printf("Next step — grant capabilities to the binary:\n")
		fmt.Printf("  sudo setcap cap_net_admin,cap_net_raw,cap_net_bind_service+eip %s\n", binPath)
		return nil
	}

	fmt.Printf("Run `sudo setcap` on %s now? [Y/n] ", binPath)
	reader := bufio.NewReader(os.Stdin)
	line, _ := reader.ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans == "n" || ans == "no" {
		fmt.Printf("Skipped. Run when ready:\n  sudo setcap cap_net_admin,cap_net_raw,cap_net_bind_service+eip %s\n", binPath)
		return nil
	}

	cmd := exec.Command("sudo", "setcap", "cap_net_admin,cap_net_raw,cap_net_bind_service+eip", binPath)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	fmt.Println("  setcap applied")
	return nil
}

func isStdinTTY() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// runServiceAction runs `systemctl [--user] <action> mihomo`, escalating to
// root if the active mode is system. action is "start", "stop", "restart",
// "reload", etc.
func runServiceAction(cfg *config.Config, action string) error {
	mode := systemd.DetectMode(configMode(cfg))
	if !mode.IsUser() {
		if err := requireRoot(); err != nil {
			return err
		}
	}
	return systemd.Run(mode, action)
}

func newSvcActionCmd(use, short, action, doneMsg string) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if err := runServiceAction(cfg, action); err != nil {
				return err
			}
			fmt.Println(doneMsg)
			return nil
		},
	}
}

var (
	startCmd   = newSvcActionCmd("start", "Start the mihomo service", "start", "mihomo started")
	stopCmd    = newSvcActionCmd("stop", "Stop the mihomo service", "stop", "mihomo stopped")
	restartCmd = newSvcActionCmd("restart", "Restart the mihomo service", "restart", "mihomo restarted")
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show mihomo service status",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		mode := systemd.DetectMode(configMode(cfg))

		active, _ := systemd.ActiveStatus(mode)
		if active == "" {
			active = "not installed"
		}
		enabled, _ := systemd.EnabledStatus(mode)
		if enabled == "" {
			enabled = "unknown"
		}

		fmt.Printf("Status:   %s  (%s service)\n", active, mode)
		fmt.Printf("Enabled:  %s\n", enabled)
		return nil
	},
}

func init() {
	for _, c := range []*cobra.Command{serviceGenCmd, serviceInstallCmd} {
		c.Flags().String("bin", "", "mihomo binary path (default from config)")
		c.Flags().String("config-dir", "", "mihomo config directory (default from config)")
		c.Flags().String("user", "", "service User= (system service only)")
		c.Flags().String("group", "", "service Group= (system service only)")
		c.Flags().Bool("user-service", false, "force user service mode")
		c.Flags().Bool("system", false, "force system service mode (needs root)")
	}
	serviceGenCmd.Flags().StringP("output", "o", "", "write to file instead of stdout")

	// Lifecycle commands live under `service`; top-level shortcuts are added
	// as separate command instances so cobra can register them in two places.
	serviceCmd.AddCommand(
		serviceGenCmd, serviceInstallCmd,
		newSvcActionCmd("start", "Start the mihomo service", "start", "mihomo started"),
		newSvcActionCmd("stop", "Stop the mihomo service", "stop", "mihomo stopped"),
		newSvcActionCmd("restart", "Restart the mihomo service", "restart", "mihomo restarted"),
		&cobra.Command{
			Use:   "status",
			Short: "Show mihomo service status",
			RunE:  statusCmd.RunE,
		},
	)

	// Top-level shortcuts (kept for backwards compat / muscle memory).
	rootCmd.AddCommand(startCmd, stopCmd, restartCmd, statusCmd)
}
