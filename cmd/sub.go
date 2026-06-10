package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"mctl/internal/config"
	"mctl/internal/download"
	"mctl/internal/patch"
	"mctl/internal/systemd"
)

var subCmd = &cobra.Command{
	Use:   "sub",
	Short: "Manage clash subscriptions",
}

var subAddCmd = &cobra.Command{
	Use:   "add <name> <url>",
	Short: "Add a subscription",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		name, url := args[0], args[1]
		output, _ := cmd.Flags().GetString("output")
		if output == "" {
			output = name + ".yaml"
		}
		if err := config.ValidateOutput(output); err != nil {
			return err
		}

		cfg, err := config.Load()
		if err != nil {
			return err
		}

		if sub, _ := cfg.FindSub(name); sub != nil {
			return fmt.Errorf("subscription %q already exists", name)
		}

		cfg.Subscriptions = append(cfg.Subscriptions, config.Subscription{
			Name:   name,
			URL:    url,
			Output: output,
		})

		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Printf("Added subscription %q -> %s\n", name, output)
		if len(cfg.Subscriptions) == 1 {
			fmt.Printf("Tip: run `mctl sub use %s` to make it active, or `mctl sub update %s` to download it.\n", name, name)
		}
		return nil
	},
}

var subListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all subscriptions",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		if len(cfg.Subscriptions) == 0 {
			fmt.Println("No subscriptions configured.")
			return nil
		}

		// Check which file config.yaml points to
		activeLink, _ := os.Readlink(filepath.Join(cfg.ConfigDir, config.ActiveConfigName))

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tOUTPUT\tACTIVE\tURL")
		for _, s := range cfg.Subscriptions {
			active := ""
			if activeLink == s.Output || activeLink == filepath.Join(cfg.ConfigDir, s.Output) {
				active = "*"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", s.Name, s.Output, active, s.URL)
		}
		return w.Flush()
	},
}

var subRmCmd = &cobra.Command{
	Use:   "rm <name>",
	Short: "Remove a subscription",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		yes, _ := cmd.Flags().GetBool("yes")

		cfg, err := config.Load()
		if err != nil {
			return err
		}

		_, idx := cfg.FindSub(name)
		if idx < 0 {
			return fmt.Errorf("subscription %q not found", name)
		}

		if !yes {
			fmt.Printf("Remove subscription %q? [y/N] ", name)
			reader := bufio.NewReader(os.Stdin)
			line, _ := reader.ReadString('\n')
			ans := strings.ToLower(strings.TrimSpace(line))
			if ans != "y" && ans != "yes" {
				fmt.Println("Cancelled.")
				return nil
			}
		}

		cfg.Subscriptions = append(cfg.Subscriptions[:idx], cfg.Subscriptions[idx+1:]...)
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Printf("Removed subscription %q\n", name)
		return nil
	},
}

