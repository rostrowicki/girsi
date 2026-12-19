package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rostrowicki/girsi/internal/config"
	"github.com/rostrowicki/girsi/internal/conn"
)

// ErrQuit is returned by Exec for /quit after all networks were disconnected.
var ErrQuit = errors.New("quit")

const helpText = `Commands:
  /connect [net]        connect a chatnet (default: current)
  /disconnect [net]     disconnect a chatnet
  /join #channel        join a channel
  /part [#channel]      leave a channel (default: current); /join and /part update the saved channel list
  /names                list the known members of the current channel
  /msg #channel text    send a message to a channel
  /me text              send an action to the current channel
  /say text             send text literally (even if it starts with /)
  /raw line             send a raw IRC line
  /config               show the configuration (tokens are never shown)
  /set key value        change a setting, e.g. /set nick mylogin, /set channels a,b (keys: nick token
                        address tls token_env autoconnect channels; or chatnet.key, or log_dir)
  /token oauth-token    store the OAuth token in the config file and connect if ready
  /auth login [mod|full]|status|refresh  device-code login (needs client_id; mod = moderation, full = everything below), token check, refresh
  /ban nick [reason]    ban a user (moderators; needs /auth login mod)
  /timeout nick [dur] [reason]  time out, default 10m (600, 10m, 2h, 1d)
  /unban nick           lift a ban or timeout (also /untimeout)
  /delete nick          delete that user's latest message in this window
  /clear                clear the chat
  /slow [secs|off]  /followers [dur|off]  /subscribers [on|off]  /emoteonly [on|off]  /uniquechat [on|off]
                        chat modes; no argument turns the mode on
  /announce [color] text  highlighted announcement; /shoutout nick  official shoutout (needs login full)
  /raid nick  /unraid   start or cancel a raid from your own channel (needs login full)
  /stream [channel]     live status: title, category, viewers, uptime (any token)
  /title [text]  /game [name]  show or set the channel title / category (editor or owner; needs login full)
  /w nick text          whisper (needs login full; Twitch limits whispers to accounts with a verified phone)
  /win [N|#channel]     list windows, or switch to one by number or name
  /theme [name]         list colour themes or switch (saved as theme in the config)
  /ignore [nick]        hide a user's chat (no argument lists); /unignore nick undoes it
  /keys                 show key bindings
  /quit                 disconnect everything and exit
Typing text without a leading / sends it to the current channel.`

const keysText = `Key bindings (TUI):
  Ctrl+N / Alt+Right    next window
  Ctrl+P / Alt+Left     previous window
  Alt+1 .. Alt+9        jump to window N
  Alt+W                 leave (/part) the current channel
  Alt+N                 show/hide the member list (also /names); the terminal bell rings on a mention
  PgUp / Ctrl+U         scroll up
  PgDn / Ctrl+D         scroll down
  Up / Down             input history
  Enter                 send
  Tab / Shift+Tab       complete commands, chatnets, setting keys, #channels and nicks (cycles)
  Ctrl+C                quit
Web UI: Alt+1 .. Alt+9 jump to window N, Alt+W leave the current channel, Alt+N member list, desktop notification on a mention in a background tab, Tab/Shift+Tab complete, Up/Down input history, Enter send; click a window in the list on the left.
Line mode (-plain): no key bindings; use /win N or /win #channel.`

// Exec runs user input typed in window id: a /command or a chat message.
// Errors are returned and also logged to the window as an error line.
func (c *Core) Exec(ctx context.Context, id WindowID, input string) error {
	err := c.exec(ctx, id, strings.TrimSpace(input))
	if err != nil && !errors.Is(err, ErrQuit) {
		c.addLine(id, Line{Kind: LineError, Text: err.Error()})
	}
	return err
}

func (c *Core) exec(ctx context.Context, id WindowID, input string) error {
	if input == "" {
		return nil
	}
	if !strings.HasPrefix(input, "/") || strings.HasPrefix(input, "//") {
		return c.say(ctx, id, id.Name, strings.TrimPrefix(input, "/"), false)
	}
	cmd, args, _ := strings.Cut(input[1:], " ")
	args = strings.TrimSpace(args)
	switch strings.ToLower(cmd) {
	case "connect":
		return c.Connect(orDefault(args, id.Net))
	case "disconnect":
		return c.Disconnect(orDefault(args, id.Net))
	case "join", "j":
		if args == "" {
			return errors.New("usage: /join #channel")
		}
		return c.join(ctx, id.Net, args)
	case "part", "leave":
		return c.part(ctx, id, orDefault(args, id.Name))
	case "msg":
		target, text, _ := strings.Cut(args, " ")
		if target == "" || strings.TrimSpace(text) == "" {
			return errors.New("usage: /msg #channel text")
		}
		return c.say(ctx, id, config.NormalizeChannel(target), strings.TrimSpace(text), false)
	case "me":
		if args == "" {
			return errors.New("usage: /me text")
		}
		return c.say(ctx, id, id.Name, args, true)
	case "say":
		return c.say(ctx, id, id.Name, args, false)
	case "raw", "quote":
		if args == "" {
			return errors.New("usage: /raw line")
		}
		cl, err := c.client(id.Net)
		if err != nil {
			return err
		}
		return cl.Send(ctx, args)
	case "config":
		for _, l := range c.ConfigLines() {
			c.addLine(id, Line{Kind: LineStatus, Text: l})
		}
		return nil
	case "set":
		return c.setCommand(id, args)
	case "token":
		if args == "" {
			return errors.New("usage: /token <oauth token>  (saved to the config file in plain text)")
		}
		return c.setAndReport(id, id.Net+".token", args)
	case "theme":
		return c.themeCommand(id, args)
	case "ignore", "unignore":
		return c.ignoreCommand(id, strings.ToLower(cmd) == "ignore", args)
	case "names", "who":
		return c.namesCommand(id)
	case "auth":
		return c.authCommand(ctx, id, args)
	case "ban", "timeout", "unban", "untimeout", "delete", "clear",
		"slow", "followers", "subscribers", "emoteonly", "uniquechat",
		"announce", "shoutout", "raid", "unraid", "stream", "title", "game", "w", "whisper":
		_, err := c.modCommand(ctx, id, strings.ToLower(cmd), args)
		return err
	case "keys", "keymap":
		for _, l := range strings.Split(keysText, "\n") {
			c.addLine(id, Line{Kind: LineStatus, Text: l})
		}
		return nil
	case "help":
		for _, l := range strings.Split(helpText, "\n") {
			c.addLine(id, Line{Kind: LineStatus, Text: l})
		}
		return nil
	case "quit", "exit":
		c.Close()
		return ErrQuit
	}
	return fmt.Errorf("unknown command /%s (try /help; use /say to send text starting with /)", cmd)
}

