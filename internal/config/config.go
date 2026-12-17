// Package config loads girsi's TOML configuration (chatnets, autoconnect, autojoin).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	DefaultAddress  = "irc.chat.twitch.tv:6697"
	DefaultTokenEnv = "GIRSI_TOKEN"
)

type Config struct {
	LogDir   string             `toml:"log_dir"` // empty disables logging
	Chatnets map[string]Chatnet `toml:"chatnets"`
}

type Chatnet struct {
	Nick        string   `toml:"nick"`
	Address     string   `toml:"address"`
	TLS         *bool    `toml:"tls"`       // default true
	Token       string   `toml:"token"`     // prefer token_env
	TokenEnv    string   `toml:"token_env"` // env var holding the token; default GIRSI_TOKEN
	Autoconnect bool     `toml:"autoconnect"`
	Channels    []string `toml:"channels"`
}

// DefaultPath returns the default config file location.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "girsi", "config.toml"), nil
}

// Load reads path. A missing file yields an empty config, any other problem is an error.
func Load(path string) (*Config, error) {
	var c Config
	md, err := toml.DecodeFile(path, &c)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			c = Config{}
		} else {
			return nil, fmt.Errorf("config %s: %w", path, err)
		}
	} else if u := md.Undecoded(); len(u) > 0 {
		return nil, fmt.Errorf("config %s: unknown keys: %v", path, u)
	}
	for name, n := range c.Chatnets {
		n = n.withDefaults()
		if n.Nick == "" {
			return nil, fmt.Errorf("config %s: chatnet %q: nick is required", path, name)
		}
		c.Chatnets[name] = n
	}
	return &c, nil
}

func (n Chatnet) withDefaults() Chatnet {
	if n.Address == "" {
		n.Address = DefaultAddress
	}
	if n.TokenEnv == "" {
		n.TokenEnv = DefaultTokenEnv
	}
	n.Nick = strings.ToLower(n.Nick)
	for i, c := range n.Channels {
		n.Channels[i] = NormalizeChannel(c)
	}
	return n
}

// UseTLS reports whether TLS should be used (default true).
func (n Chatnet) UseTLS() bool { return n.TLS == nil || *n.TLS }

// ResolveToken returns the OAuth token with the "oauth:" prefix, or "" if none is configured.
func (n Chatnet) ResolveToken() string {
	t := n.Token
	if t == "" {
		t = os.Getenv(n.TokenEnv)
	}
	if t != "" && !strings.HasPrefix(t, "oauth:") {
		t = "oauth:" + t
	}
	return t
}

// Names returns chatnet names sorted alphabetically.
func (c *Config) Names() []string {
	names := make([]string, 0, len(c.Chatnets))
	for n := range c.Chatnets {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// NormalizeChannel lowercases and ensures the leading '#'.
func NormalizeChannel(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	if c != "" && !strings.HasPrefix(c, "#") {
		c = "#" + c
	}
	return c
}