var subUpdateCmd = &cobra.Command{
	Use:   "update [name]",
	Short: "Download and update subscription(s)",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		subs := cfg.Subscriptions
		if len(args) > 0 {
			sub, _ := cfg.FindSub(args[0])
			if sub == nil {
				return fmt.Errorf("subscription %q not found", args[0])
			}
			subs = []config.Subscription{*sub}
		}

		if len(subs) == 0 {
			fmt.Println("No subscriptions to update.")
			return nil
		}

		allPatches := config.MergeMaps(cfg.Controller.AsPatches(), cfg.Patches)
		activeUpdated := false
		failed := 0

		for _, s := range subs {
			dest := filepath.Join(cfg.ConfigDir, s.Output)
			fmt.Printf("Updating %q -> %s\n", s.Name, dest)

			tmp := dest + ".download"
			if err := download.File(s.URL, tmp); err != nil {
				fmt.Fprintf(os.Stderr, "  error: %v\n", err)
				os.Remove(tmp)
				failed++
				continue
			}

			if len(allPatches) > 0 {
				raw, err := os.ReadFile(tmp)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  error reading download: %v\n", err)
					os.Remove(tmp)
					failed++
					continue
				}
				patched, err := patch.Apply(raw, allPatches)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  error applying patches: %v\n", err)
					os.Remove(tmp)
					failed++
					continue
				}
				if err := os.WriteFile(tmp, patched, 0600); err != nil {
					fmt.Fprintf(os.Stderr, "  error writing patched config: %v\n", err)
					os.Remove(tmp)
					failed++
					continue
				}
				fmt.Printf("  patches applied: %v\n", patchKeys(allPatches))
			}

			if err := os.Rename(tmp, dest); err != nil {
				fmt.Fprintf(os.Stderr, "  error installing config: %v\n", err)
				os.Remove(tmp)
				failed++
				continue
			}
			_ = os.Chmod(dest, 0600)
			fmt.Printf("  OK -> %s\n", dest)

			// If config.yaml doesn't exist yet, auto-link this subscription
			activePath := filepath.Join(cfg.ConfigDir, config.ActiveConfigName)
			if _, err := os.Lstat(activePath); os.IsNotExist(err) {
				if err := config.SetActive(cfg.ConfigDir, s.Output); err == nil {
					fmt.Printf("  config.yaml -> %s (auto-linked, first subscription)\n", s.Output)
				}
			}

			if isActiveSub(cfg.ConfigDir, s.Output) {
				activeUpdated = true
			}
		}

		noRestart, _ := cmd.Flags().GetBool("no-restart")
		if activeUpdated && !noRestart {
			if mode := systemd.ActiveMode(); mode != systemd.ModeUnknown {
				switch {
				case !mode.IsUser() && os.Getuid() != 0:
					// Subscription files are user-owned so the update itself
					// needs no root, but restarting a system service does.
					fmt.Println("Config updated. The active mihomo is a system service — restart it with:")
					fmt.Println("  sudo systemctl restart mihomo")
				default:
					if err := runServiceAction(cfg, "restart"); err != nil {
						fmt.Fprintf(os.Stderr, "warning: auto-restart failed: %v\n", err)
					} else {
						fmt.Println("Restarted mihomo to apply new config")
					}
				}
			}
		}
		if failed > 0 {
			return fmt.Errorf("%d subscription(s) failed to update", failed)
		}
		return nil
	},
}

// isActiveSub reports whether output (a relative filename) is the target of
// the config.yaml symlink in configDir.
func isActiveSub(configDir, output string) bool {
	target, err := os.Readlink(filepath.Join(configDir, config.ActiveConfigName))
	if err != nil {
		return false
	}
	return target == output || target == filepath.Join(configDir, output)
}

// subUseCmd switches the active subscription by pointing config.yaml at it.
var subUseCmd = &cobra.Command{
	Use:   "use <name>",
	Short: "Set a subscription as active (config.yaml -> <output>)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		sub, _ := cfg.FindSub(args[0])
		if sub == nil {
			return fmt.Errorf("subscription %q not found", args[0])
		}

		// Make sure the file exists
		dest := filepath.Join(cfg.ConfigDir, sub.Output)
		if _, err := os.Stat(dest); os.IsNotExist(err) {
			return fmt.Errorf("%s not downloaded yet, run: mctl sub update %s", sub.Output, args[0])
		}

		if err := config.SetActive(cfg.ConfigDir, sub.Output); err != nil {
			return err
		}
		fmt.Printf("Active: config.yaml -> %s\n", sub.Output)
		fmt.Println("Reload mihomo to apply: systemctl --user reload mihomo")
		return nil
	},
}

func patchKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func init() {
	subAddCmd.Flags().StringP("output", "o", "", "output filename in config dir (default: <name>.yaml)")
	subRmCmd.Flags().BoolP("yes", "y", false, "skip confirmation prompt")
	subUpdateCmd.Flags().Bool("no-restart", false, "don't restart mihomo even if the active subscription changes")
	subCmd.AddCommand(subAddCmd, subListCmd, subRmCmd, subUpdateCmd, subUseCmd)
}
