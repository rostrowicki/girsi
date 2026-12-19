package core

import (
	"context"
	"errors"
	"strings"
	"time"
)

const (
	scopeAnnounce  = "moderator:manage:announcements"
	scopeShoutout  = "moderator:manage:shoutouts"
	scopeRaid      = "channel:manage:raids"
	scopeBroadcast = "channel:manage:broadcast"
	scopeWhisper   = "user:manage:whispers"
)

var errNotChannelCmd = errors.New("not a channel command")

var announceColors = map[string]bool{"primary": true, "blue": true, "green": true, "orange": true, "purple": true}

// channelCommand implements announcements, shoutouts, raids, stream info and whispers.
// It returns errNotChannelCmd for any other command.
func (c *Core) channelCommand(ctx context.Context, id WindowID, cmd, args string) error {
	nick, rest, _ := strings.Cut(args, " ")
	nick = strings.ToLower(strings.TrimPrefix(nick, "@"))
	rest = strings.TrimSpace(rest)

	switch cmd {
	case "announce":
		color, text, _ := strings.Cut(args, " ")
		if announceColors[strings.ToLower(color)] {
			color, text = strings.ToLower(color), strings.TrimSpace(text)
		} else {
			color, text = "", args
		}
		if text == "" {
			return errors.New("usage: /announce [primary|blue|green|orange|purple] text")
		}
		m, err := c.modSetup(ctx, id, scopeAnnounce)
		if err != nil {
			return err
		}
		if err := m.h.Announce(ctx, m.token, m.broadcaster, m.moderator, text, color); err != nil {
			return err
		}
		c.status(id, "announcement sent")
	case "shoutout":
		if nick == "" {
			return errors.New("usage: /shoutout nick")
		}
		m, err := c.modSetup(ctx, id, scopeShoutout)
		if err != nil {
			return err
		}
		to, err := c.userID(ctx, m.h, m.token, nick)
		if err != nil {
			return err
		}
		if err := m.h.Shoutout(ctx, m.token, m.broadcaster, to, m.moderator); err != nil {
			return err
		}
		c.status(id, "shoutout to %s sent", nick)
	case "raid", "unraid":
		if cmd == "raid" && nick == "" {
			return errors.New("usage: /raid nick  (starts a raid from your own channel; /unraid cancels it)")
		}
		m, err := c.modSetup(ctx, id, scopeRaid)
		if err != nil {
			return err
		}
		if !strings.EqualFold(m.channel, m.login) {
			return errors.New("raids can only be started from your own channel")
		}
		if cmd == "unraid" {
			if err := m.h.CancelRaid(ctx, m.token, m.broadcaster); err != nil {
				return err
			}
			c.status(id, "raid cancelled")
			break
		}
		to, err := c.userID(ctx, m.h, m.token, nick)
		if err != nil {
			return err
		}
		if err := m.h.Raid(ctx, m.token, m.broadcaster, to); err != nil {
			return err
		}
		c.status(id, "raid to %s started (Twitch moves everyone after a short countdown; /unraid cancels)", nick)
	case "stream":
		return c.streamInfo(ctx, id, nick)
	case "title":
		return c.titleCommand(ctx, id, args)
	case "game":
		return c.gameCommand(ctx, id, args)
	case "w", "whisper":
		if nick == "" || rest == "" {
			return errors.New("usage: /w nick text")
		}
		m, err := c.helixAuth(ctx, id.Net, scopeWhisper)
		if err != nil {
			return err
		}
		to, err := c.userID(ctx, m.h, m.token, nick)
		if err != nil {
			return err
		}
		if err := m.h.Whisper(ctx, m.token, m.moderator, to, rest); err != nil {
			return err
		}
		c.status(id, "whisper to %s: %s", nick, rest)
	default:
		return errNotChannelCmd
	}
	return nil
}

func (c *Core) streamInfo(ctx context.Context, id WindowID, nick string) error {
	var m *modCall
	var err error
	if nick == "" {
		if !strings.HasPrefix(id.Name, "#") {
			return errors.New("usage: /stream [channel]")
		}
		nick = strings.TrimPrefix(id.Name, "#")
	}
	if m, err = c.helixAuth(ctx, id.Net, ""); err != nil {
		return err
	}
	nick = strings.TrimPrefix(nick, "#")
	s, err := m.h.Stream(ctx, m.token, nick)
	if err != nil {
		return err
	}
	if s == nil {
		bid, err := c.userID(ctx, m.h, m.token, nick)
		if err != nil {
			return err
		}
		ch, err := m.h.Channel(ctx, m.token, bid)
		if err != nil {
			return err
		}
		c.status(id, "#%s is offline (last: %q, %s)", nick, ch.Title, orDefault(ch.GameName, "no category"))
		return nil
	}
	c.status(id, "#%s is live: %q, %s, %d viewers, up %s", nick, s.Title, orDefault(s.GameName, "no category"), s.Viewers,
		time.Since(s.StartedAt).Round(time.Minute))
	return nil
}

func (c *Core) titleCommand(ctx context.Context, id WindowID, text string) error {
	scope := scopeBroadcast
	if text == "" {
		scope = ""
	}
	m, err := c.modSetup(ctx, id, scope)
	if err != nil {
		return err
	}
	if text == "" {
		ch, err := m.h.Channel(ctx, m.token, m.broadcaster)
		if err != nil {
			return err
		}
		c.status(id, "title: %s", ch.Title)
		return nil
	}
	if err := m.h.SetChannel(ctx, m.token, m.broadcaster, map[string]any{"title": text}); err != nil {
		return err
	}
	c.status(id, "title set: %s", text)
	return nil
}

func (c *Core) gameCommand(ctx context.Context, id WindowID, name string) error {
	scope := scopeBroadcast
	if name == "" {
		scope = ""
	}
	m, err := c.modSetup(ctx, id, scope)
	if err != nil {
		return err
	}
	if name == "" {
		ch, err := m.h.Channel(ctx, m.token, m.broadcaster)
		if err != nil {
			return err
		}
		c.status(id, "category: %s", orDefault(ch.GameName, "none"))
		return nil
	}
	gid, found, err := m.h.Category(ctx, m.token, name)
	if err != nil {
		return err
	}
	if err := m.h.SetChannel(ctx, m.token, m.broadcaster, map[string]any{"game_id": gid}); err != nil {
		return err
	}
	c.status(id, "category set: %s", found)
	return nil
}
