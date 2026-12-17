// Package client resolves imp configuration and talks to a board over HTTP or tailcat.
package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Board   string         `json:"board,omitempty"`
	Agent   string         `json:"agent,omitempty"`
	Cursors map[string]int `json:"cursors,omitempty"`
}

// ConfigPath returns the imp config file under the user's config directory.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "imp", "config.json"), nil
}

// KeyPath returns the tailcat key file for name. Names containing a path
// separator are used as-is.
func KeyPath(name string) (string, error) {
	if strings.ContainsAny(name, `/\`) {
		return name, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "imp", "keys", name+".json"), nil
}

func LoadConfig() (*Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	return LoadConfigFile(path)
}

func LoadConfigFile(path string) (*Config, error) {
	cfg := &Config{}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(b, cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.Cursors == nil {
		cfg.Cursors = map[string]int{}
	}
	return cfg, nil
}

func SaveConfig(cfg *Config) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	return SaveConfigFile(path, cfg)
}

func SaveConfigFile(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ResolveBoard picks the board address: flag, then IMP_BOARD, then config.
func ResolveBoard(flag string, getenv func(string) string, cfg *Config) (string, error) {
	if v := strings.TrimSpace(flag); v != "" {
		return v, nil
	}
	if v := strings.TrimSpace(getenv("IMP_BOARD")); v != "" {
		return v, nil
	}
	if cfg != nil && strings.TrimSpace(cfg.Board) != "" {
		return strings.TrimSpace(cfg.Board), nil
	}
	return "", errors.New("no board configured: pass --board, set IMP_BOARD, or run 'imp join ADDR'")
}

// ResolveAgent picks the agent name: flag, then IMP_AGENT, then config, then hostname.
func ResolveAgent(flag string, getenv func(string) string, cfg *Config, hostname string) string {
	if v := strings.TrimSpace(flag); v != "" {
		return v
	}
	if v := strings.TrimSpace(getenv("IMP_AGENT")); v != "" {
		return v
	}
	if cfg != nil && strings.TrimSpace(cfg.Agent) != "" {
		return strings.TrimSpace(cfg.Agent)
	}
	if hostname != "" {
		return hostname
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "agent"
}
