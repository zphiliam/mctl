package config

import (
	"fmt"
	"os"
	"path/filepath"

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

func DefaultConfig() *Config {
	home, _ := os.UserHomeDir()
	mihomoDir := filepath.Join(home, ".config", "mihomo")
	return &Config{
		MihomoPath: "/usr/local/bin/mihomo",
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
	return cfg, nil
}

func (c *Config) Save() error {
	path := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	return os.WriteFile(path, data, 0644)
}

func (c *Config) FindSub(name string) (*Subscription, int) {
	for i, s := range c.Subscriptions {
		if s.Name == name {
			return &c.Subscriptions[i], i
		}
	}
	return nil, -1
}
