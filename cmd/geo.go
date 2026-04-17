package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"mctl/internal/config"
	"mctl/internal/download"
)

var geoCmd = &cobra.Command{
	Use:   "geo",
	Short: "Manage geodata files",
}

var geoUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Download/update all geodata files",
	Long: `Download geodata files via testingcf.jsdelivr.net CDN:
  - geoip.dat      (v2ray format)
  - geosite.dat    (v2ray format)
  - geoip.metadb   (meta format)
  - country.mmdb   (MaxMind mmdb format)
  - ASN.mmdb       (MaxMind ASN mmdb format)`,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		dir, _ := cmd.Flags().GetString("dir")
		if dir == "" {
			dir = cfg.GeoData.Dir
		}

		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("create geodata dir: %w", err)
		}

		files := cfg.GeoData.Files
		if len(files) == 0 {
			fmt.Println("No geodata files configured.")
			return nil
		}

		fmt.Printf("Downloading %d geodata file(s) to %s\n\n", len(files), dir)
		var failed int
		for _, f := range files {
			dest := filepath.Join(dir, f.Name)
			fmt.Printf("[%s]\n  from: %s\n", f.Name, f.URL)
			if err := download.File(f.URL, dest); err != nil {
				fmt.Fprintf(os.Stderr, "  error: %v\n\n", err)
				failed++
				continue
			}
			fmt.Printf("  -> %s  OK\n\n", dest)
		}

		if failed > 0 {
			return fmt.Errorf("%d file(s) failed to download", failed)
		}
		fmt.Println("All geodata files updated.")
		return nil
	},
}

var geoListCmd = &cobra.Command{
	Use:   "list",
	Short: "List configured geodata files",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		fmt.Printf("Geodata directory: %s\n\n", cfg.GeoData.Dir)
		for i, f := range cfg.GeoData.Files {
			fmt.Printf("  %d. %s\n     %s\n", i+1, f.Name, f.URL)
		}
		return nil
	},
}

func init() {
	geoUpdateCmd.Flags().StringP("dir", "d", "", "override geodata directory")
	geoCmd.AddCommand(geoUpdateCmd, geoListCmd)
}
