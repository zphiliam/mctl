package config

import (
	"fmt"
	"os"
	osuser "os/user"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Subscription struct {
	Name   string `yaml:"name"`
	URL    string `yaml:"url"`
	Output string `yaml:"output"` // filename in ConfigDir
}

type GeoFile struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

type GeoData struct {
	Dir   string    `yaml:"dir"`
	Files []GeoFile `yaml:"files"`
}

type Service struct {
	// UserService: true  → systemd user service (~/.config/systemd/user/)
	//              false → systemd system service (/etc/systemd/system/), needs root
	UserService bool   `yaml:"user_service"`
	User        string `yaml:"user,omitempty"`  // only used for system service
	Group       string `yaml:"group,omitempty"` // only used for system service
}

type Controller struct {
	// Listen address for mihomo's REST API, e.g. "127.0.0.1:9090" or "0.0.0.0:9090"
	Listen string `yaml:"listen"`
	// Secret is the Bearer token required to access the API. Empty means no auth.
	Secret string `yaml:"secret,omitempty"`
}

// AsPatches converts the controller settings to a map that can be merged into
// a mihomo subscription config.
func (c Controller) AsPatches() map[string]interface{} {
	if c.Listen == "" {
		return nil
	}
	m := map[string]interface{}{
		"external-controller": c.Listen,
	}
	if c.Secret != "" {
		m["secret"] = c.Secret
	}
	return m
}

type Config struct {
	MihomoPath    string                 `yaml:"mihomo_path"`
	ConfigDir     string                 `yaml:"config_dir"`
	Subscriptions []Subscription         `yaml:"subscriptions,omitempty"`
	GeoData       GeoData                `yaml:"geodata"`
	Service       Service                `yaml:"service"`
	Controller    Controller             `yaml:"controller"`
	// GithubProxy is prepended to GitHub download URLs when the machine is in China.
	// e.g. "https://ghfast.top/" → https://ghfast.top/https://github.com/...
	// Leave empty to disable.
	GithubProxy string `yaml:"github_proxy,omitempty"`
	// Patches are deep-merged into every subscription config after download.
	// Controller settings are injected automatically; use this for anything else.
	Patches map[string]interface{} `yaml:"patches,omitempty"`
}

const cdnBase = "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release"

// DefaultMihomoPath is the default (root-owned) install path for the binary.
const DefaultMihomoPath = "/usr/local/bin/mihomo"

// ActiveConfigName is the filename of the active mihomo config symlink inside ConfigDir.
const ActiveConfigName = "config.yaml"

// MergeMaps shallow-merges srcs into a new map left-to-right; later values win on conflict.
func MergeMaps(srcs ...map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{})
	for _, src := range srcs {
		for k, v := range src {
			out[k] = v
		}
	}
	return out
}

func DefaultConfig() *Config {
	home, _ := os.UserHomeDir()
	mihomoDir := filepath.Join(home, ".config", "mihomo")
	return &Config{
		MihomoPath: DefaultMihomoPath,
		ConfigDir:  mihomoDir,
		GeoData: GeoData{
			Dir: mihomoDir,
			Files: []GeoFile{
				// geosite.dat  — required for GEOSITE rules
				{Name: "geosite.dat", URL: cdnBase + "/geosite.dat"},
				// geoip.metadb — meta format, preferred over country.mmdb for GEOIP rules
				{Name: "geoip.metadb", URL: cdnBase + "/geoip.metadb"},
				// country.mmdb — standard mmdb format, fallback for GEOIP rules
				{Name: "country.mmdb", URL: cdnBase + "/country.mmdb"},
			},
		},
		Service: Service{
			UserService: true,
		},
		Controller: Controller{
			Listen: "127.0.0.1:9090",
		},
		GithubProxy: "https://ghfast.top/",
		Patches: map[string]interface{}{
			"profile": map[string]interface{}{
				"store-selected": true,
			},
		},
	}
}

func ConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "mctl", "config.yaml")
}

