package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rostrowicki/girsi/internal/helix"
)

const (
	scopeBans  = "moderator:manage:banned_users"
	scopeChat  = "moderator:manage:chat_messages"
	scopeModes = "moderator:manage:chat_settings"

	defaultTimeout = 10 * time.Minute
	maxTimeout     = 14 * 24 * time.Hour
)

func (c *Core) helixClient(clientID string) *helix.Client {
	if c.opts.Helix != nil {
		h := *c.opts.Helix
		if h.ClientID == "" {
			h.ClientID = clientID
		}
		return &h
	}
	return &helix.Client{ClientID: clientID}
}

// modCall is the authorised context of one moderation command.
type modCall struct {
	h           *helix.Client
	token       string
	moderator   string
	login       string // the authorised user
	broadcaster string
	channel     string
}

// modSetup validates the token (refreshing it if needed), checks the scope and resolves the channel owner.
func (c *Core) modSetup(ctx context.Context, id WindowID, scope string) (*modCall, error) {
	if !strings.HasPrefix(id.Name, "#") {
		return nil, errors.New("this command works in a channel window")
	}
	m, err := c.helixAuth(ctx, id.Net, scope)
	if err != nil {
		return nil, err
	}
	m.channel = strings.TrimPrefix(id.Name, "#")
	if m.broadcaster, err = c.userID(ctx, m.h, m.token, m.channel); err != nil {
		return nil, err
	}
	return m, nil
}

// helixAuth validates the token (refreshing it if needed) and checks that it has the scope ("" = any token).
func (c *Core) helixAuth(ctx context.Context, net, scope string) (*modCall, error) {
	c.mu.Lock()
	n := c.nets[net]
	if n == nil {
		c.mu.Unlock()
		return nil, fmt.Errorf("unknown chatnet %q", net)
	}
	clientID := n.cfg.ClientID
	c.mu.Unlock()
	if clientID == "" {
		return nil, errors.New("no client id: run /set client_id <id>, then /auth login mod")
	}
	tok, err := c.passFor(net)(ctx)
	if err != nil {
		return nil, err
	}
	tok = strings.TrimPrefix(tok, "oauth:")
	info, err := c.authClient().Validate(ctx, tok)
	if err != nil {
		return nil, fmt.Errorf("token check failed: %w", err)
	}
	if scope != "" {
		have := false
		for _, s := range info.Scopes {
			if s == scope {
				have = true
			}
		}
		if !have {
			mode := "full"
			switch scope {
			case scopeBans, scopeChat, scopeModes:
				mode = "mod"
			}
			return nil, fmt.Errorf("token lacks scope %s: run /auth login %s", scope, mode)
		}
	}
	return &modCall{h: c.helixClient(clientID), token: tok, moderator: info.UserID, login: info.Login}, nil
}

func (c *Core) userID(ctx context.Context, h *helix.Client, tok, login string) (string, error) {
	login = strings.ToLower(strings.TrimPrefix(login, "#"))
	c.mu.Lock()
	if id, ok := c.userIDs[login]; ok {
		c.mu.Unlock()
		return id, nil
	}
	c.mu.Unlock()
	id, err := h.UserID(ctx, tok, login)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	if c.userIDs == nil {
		c.userIDs = map[string]string{}
	}
	c.userIDs[login] = id
	c.mu.Unlock()
	return id, nil
}

// helixErr adds hints to the common Helix failures.
func helixErr(err error) error {
	switch {
	case helix.IsStatus(err, 401):
		return fmt.Errorf("%w (token rejected: try /auth refresh or /auth login mod)", err)
	case helix.IsStatus(err, 403):
		return fmt.Errorf("%w (you must be a moderator of this channel)", err)
	}
	return err
}

