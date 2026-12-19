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
	LogDir   string             `toml:"log_dir,omitempty"` // empty disables logging
	Theme    string             `toml:"theme,omitempty"`   // TUI colour theme; empty selects the default
	Chatnets map[string]Chatnet `toml:"chatnets"`

	Path string `toml:"-"` // file the config was loaded from; empty disables Save
}

type Chatnet struct {
	Nick     string `toml:"nick"`
	Address  string `toml:"address,omitempty"`
	TLS      *bool  `toml:"tls,omitempty"`       // default true
	Token    string `toml:"token,omitempty"`     // OAuth token; falls back to token_env
	TokenEnv string `toml:"token_env,omitempty"` // env var holding the token; default GIRSI_TOKEN
	// Token refresh (see `girsi auth login`): with client_id and refresh_token set, an expired token is
	// renewed automatically and token/refresh_token are rewritten. client_secret is only needed for
	// confidential Twitch applications.
	ClientID     string   `toml:"client_id,omitempty"`
	ClientSecret string   `toml:"client_secret,omitempty"`
	RefreshToken string   `toml:"refresh_token,omitempty"`
	Autoconnect  bool     `toml:"autoconnect"`
	Channels     []string `toml:"channels"`
	Ignore       []string `toml:"ignore,omitempty"` // lowercase logins whose chat is hidden (/ignore)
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
// A chatnet without a nick is allowed so a freshly created config can be completed interactively.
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
		c.Chatnets[name] = n.withDefaults()
	}
	c.Path = path
	return &c, nil
}

const fileHeader = "# girsi configuration. Edit here, or use /config and /set in girsi, `girsi config`, or the web UI settings.\n# The OAuth token is stored in plain text: keep this file private.\n\n"

// EnsureFile creates path with a default Twitch chatnet if it does not exist yet. It reports whether it was created.
func EnsureFile(path string) (bool, error) {
	if _, err := os.Stat(path); err == nil {
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	c := &Config{Path: path, Chatnets: map[string]Chatnet{"twitch": {Autoconnect: true}}}
	if err := c.Save(); err != nil {
		return false, err
	}
	return true, nil
}

// Save writes the config atomically (owner-only permissions) to c.Path.
func (c *Config) Save() error {
	if c.Path == "" {
		return errors.New("config has no file path")
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o700); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(fileHeader)
	if err := toml.NewEncoder(&b).Encode(c); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(c.Path), ".config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(b.String()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), c.Path)
}

// Keys accepted by Set, besides the global "log_dir".
var chatnetKeys = []string{"nick", "token", "address", "tls", "token_env", "autoconnect", "channels", "client_id", "client_secret", "refresh_token"}

// ChatnetKeys returns the per-chatnet setting names accepted by Set.
func ChatnetKeys() []string { return append([]string(nil), chatnetKeys...) }

// Set changes one setting. key is "log_dir" or "<chatnet>.<field>" (nick, token, address, tls, token_env,
// autoconnect, channels). channels takes a comma- or space-separated list; token accepts an optional "oauth:" prefix.
func (c *Config) Set(key, value string) error {
	value = strings.TrimSpace(value)
	switch key {
	case "log_dir":
		c.LogDir = value
		return nil
	case "theme":
		c.Theme = value
		return nil
	}
	name, field, ok := strings.Cut(key, ".")
	n, found := c.Chatnets[name]
	if !ok || !found {
		return fmt.Errorf("unknown setting %q (use log_dir or <chatnet>.<%s>; chatnets: %s)", key, strings.Join(chatnetKeys, "|"), strings.Join(c.Names(), ", "))
	}
	switch field {
	case "nick":
		if value == "" || strings.ContainsAny(value, " \t\r\n:#") {
			return errors.New("nick must be a Twitch login name")
		}
		n.Nick = strings.ToLower(value)
	case "token":
		value = strings.TrimPrefix(value, "oauth:")
		if strings.ContainsAny(value, " \t\r\n") {
			return errors.New("token must not contain whitespace")
		}
		n.Token = value
	case "client_id", "client_secret", "refresh_token":
		if strings.ContainsAny(value, " \t\r\n") {
			return fmt.Errorf("%s must not contain whitespace", field)
		}
		switch field {
		case "client_id":
			n.ClientID = value
		case "client_secret":
			n.ClientSecret = value
		default:
			n.RefreshToken = value
		}
	case "address":
		n.Address = value
		if value == "" {
			n.Address = DefaultAddress
		}
	case "tls":
		b, err := parseBool(value)
		if err != nil {
			return err
		}
		n.TLS = &b
	case "token_env":
		n.TokenEnv = value
		if value == "" {
			n.TokenEnv = DefaultTokenEnv
		}
	case "autoconnect":
		b, err := parseBool(value)
		if err != nil {
			return err
		}
		n.Autoconnect = b
	case "channels":
		n.Channels = nil
		for _, ch := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' }) {
			n.Channels = append(n.Channels, NormalizeChannel(ch))
		}
	default:
		return fmt.Errorf("unknown setting %q (fields: %s)", key, strings.Join(chatnetKeys, ", "))
	}
	c.Chatnets[name] = n
	return nil
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "true", "yes", "on", "1":
		return true, nil
	case "false", "no", "off", "0":
		return false, nil
	}
	return false, fmt.Errorf("expected true or false, got %q", s)
}

// Describe returns the settings as "key = value" lines. Tokens are never included, only whether one is set.
func (c *Config) Describe() []string {
	lines := []string{fmt.Sprintf("log_dir = %q", c.LogDir), fmt.Sprintf("theme = %q", c.Theme)}
	for _, name := range c.Names() {
		n := c.Chatnets[name]
		tok := "not set"
		switch {
		case n.Token != "":
			tok = "set (config file)"
		case os.Getenv(n.TokenEnv) != "":
			tok = "set (env " + n.TokenEnv + ")"
		}
		lines = append(lines,
			fmt.Sprintf("%s.nick = %q", name, n.Nick),
			fmt.Sprintf("%s.token = %s", name, tok),
			fmt.Sprintf("%s.address = %q", name, n.Address),
			fmt.Sprintf("%s.tls = %t", name, n.UseTLS()),
			fmt.Sprintf("%s.autoconnect = %t", name, n.Autoconnect),
			fmt.Sprintf("%s.channels = %s", name, strings.Join(n.Channels, ", ")),
			fmt.Sprintf("%s.client_id = %q", name, n.ClientID),
			fmt.Sprintf("%s.client_secret = %s", name, setOrNot(n.ClientSecret)),
			fmt.Sprintf("%s.refresh_token = %s", name, setOrNot(n.RefreshToken)),
		)
	}
	return lines
}

func setOrNot(s string) string {
	if s == "" {
		return "not set"
	}
	return "set"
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
