package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"mctl/internal/config"
	"mctl/internal/tui"
)

var rootCmd = &cobra.Command{
	Use:   "mctl",
	Short: "Clash/Mihomo management tool",
	Long: `mctl - Clash/Mihomo management tool

Manage mihomo subscriptions, geodata, and systemd services.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return tui.Run(cfg)
	},
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.AddCommand(subCmd)
	rootCmd.AddCommand(geoCmd)
	rootCmd.AddCommand(serviceCmd)
	rootCmd.AddCommand(installCmd)
	rootCmd.AddCommand(checkCmd)
}
