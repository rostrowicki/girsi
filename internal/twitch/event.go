// Package twitch decodes Twitch-flavoured IRC messages (tags, USERNOTICE, CLEARCHAT, ...)
// into typed events.
package twitch

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rostrowicki/girsi/internal/irc"
)

// Caps are the capabilities girsi requests from Twitch.
var Caps = []string{"twitch.tv/tags", "twitch.tv/commands", "twitch.tv/membership"}

type Badge struct{ Name, Version string }

// Emote is an emote occurrence; Start/End are inclusive rune offsets into the message text.
type Emote struct {
	ID         string
	Start, End int
}

// Event is one of Chat, Notice, UserNotice, ClearChat, ClearMsg, RoomState, UserState, Reconnect.
type Event interface{ event() }

type Chat struct {
	Channel     string
	Login       string
	DisplayName string
	Color       string
	Badges      []Badge
	Emotes      []Emote
	Text        string
	Action      bool // /me
	Bits        int
	ID          string
	Time        time.Time
}

type Notice struct{ Channel, MsgID, Text string }

type UserNotice struct {
	Channel   string
	MsgID     string // sub, resub, subgift, raid, ritual, ...
	SystemMsg string
	Login     string
	Text      string // user-entered message, may be empty
	Time      time.Time
}

type ClearChat struct {
	Channel  string
	Target   string        // empty when the whole chat was cleared
	Duration time.Duration // 0 with Target set means permanent ban
}

type ClearMsg struct{ Channel, Login, TargetMsgID, Text string }

type RoomState struct {
	Channel string
	Tags    map[string]string // only the keys present in this update
}

// UserState describes the logged-in user in Channel. Mod is the "mod" tag (1 for moderators).
type UserState struct {
	Channel string
	Badges  []Badge
	Mod     bool
}

type Reconnect struct{}

func (Chat) event()       {}
func (Notice) event()     {}
func (UserNotice) event() {}
func (ClearChat) event()  {}
func (ClearMsg) event()   {}
func (RoomState) event()  {}
func (UserState) event()  {}
func (Reconnect) event()  {}

// Decode converts m into an Event, or returns nil for messages girsi does not model.
func Decode(m *irc.Message) Event {
	ch := ""
	if len(m.Params) > 0 && strings.HasPrefix(m.Params[0], "#") {
		ch = m.Params[0]
	}
	switch m.Command {
	case "PRIVMSG":
		if ch == "" || len(m.Params) < 2 {
			return nil
		}
		c := Chat{
			Channel: ch, Login: m.Nick(), DisplayName: m.Tags["display-name"], Color: m.Tags["color"],
			Badges: ParseBadges(m.Tags["badges"]), Emotes: ParseEmotes(m.Tags["emotes"]),
			Text: m.Trailing(), ID: m.Tags["id"], Time: sentTime(m),
		}
		if c.DisplayName == "" {
			c.DisplayName = c.Login
		}
		c.Bits, _ = strconv.Atoi(m.Tags["bits"])
		if t, ok := strings.CutPrefix(c.Text, "\x01ACTION "); ok {
			c.Text, c.Action = strings.TrimSuffix(t, "\x01"), true
		}
		return c
	case "NOTICE":
		return Notice{Channel: ch, MsgID: m.Tags["msg-id"], Text: m.Trailing()}
	case "USERNOTICE":
		if ch == "" {
			return nil
		}
		n := UserNotice{Channel: ch, MsgID: m.Tags["msg-id"], SystemMsg: m.Tags["system-msg"], Login: m.Tags["login"], Time: sentTime(m)}
		if len(m.Params) > 1 {
			n.Text = m.Trailing()
		}
		return n
	case "CLEARCHAT":
		if ch == "" {
			return nil
		}
		c := ClearChat{Channel: ch}
		if len(m.Params) > 1 {
			c.Target = m.Trailing()
		}
		if s, err := strconv.Atoi(m.Tags["ban-duration"]); err == nil {
			c.Duration = time.Duration(s) * time.Second
		}
		return c
	case "CLEARMSG":
		if ch == "" {
			return nil
		}
		return ClearMsg{Channel: ch, Login: m.Tags["login"], TargetMsgID: m.Tags["target-msg-id"], Text: m.Trailing()}
	case "ROOMSTATE":
		if ch == "" {
			return nil
		}
		return RoomState{Channel: ch, Tags: m.Tags}
	case "USERSTATE":
		if ch == "" {
			return nil
		}
		return UserState{Channel: ch, Badges: ParseBadges(m.Tags["badges"]), Mod: m.Tags["mod"] == "1"}
	case "RECONNECT":
		return Reconnect{}
	}
	return nil
}

// ParseBadges parses "broadcaster/1,subscriber/12".
func ParseBadges(s string) []Badge {
	if s == "" {
		return nil
	}
	var out []Badge
	for _, p := range strings.Split(s, ",") {
		name, ver, _ := strings.Cut(p, "/")
		if name != "" {
			out = append(out, Badge{name, ver})
		}
	}
	return out
}

// ParseEmotes parses "25:0-4,12-16/1902:6-10" and returns occurrences sorted by Start.
func ParseEmotes(s string) []Emote {
	if s == "" {
		return nil
	}
	var out []Emote
	for _, part := range strings.Split(s, "/") {
		id, ranges, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		for _, r := range strings.Split(ranges, ",") {
			a, b, ok := strings.Cut(r, "-")
			start, e1 := strconv.Atoi(a)
			end, e2 := strconv.Atoi(b)
			if !ok || e1 != nil || e2 != nil || start < 0 || end < start {
				continue
			}
			out = append(out, Emote{id, start, end})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// HasBadge reports whether the badge list contains name.
func HasBadge(b []Badge, name string) bool {
	for _, x := range b {
		if x.Name == name {
			return true
		}
	}
	return false
}

func sentTime(m *irc.Message) time.Time {
	if ms, err := strconv.ParseInt(m.Tags["tmi-sent-ts"], 10, 64); err == nil {
		return time.UnixMilli(ms)
	}
	return time.Now()
}
