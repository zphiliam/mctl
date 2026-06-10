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
	// Execute() prints the error itself; don't let cobra also dump usage/errors.
	SilenceUsage:  true,
	SilenceErrors: true,
	Long: `mctl - Clash/Mihomo management tool

Run with no arguments to launch the interactive TUI.

TUI keys:
  1-5         jump to page (Status / Subscriptions / Geodata / Service / Install)
  tab / S-tab cycle pages
  ←/h         focus sidebar       →/l/enter   focus content
  ↑/k ↓/j     move within sidebar or list
  q           quit                ctrl+c      force quit

Subscriptions page:
  enter       set selected as active
  u           update selected     U           update all
  a           add (form)          d           delete (with confirm)

Geodata page:
  enter / u   update selected     U           update all

Service page:
  s start  x stop  R restart  L reload
  e enable d disable  i install service  r refresh

Install page:
  enter       install / reinstall latest
  c / r       re-check latest version

Status page:
  r           refresh`,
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
}
