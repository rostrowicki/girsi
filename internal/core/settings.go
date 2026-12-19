package core

import (
	"fmt"
	"strings"

	"github.com/rostrowicki/girsi/internal/theme"
)

// ChatnetView is the editable state of a chatnet. It never contains the token itself.
type ChatnetView struct {
	Name        string   `json:"name"`
	Nick        string   `json:"nick"`
	Address     string   `json:"address"`
	TLS         bool     `json:"tls"`
	TokenSet    bool     `json:"tokenSet"`
	ClientID    string   `json:"clientId"`
	RefreshSet  bool     `json:"refreshSet"`
	Autoconnect bool     `json:"autoconnect"`
	Channels    []string `json:"channels"`
}

type ConfigView struct {
	Path     string        `json:"path"`
	LogDir   string        `json:"logDir"`
	Chatnets []ChatnetView `json:"chatnets"`
}

// ConfigView returns a redacted snapshot of the configuration.
func (c *Core) ConfigView() ConfigView {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := ConfigView{Path: c.cfg.Path, LogDir: c.cfg.LogDir, Chatnets: []ChatnetView{}}
	for _, name := range c.cfg.Names() {
		n := c.cfg.Chatnets[name]
		v.Chatnets = append(v.Chatnets, ChatnetView{
			Name: name, Nick: n.Nick, Address: n.Address, TLS: n.UseTLS(), TokenSet: n.ResolveToken() != "", ClientID: n.ClientID, RefreshSet: n.RefreshToken != "",
			Autoconnect: n.Autoconnect, Channels: append([]string{}, n.Channels...),
		})
	}
	return v
}

// ConfigLines describes the configuration as text; tokens are redacted.
func (c *Core) ConfigLines() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	lines := c.cfg.Describe()
	if c.cfg.Path != "" {
		lines = append([]string{"config file: " + c.cfg.Path}, lines...)
	}
	return lines
}

// SetConfig changes one setting (see config.Config.Set), saves the config file and applies the change.
// The returned message never contains the value, so it is safe for tokens. When the chatnet becomes
// ready (nick and token present, autoconnect on) and is not connected, it connects.
func (c *Core) SetConfig(key, value string) (string, error) {
	if key == "theme" {
		t, err := theme.Find(value)
		if err != nil {
			return "", err
		}
		value = t.Name
	}
	c.mu.Lock()
	if err := c.cfg.Set(key, value); err != nil {
		c.mu.Unlock()
		return "", err
	}
	name, field, _ := strings.Cut(key, ".")
	var n *network
	if key != "log_dir" && key != "theme" {
		n = c.nets[name]
		n.cfg = c.cfg.Chatnets[name]
		if field == "channels" {
			n.channels = append([]string(nil), n.cfg.Channels...)
			for _, ch := range n.channels {
				c.window(WindowID{name, ch}, true)
			}
		}
	}
	msg := key + " saved"
	if c.cfg.Path == "" {
		msg = key + " changed (no config file, not saved)"
	} else if err := c.cfg.Save(); err != nil {
		c.mu.Unlock()
		return "", fmt.Errorf("%s changed in memory but saving %s failed: %w", key, c.cfg.Path, err)
	}
	connect := false
	if n != nil {
		running := n.client != nil
		switch field {
		case "nick", "token", "address", "tls", "token_env", "client_id", "client_secret", "refresh_token":
			if running {
				msg += "; /disconnect and /connect to apply"
			}
		case "channels":
			if running {
				msg += "; the live connection is unchanged, use /join and /part"
			}
		}
		connect = !running && c.started && n.cfg.Autoconnect && n.cfg.Nick != "" && n.cfg.ResolveToken() != ""
	} else if key == "log_dir" {
		msg += "; restart to apply"
	}
	c.mu.Unlock()
	if key == "theme" {
		c.emit(Event{Kind: EvTheme})
	}
	if connect {
		if err := c.Connect(name); err != nil {
			return msg, err
		}
		msg += "; connecting"
	}
	return msg, nil
}

// setCommand implements /set, resolving a bare field name against the chatnet of the current window.
func (c *Core) setCommand(id WindowID, args string) error {
	if args == "" {
		return fmt.Errorf("usage: /set <chatnet>.<nick|token|address|tls|token_env|autoconnect|channels|client_id|client_secret|refresh_token> <value>, or /set log_dir <path>")
	}
	key, value, _ := strings.Cut(args, " ")
	if key != "log_dir" && key != "theme" && !strings.Contains(key, ".") {
		key = id.Net + "." + key
	}
	return c.setAndReport(id, key, value)
}

// persistChannelsLocked writes the joined channels back to the config so they survive a restart.
// The caller holds c.mu.
func (c *Core) persistChannelsLocked(net string) error {
	n := c.nets[net]
	cn, ok := c.cfg.Chatnets[net]
	if n == nil || !ok {
		return nil
	}
	cn.Channels = append([]string(nil), n.channels...)
	c.cfg.Chatnets[net] = cn
	n.cfg = cn
	if c.cfg.Path == "" {
		return nil
	}
	if err := c.cfg.Save(); err != nil {
		return fmt.Errorf("channel list changed but saving %s failed: %w", c.cfg.Path, err)
	}
	return nil
}

func (c *Core) setAndReport(id WindowID, key, value string) error {
	msg, err := c.SetConfig(key, value)
	if msg != "" {
		c.addLine(id, Line{Kind: LineStatus, Text: msg})
	}
	return err
}
