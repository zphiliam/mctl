package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"mctl/internal/config"
	"mctl/internal/download"
	"mctl/internal/mihomo"
	"mctl/internal/systemd"
)

var installCmd = &cobra.Command{
	Use:   "install",
	Short: "Install mihomo binary",
	Long: `Download and install the latest (or specified) mihomo binary.
Detects current OS/arch automatically.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		asRoot, err := confirmRoot(cmd)
		if err != nil {
			return err
		}

		version, _ := cmd.Flags().GetString("version")
		dest, _ := cmd.Flags().GetString("path")

		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if dest == "" {
			dest = cfg.MihomoPath
			// On the non-root path, the default /usr/local/bin isn't writable;
			// fall back to a user-owned location so install needs no sudo.
			if !asRoot && dest == config.DefaultMihomoPath {
				home, _ := os.UserHomeDir()
				dest = filepath.Join(home, ".local", "bin", "mihomo")
				fmt.Printf("Non-root install path: %s\n", dest)
			}
		}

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
			country := mihomo.DetectCountry()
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

		release, err := mihomo.FetchRelease(version)
		if err != nil {
			return err
		}

		fmt.Printf("Installing mihomo %s\n", release.TagName)

		asset, err := mihomo.FindAsset(release.Assets)
		if err != nil {
			return err
		}

		fmt.Printf("Asset: %s\n", asset.Name)
		fmt.Printf("Dest:  %s\n\n", dest)

		tmpDir := os.TempDir()
		tmpFile := filepath.Join(tmpDir, asset.Name)
		defer os.Remove(tmpFile)

		downloadURL := mihomo.ApplyProxy(asset.BrowserDownloadURL, proxy)
		fmt.Printf("Downloading...\n")
		if err := download.File(downloadURL, tmpFile); err != nil {
			return fmt.Errorf("download: %w", err)
		}

		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return fmt.Errorf("create dir: %w", err)
		}

		binData, err := mihomo.ExtractBinary(tmpFile, asset.Name)
		if err != nil {
			return fmt.Errorf("extract: %w", err)
		}

		if err := os.WriteFile(dest, binData, 0755); err != nil {
			return fmt.Errorf("install binary (need root?): %w", err)
		}

		fmt.Printf("mihomo %s installed to %s\n", release.TagName, dest)

		// Only persist config when the install path actually changed. This
		// avoids a pointless root-owned config write on the common `sudo mctl
		// install` path (Save reassigns ownership back to the sudo user anyway).
		if dest != cfg.MihomoPath {
			cfg.MihomoPath = dest
			if err := cfg.Save(); err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not save config: %v\n", err)
			}
		}

		// A freshly written binary doesn't replace the already-running process —
		// the active service keeps the old one until restarted. Restart so the
		// new version actually takes effect (unless opted out).
		noRestart, _ := cmd.Flags().GetBool("no-restart")
		if !noRestart {
			if mode := systemd.ActiveMode(); mode != systemd.ModeUnknown {
				switch {
				case !mode.IsUser() && os.Geteuid() != 0:
					fmt.Println("\nRestart the system service to run the new binary:")
					fmt.Println("  sudo systemctl restart mihomo")
				case mode.IsUser() && os.Geteuid() == 0:
					// Running as root (e.g. via sudo) can't reach the user
					// instance; the user must restart it as themselves.
					fmt.Println("\nRestart your user service to run the new binary:")
					fmt.Println("  systemctl --user restart mihomo")
				default:
					if err := runServiceAction(cfg, "restart"); err != nil {
						fmt.Fprintf(os.Stderr, "warning: auto-restart failed: %v\n", err)
					} else {
						fmt.Println("Restarted mihomo to run the new binary")
					}
				}
			}
		}

		return nil
	},
}

func init() {
	installCmd.Flags().StringP("version", "v", "latest", "mihomo version to install (e.g. v1.18.0)")
	installCmd.Flags().StringP("path", "p", "", "install path (default from config)")
	installCmd.Flags().Bool("proxy", false, "force use github_proxy even outside China")
	installCmd.Flags().Bool("no-proxy", false, "disable github_proxy, download directly")
	installCmd.Flags().Bool("no-restart", false, "don't restart mihomo after install")
}