func Load() (*Config, error) {
	path := ConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultConfig(), nil
		}
		return nil, fmt.Errorf("read config: %w", err)
	}

	cfg := DefaultConfig()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	for _, s := range cfg.Subscriptions {
		if err := ValidateOutput(s.Output); err != nil {
			return nil, fmt.Errorf("subscription %q: %w", s.Name, err)
		}
	}
	return cfg, nil
}

func (c *Config) Save() error {
	path := ConfigPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	// When invoked via sudo, hand ownership back to the real user so a later
	// non-root `mctl` can still read/write its own config.
	reownForSudo(dir, path)
	return nil
}

// reownForSudo restores ownership of paths to the user that invoked sudo, so
// that files written in their home directory don't end up root-owned and
// unreadable to subsequent non-root invocations. No-op when not running as root
// via sudo, or for paths outside the invoking user's home (so root's own files
// are never touched, e.g. when HOME=/root under `sudo -i`).
func reownForSudo(paths ...string) {
	if os.Geteuid() != 0 {
		return
	}
	name := os.Getenv("SUDO_USER")
	if name == "" || name == "root" {
		return
	}
	u, err := osuser.Lookup(name)
	if err != nil {
		return
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 != nil || err2 != nil {
		return
	}
	for _, p := range paths {
		rel, err := filepath.Rel(u.HomeDir, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		_ = os.Chown(p, uid, gid)
	}
}

// ValidateOutput rejects subscription output paths that would escape ConfigDir
// (absolute paths, or paths containing ".." segments).
func ValidateOutput(out string) error {
	if out == "" {
		return fmt.Errorf("output filename is empty")
	}
	if !filepath.IsLocal(out) {
		return fmt.Errorf("output %q must be a relative filename inside the config dir", out)
	}
	return nil
}

// SetActive atomically points configDir/ActiveConfigName at targetName by
// creating a temp symlink and renaming it over the existing one. targetName
// is a relative filename inside configDir.
func SetActive(configDir, targetName string) error {
	activePath := filepath.Join(configDir, ActiveConfigName)
	tmp := activePath + ".new"
	_ = os.Remove(tmp)
	if err := os.Symlink(targetName, tmp); err != nil {
		return fmt.Errorf("create symlink: %w", err)
	}
	if err := os.Rename(tmp, activePath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("activate symlink: %w", err)
	}
	return nil
}

func (c *Config) FindSub(name string) (*Subscription, int) {
	for i, s := range c.Subscriptions {
		if s.Name == name {
			return &c.Subscriptions[i], i
		}
	}
	return nil, -1
}

// UserServiceTemplate is the systemd user service unit template.
// Capabilities must be granted separately via setcap on the binary.
const UserServiceTemplate = `[Unit]
Description=mihomo Daemon, Another Clash Kernel.
After=network.target NetworkManager.service systemd-networkd.service iwd.service

[Service]
Type=simple
LimitNPROC=500
LimitNOFILE=1000000
Restart=always
RestartSec=5s
ExecStart={{.BinPath}} -d {{.ConfigDir}}
ExecReload=/bin/kill -HUP $MAINPID

[Install]
WantedBy=default.target
`

// SystemServiceTemplate is the systemd system service unit template.
const SystemServiceTemplate = `[Unit]
Description=mihomo Daemon, Another Clash Kernel.
After=network.target NetworkManager.service systemd-networkd.service iwd.service

[Service]
Type=simple
LimitNPROC=500
LimitNOFILE=1000000
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_SYS_TIME CAP_SYS_PTRACE CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_SYS_TIME CAP_SYS_PTRACE CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE
Restart=always
RestartSec=5s
ExecStartPre=/bin/sleep 1s
ExecStart={{.BinPath}} -d {{.ConfigDir}}
ExecReload=/bin/kill -HUP $MAINPID
{{- if .User}}
User={{.User}}
{{- end}}
{{- if .Group}}
Group={{.Group}}
{{- end}}

[Install]
WantedBy=multi-user.target
`
