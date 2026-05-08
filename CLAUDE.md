# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
# Build for current host
make local

# Cross-compile for all Linux targets (amd64, arm64, armv7, 386, riscv64, loong64)
make all

# Build a specific target
make linux-arm64

# Clean build artifacts
make clean

# Run directly without installing
go run . <command>
```

There are no tests. `go build ./...` is the primary correctness check.

## Architecture

`mctl` is a single-binary CLI (Cobra) for managing mihomo (Clash) on Linux, with an interactive bubbletea TUI. Config lives at `~/.config/mctl/config.yaml`; mihomo config lives at `~/.config/mihomo/` by default.

**Command → internal package flow:**

- `cmd/` — one file per subcommand group; each calls into `internal/`
- `internal/config` — loads/saves `~/.config/mctl/config.yaml`; `DefaultConfig()` supplies all defaults so missing fields are never zero-valued. Also exposes `SetActive` (atomic symlink swap) and `ValidateOutput` (path-traversal guard).
- `internal/download` — HTTP download with stdout progress bar; auto-decompresses `.gz` URLs when the destination path doesn't end in `.gz`
- `internal/mihomo` — GitHub release fetching (`FetchRelease`, `FindAsset`), archive extraction (`ExtractBinary`), `Download` / `DownloadWithProgress` (callback-based), `DetectCountry` (geolocation), and `ApplyProxy` for the China proxy prefix
- `internal/patch` — deep-merges a `map[string]interface{}` overlay onto a YAML file; maps recurse, scalars/slices replace
- `internal/format` — `format.Bytes` shared byte-size formatter (used by CLI, download progress, and TUI)
- `internal/tui` — bubbletea pages: `model.go` (root with sidebar nav), `status.go`, `subs.go`, `geo.go`, `service.go`, `install.go`. `util.go` holds shared helpers (`quietDownload`, `restartActiveMihomo`, `timeAgo`).

**Active subscription switching** (`cmd/sub.go`, `internal/tui/subs.go`):  
`config.yaml` inside the mihomo config dir is a symlink. Both CLI `sub use` and TUI go through `config.SetActive(configDir, target)`, which symlinks to `<active>.new` and `os.Rename`s over the live path so concurrent readers never see a missing entry.

**Patch injection** (`sub update`):  
After downloading a subscription, `Controller.AsPatches()` (injects `external-controller` + `secret`) is merged with `cfg.Patches` (user-defined overrides), then `patch.Apply` deep-merges the result into the downloaded YAML before writing to disk.

**Auto-restart on `sub update`**:  
When `sub update` rewrites the file currently pointed to by `config.yaml` and a mihomo service is active (user or system mode), it calls `systemctl restart mihomo` automatically — once per batch even if multiple subs were updated. CLI: `--no-restart` opts out; helpers live in `cmd/service.go` (`runServiceAction`, `isServiceActive`). TUI: `restartActiveMihomo` in `internal/tui/util.go`; the subs page batches via `pendingRestart` in the model so concurrent "Update all" only triggers one restart.

**China proxy detection** (`internal/mihomo/release.go`):  
`mihomo.DetectCountry` fires two geolocation HTTP requests concurrently (ip.sb, ip-api.com) using a direct transport (bypasses `HTTP_PROXY`) and returns the first valid ISO country code. `cmd/install.go` and `internal/tui/install.go` then prepend `cfg.GithubProxy` to GitHub download URLs when the result is `CN` or empty.

**Service modes** (`cmd/service.go`):  
Two systemd templates — user service (capabilities via `setcap`, installs to `~/.config/systemd/user/`) and system service (uses `AmbientCapabilities`, installs to `/etc/systemd/system/`). Mode for `service install` / `service gen` is resolved by `isUserService()`: flag `--system` > flag `--user-service` > `cfg.Service.UserService`. For runtime control (`start`/`stop`/`restart` and the doctor checks), `detectServiceMode` instead trusts whichever instance systemctl reports as currently active, falling back to file existence and then to config.

## Notes

- Byte-size formatting lives in `internal/format` (`format.Bytes`).
- Config and downloaded subscription YAMLs are written `0600`; subscription URLs and proxy passwords are treated as sensitive.
- Active-config symlink swaps go through `config.SetActive`, which symlinks to a `.new` temp and renames over the live path so concurrent readers never see a missing file.
- Subscription `Output` fields are validated via `config.ValidateOutput` (rejects `..` segments and absolute paths) on load and on add.
