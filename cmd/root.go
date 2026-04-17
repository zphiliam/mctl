package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "mctl",
	Short: "Clash/Mihomo management tool",
	Long: `mctl - Clash/Mihomo management tool

Manage mihomo subscriptions, geodata, and systemd services.`,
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
