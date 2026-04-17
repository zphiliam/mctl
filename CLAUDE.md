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

`mctl` is a single-binary CLI (Cobra) for managing mihomo (Clash) on Linux. Config lives at `~/.config/mctl/config.yaml`; mihomo config lives at `~/.config/mihomo/` by default.

**Command → internal package flow:**

- `cmd/` — one file per subcommand group; each calls into `internal/`
- `internal/config` — loads/saves `~/.config/mctl/config.yaml`; `DefaultConfig()` supplies all defaults so missing fields are never zero-valued
- `internal/download` — HTTP download with progress bar; auto-decompresses `.gz` URLs when the destination path doesn't end in `.gz`
- `internal/patch` — deep-merges a `map[string]interface{}` overlay onto a YAML file; maps recurse, scalars/slices replace

**Active subscription switching** (`cmd/sub.go`):  
`config.yaml` inside the mihomo config dir is a symlink. `sub use <name>` atomically replaces it via `os.Remove` + `os.Symlink`. `sub update` auto-creates the symlink on first download.

**Patch injection** (`sub update`):  
After downloading a subscription, `Controller.AsPatches()` (injects `external-controller` + `secret`) is merged with `cfg.Patches` (user-defined overrides), then `patch.Apply` deep-merges the result into the downloaded YAML before writing to disk.

**China proxy detection** (`cmd/install.go`):  
`detectCountry()` fires two geolocation HTTP requests concurrently (ip.sb, ip-api.com) using a direct transport (bypasses `HTTP_PROXY`) and returns the first valid ISO country code. If `CN` or empty, `cfg.GithubProxy` is prepended to GitHub download URLs.

**Service modes** (`cmd/service.go`):  
Two systemd templates — user service (capabilities via `setcap`, installs to `~/.config/systemd/user/`) and system service (uses `AmbientCapabilities`, installs to `/etc/systemd/system/`). Mode is resolved by `isUserService()`: flag `--system` > flag `--user-service` > `cfg.Service.UserService`.

## Notes

- `Makefile` still uses `BINARY := cm` — update to `mctl` when rebuilding dist binaries.
- `humanBytes` is duplicated in `cmd/install.go` and `internal/download/download.go`.
- Config file is written `0644`; subscription URLs may contain sensitive tokens.
