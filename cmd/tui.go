package cmd

import (
	"github.com/spf13/cobra"
	"mctl/internal/config"
	"mctl/internal/tui"
)

var tuiCmd = &cobra.Command{
	Use:   "tui",
	Short: "Launch the interactive TUI (default when no subcommand given)",
	Long: `Launch the interactive TUI.

Global keys:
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

func init() {
	rootCmd.AddCommand(tuiCmd)
}
