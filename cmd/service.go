package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"text/template"

	"github.com/spf13/cobra"
	"mctl/internal/config"
)

// User service: capabilities are granted via `setcap` on the binary, not in the
// service file. Regular users cannot set AmbientCapabilities in a user service.
const userServiceTemplate = `[Unit]
Description=mihomo Daemon, Another Clash Kernel.
After=network.target NetworkManager.service systemd-networkd.service iwd.service

[Service]
Type=simple
LimitNPROC=500
LimitNOFILE=1000000
Restart=always
RestartSec=5s
ExecStart={{.BinPath}} -d {{.ConfigDir}}
ExecReload=/bin/kill -HUP $MAINPID

[Install]
WantedBy=default.target
`

const systemServiceTemplate = `[Unit]
Description=mihomo Daemon, Another Clash Kernel.
After=network.target NetworkManager.service systemd-networkd.service iwd.service

[Service]
Type=simple
LimitNPROC=500
LimitNOFILE=1000000
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_SYS_TIME CAP_SYS_PTRACE CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_SYS_TIME CAP_SYS_PTRACE CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE
Restart=always
RestartSec=5s
ExecStartPre=/bin/sleep 1s
ExecStart={{.BinPath}} -d {{.ConfigDir}}
ExecReload=/bin/kill -HUP $MAINPID
{{- if .User}}
User={{.User}}
{{- end}}
{{- if .Group}}
Group={{.Group}}
{{- end}}

[Install]
WantedBy=multi-user.target
`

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

		tmplStr := systemServiceTemplate
		if userSvc {
			tmplStr = userServiceTemplate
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

		tmplStr := systemServiceTemplate
		if userSvc {
			tmplStr = userServiceTemplate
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

		fmt.Printf("Service file installed: %s\n\n", dest)
		fmt.Println("Next steps:")
		if userSvc {
			fmt.Printf("  # 1. Grant capabilities to the binary (required for user service):\n")
			fmt.Printf("  sudo setcap cap_net_admin,cap_net_raw,cap_net_bind_service+eip %s\n\n", data.BinPath)
			fmt.Println("  # 2. Enable and start:")
			fmt.Println("  systemctl --user daemon-reload")
			fmt.Println("  systemctl --user enable --now mihomo")
			fmt.Println()
			fmt.Println("  # 3. Auto-start at boot without login (linger):")
			fmt.Println("  loginctl enable-linger $USER")
		} else {
			fmt.Println("  systemctl daemon-reload")
			fmt.Println("  systemctl enable --now mihomo")
		}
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
}