// JoinTarget reports the window opened by a "/join #channel" input typed in window from, so a UI can
// switch to it once Exec succeeded.
func JoinTarget(from WindowID, input string) (WindowID, bool) {
	cmd, args, _ := strings.Cut(strings.TrimSpace(input), " ")
	if cmd = strings.ToLower(cmd); cmd != "/join" && cmd != "/j" {
		return WindowID{}, false
	}
	if args = strings.TrimSpace(args); args == "" {
		return WindowID{}, false
	}
	return WindowID{from.Net, config.NormalizeChannel(args)}, true
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func (c *Core) client(net string) (*conn.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.nets[net]
	if n == nil {
		return nil, fmt.Errorf("unknown chatnet %q", net)
	}
	if n.client == nil {
		return nil, fmt.Errorf("%s is not connected (use /connect)", net)
	}
	return n.client, nil
}

func (c *Core) say(ctx context.Context, from WindowID, target, text string, action bool) error {
	if !strings.HasPrefix(target, "#") {
		return errors.New("no channel here: switch to a channel window or use /msg #channel text")
	}
	if text == "" {
		return nil
	}
	cl, err := c.client(from.Net)
	if err != nil {
		return err
	}
	wire := text
	if action {
		wire = "\x01ACTION " + text + "\x01"
	}
	if err := cl.Say(ctx, target, wire); err != nil {
		return err
	}
	c.mu.Lock()
	nick := c.nets[from.Net].cfg.Nick
	c.mu.Unlock()
	kind := LineOwn
	if action {
		kind = LineOwnAction
	}
	// Twitch does not echo own messages back, so add them locally.
	c.addLine(WindowID{from.Net, target}, Line{Kind: kind, Nick: nick, Text: text})
	return nil
}

func (c *Core) join(ctx context.Context, net, channel string) error {
	channel = config.NormalizeChannel(channel)
	if len(channel) < 2 || strings.ContainsAny(channel, " ,\r\n") {
		return fmt.Errorf("invalid channel %q", channel)
	}
	c.mu.Lock()
	n := c.nets[net]
	if n == nil {
		c.mu.Unlock()
		return fmt.Errorf("unknown chatnet %q", net)
	}
	known := false
	for _, ch := range n.channels {
		known = known || ch == channel
	}
	if !known {
		n.channels = append(n.channels, channel)
	}
	saveErr := c.persistChannelsLocked(net)
	cl := n.client
	c.window(WindowID{net, channel}, true)
	c.mu.Unlock()
	if saveErr != nil {
		c.addLine(WindowID{net, StatusWindow}, Line{Kind: LineError, Text: saveErr.Error()})
	}
	if cl != nil {
		return cl.Join(ctx, channel)
	}
	return nil // joined on next /connect
}

func (c *Core) part(ctx context.Context, id WindowID, channel string) error {
	channel = config.NormalizeChannel(channel)
	if !strings.HasPrefix(channel, "#") || channel == "#" {
		return errors.New("usage: /part #channel")
	}
	c.mu.Lock()
	n := c.nets[id.Net]
	if n == nil {
		c.mu.Unlock()
		return fmt.Errorf("unknown chatnet %q", id.Net)
	}
	for i, ch := range n.channels {
		if ch == channel {
			n.channels = append(n.channels[:i], n.channels[i+1:]...)
			break
		}
	}
	saveErr := c.persistChannelsLocked(id.Net)
	cl := n.client
	wid := WindowID{id.Net, channel}
	for i, w := range c.windows {
		if w.id == wid {
			c.windows = append(c.windows[:i], c.windows[i+1:]...)
			break
		}
	}
	c.mu.Unlock()
	if saveErr != nil {
		c.addLine(WindowID{id.Net, StatusWindow}, Line{Kind: LineError, Text: saveErr.Error()})
	}
	c.emit(Event{Kind: EvWindowClosed, Window: wid})
	if cl != nil {
		return cl.Part(ctx, channel)
	}
	return nil
}
