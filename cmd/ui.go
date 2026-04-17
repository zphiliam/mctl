package cmd

import (
	"fmt"
	"net"
	"net/url"

	"github.com/spf13/cobra"
	"mctl/internal/config"
)

const metacubexdBase = "https://metacubex.github.io/metacubexd/#/"

var uiCmd = &cobra.Command{
	Use:   "ui [host]",
	Short: "Print the metacubexd dashboard URL",
	Long: `Print a URL to open the metacubexd dashboard connected to the local mihomo.

If host is not specified, uses the IP from external-controller config.
For remote access, pass the server's public IP as the argument.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		listen := cfg.Controller.Listen
		if listen == "" {
			return fmt.Errorf("controller.listen is not configured, run: mctl sub update")
		}

		host, port, err := net.SplitHostPort(listen)
		if err != nil {
			return fmt.Errorf("invalid controller address %q: %w", listen, err)
		}

		// Allow overriding the host via argument (useful for remote access)
		if len(args) > 0 {
			host = args[0]
		} else if host == "" || host == "0.0.0.0" || host == "::" {
			// Listening on all interfaces — use loopback for local display
			host = "127.0.0.1"
		}

		q := url.Values{}
		q.Set("hostname", host)
		q.Set("port", port)
		if cfg.Controller.Secret != "" {
			q.Set("secret", cfg.Controller.Secret)
		}

		dashURL := metacubexdBase + "?" + q.Encode()

		fmt.Println(dashURL)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(uiCmd)
}
