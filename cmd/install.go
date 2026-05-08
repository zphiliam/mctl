package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"mctl/internal/config"
	"mctl/internal/download"
	"mctl/internal/mihomo"
)

var installCmd = &cobra.Command{
	Use:   "install",
	Short: "Install mihomo binary",
	Long: `Download and install the latest (or specified) mihomo binary.
Detects current OS/arch automatically.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		version, _ := cmd.Flags().GetString("version")
		dest, _ := cmd.Flags().GetString("path")

		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if dest == "" {
			dest = cfg.MihomoPath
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

		cfg.MihomoPath = dest
		_ = cfg.Save()

		return nil
	},
}

func init() {
	installCmd.Flags().StringP("version", "v", "latest", "mihomo version to install (e.g. v1.18.0)")
	installCmd.Flags().StringP("path", "p", "", "install path (default from config)")
	installCmd.Flags().Bool("proxy", false, "force use github_proxy even outside China")
	installCmd.Flags().Bool("no-proxy", false, "disable github_proxy, download directly")
}