// parseDuration accepts plain seconds ("600") or a Go-style duration with d and w units ("10m", "2h", "1d", "2w").
func parseDuration(s string) (time.Duration, error) {
	if n, err := strconv.Atoi(s); err == nil {
		return time.Duration(n) * time.Second, nil
	}
	if len(s) > 1 {
		unit := map[byte]time.Duration{'d': 24 * time.Hour, 'w': 7 * 24 * time.Hour}[s[len(s)-1]]
		if unit > 0 {
			if n, err := strconv.Atoi(s[:len(s)-1]); err == nil {
				return time.Duration(n) * unit, nil
			}
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("bad duration %q (examples: 600, 10m, 2h, 1d)", s)
	}
	return d, nil
}

func isOff(s string) bool { return s == "off" || s == "0" }

// modCommand runs the Helix moderation and chat-mode commands; handled reports whether cmd was one of them.
func (c *Core) modCommand(ctx context.Context, id WindowID, cmd, args string) (handled bool, err error) {
	switch cmd {
	case "ban", "timeout", "unban", "untimeout", "delete", "clear",
		"slow", "followers", "subscribers", "emoteonly", "uniquechat",
		"announce", "shoutout", "raid", "unraid", "stream", "title", "game", "w", "whisper":
	default:
		return false, nil
	}
	return true, helixErrWrap(c.runMod(ctx, id, cmd, args))
}

func helixErrWrap(err error) error {
	if err == nil {
		return nil
	}
	return helixErr(err)
}

func (c *Core) runMod(ctx context.Context, id WindowID, cmd, args string) error {
	fields := strings.Fields(args)
	nick := ""
	if len(fields) > 0 {
		nick = strings.ToLower(strings.TrimPrefix(fields[0], "@"))
	}
	rest := ""
	if len(fields) > 1 {
		rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(args), fields[0]))
	}

	switch cmd {
	case "ban", "timeout":
		if nick == "" {
			return fmt.Errorf("usage: /%s <nick> %s[reason]", cmd, map[bool]string{true: "[duration] "}[cmd == "timeout"])
		}
		dur := time.Duration(0)
		reason := rest
		if cmd == "timeout" {
			dur = defaultTimeout
			if len(fields) > 1 {
				if d, err := parseDuration(fields[1]); err == nil {
					dur = d
					reason = strings.TrimSpace(strings.TrimPrefix(rest, fields[1]))
				}
			}
			if dur < time.Second || dur > maxTimeout {
				return errors.New("timeout must be between 1s and 2w")
			}
		}
		m, err := c.modSetup(ctx, id, scopeBans)
		if err != nil {
			return err
		}
		uid, err := c.userID(ctx, m.h, m.token, nick)
		if err != nil {
			return err
		}
		if err := m.h.Ban(ctx, m.token, m.broadcaster, m.moderator, uid, int(dur/time.Second), reason); err != nil {
			return err
		}
		if cmd == "ban" {
			c.status(id, "banned %s", nick)
		} else {
			c.status(id, "timed out %s for %s", nick, dur)
		}
	case "unban", "untimeout":
		if nick == "" {
			return fmt.Errorf("usage: /%s <nick>", cmd)
		}
		m, err := c.modSetup(ctx, id, scopeBans)
		if err != nil {
			return err
		}
		uid, err := c.userID(ctx, m.h, m.token, nick)
		if err != nil {
			return err
		}
		if err := m.h.Unban(ctx, m.token, m.broadcaster, m.moderator, uid); err != nil {
			return err
		}
		c.status(id, "unbanned %s", nick)
	case "delete":
		if nick == "" {
			return errors.New("usage: /delete <nick>  (deletes that user's latest message in this window)")
		}
		msgID := c.lastMessageID(id, nick)
		if msgID == "" {
			return fmt.Errorf("no recent message from %s in this window", nick)
		}
		m, err := c.modSetup(ctx, id, scopeChat)
		if err != nil {
			return err
		}
		if err := m.h.DeleteMessage(ctx, m.token, m.broadcaster, m.moderator, msgID); err != nil {
			return err
		}
		c.status(id, "deleted the latest message of %s", nick)
	case "clear":
		m, err := c.modSetup(ctx, id, scopeChat)
		if err != nil {
			return err
		}
		if err := m.h.DeleteMessage(ctx, m.token, m.broadcaster, m.moderator, ""); err != nil {
			return err
		}
		c.status(id, "chat cleared")
	default:
		if err := c.channelCommand(ctx, id, cmd, args); err != errNotChannelCmd {
			return err
		}
		return c.chatMode(ctx, id, cmd, fields)
	}
	return nil
}

// chatMode implements /slow, /followers, /subscribers, /emoteonly and /uniquechat; no argument enables the mode.
func (c *Core) chatMode(ctx context.Context, id WindowID, cmd string, fields []string) error {
	arg := ""
	if len(fields) > 0 {
		arg = strings.ToLower(fields[0])
	}
	patch := map[string]any{}
	desc := ""
	switch cmd {
	case "slow":
		if isOff(arg) {
			patch["slow_mode"], desc = false, "slow mode off"
			break
		}
		secs := 30
		if arg != "" {
			d, err := parseDuration(arg)
			if err != nil || d < 3*time.Second || d > 120*time.Second {
				return errors.New("usage: /slow [3-120 seconds | off]")
			}
			secs = int(d / time.Second)
		}
		patch["slow_mode"], patch["slow_mode_wait_time"] = true, secs
		desc = fmt.Sprintf("slow mode %ds", secs)
	case "followers":
		if isOff(arg) {
			patch["follower_mode"], desc = false, "followers-only off"
			break
		}
		mins := 0
		if arg != "" {
			d, err := parseDuration(arg)
			if err != nil || d < 0 || d > 90*24*time.Hour {
				return errors.New("usage: /followers [duration up to 3 months, e.g. 30m | off]")
			}
			mins = int(d / time.Minute)
		}
		patch["follower_mode"], patch["follower_mode_duration"] = true, mins
		desc = fmt.Sprintf("followers-only (%d min)", mins)
	case "subscribers", "emoteonly", "uniquechat":
		key := map[string]string{"subscribers": "subscriber_mode", "emoteonly": "emote_mode", "uniquechat": "unique_chat_mode"}[cmd]
		on := !isOff(arg)
		if arg != "" && arg != "on" && !isOff(arg) {
			return fmt.Errorf("usage: /%s [on|off]", cmd)
		}
		patch[key] = on
		desc = fmt.Sprintf("%s %s", cmd, map[bool]string{true: "on", false: "off"}[on])
	}
	m, err := c.modSetup(ctx, id, scopeModes)
	if err != nil {
		return err
	}
	if err := m.h.ChatSettings(ctx, m.token, m.broadcaster, m.moderator, patch); err != nil {
		return err
	}
	c.status(id, "%s", desc)
	return nil
}

// lastMessageID finds the newest scrollback message of nick in the window.
func (c *Core) lastMessageID(id WindowID, nick string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.window(id, false)
	if w == nil {
		return ""
	}
	for i := len(w.lines) - 1; i >= 0; i-- {
		l := w.lines[i]
		if l.ID != "" && strings.EqualFold(l.Nick, nick) {
			return l.ID
		}
	}
	return ""
}
