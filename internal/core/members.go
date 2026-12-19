package core

import (
	"errors"
	"sort"
	"strings"

	"github.com/rostrowicki/girsi/internal/irc"
)

// Nicks returns the known members of a channel window sorted case-insensitively. Twitch reports
// membership only for smaller channels, so anyone who chatted is added as well.
func (c *Core) Nicks(id WindowID) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.window(id, false)
	if w == nil {
		return nil
	}
	out := make([]string, 0, len(w.nicks))
	for _, n := range w.nicks {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// Member is a channel member with the Twitch colour last seen in chat (empty if unknown).
type Member struct {
	Name  string
	Color string
}

// Members is Nicks with colours.
func (c *Core) Members(id WindowID) []Member {
	names := c.Nicks(id)
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.window(id, false)
	out := make([]Member, len(names))
	for i, n := range names {
		out[i].Name = n
		if w != nil {
			out[i].Color = w.colors[strings.ToLower(n)]
		}
	}
	return out
}

// addNick records a member; a display name replaces the lowercase login from JOIN/NAMES.
func (w *window) addNick(nick string) bool {
	if nick == "" {
		return false
	}
	if w.nicks == nil {
		w.nicks = map[string]string{}
	}
	key := strings.ToLower(nick)
	old, ok := w.nicks[key]
	if ok && old != key {
		return false
	}
	w.nicks[key] = nick
	return !ok
}

func (c *Core) updateNicks(net string, m *irc.Message) {
	switch m.Command {
	case "JOIN", "PART":
		if len(m.Params) == 0 {
			return
		}
		id := WindowID{net, m.Params[0]}
		c.mu.Lock()
		if w := c.window(id, false); w != nil {
			if m.Command == "JOIN" {
				w.addNick(m.Nick())
			} else {
				delete(w.nicks, strings.ToLower(m.Nick()))
			}
		}
		c.mu.Unlock()
		c.emit(Event{Kind: EvNicks, Window: id})
	case "353": // RPL_NAMREPLY: <me> <=|*|@> <#channel> :nick nick ...
		if len(m.Params) < 4 {
			return
		}
		id := WindowID{net, m.Params[2]}
		c.mu.Lock()
		if w := c.window(id, false); w != nil {
			for _, n := range strings.Fields(m.Params[3]) {
				w.addNick(strings.TrimLeft(n, "@+%&~"))
			}
		}
		c.mu.Unlock()
	case "366": // RPL_ENDOFNAMES
		if len(m.Params) >= 2 {
			c.emit(Event{Kind: EvNicks, Window: WindowID{net, m.Params[1]}})
		}
	}
}

// resetNicks forgets all members of a network's channels; the server resends them after a reconnect.
func (c *Core) resetNicks(net string) {
	c.mu.Lock()
	for _, w := range c.windows {
		if w.id.Net == net {
			w.nicks = nil
			w.role = RoleNone
		}
	}
	c.mu.Unlock()
}

func (c *Core) namesCommand(id WindowID) error {
	if !id.IsChannel() {
		return errors.New("/names works in a channel window")
	}
	nicks := c.Nicks(id)
	if len(nicks) == 0 {
		c.addLine(id, Line{Kind: LineStatus, Text: "no members known yet (Twitch only lists members of smaller channels; chatters are added as they speak)"})
		return nil
	}
	c.addLine(id, Line{Kind: LineStatus, Text: itoa(len(nicks)) + " in " + id.Name + ": " + strings.Join(nicks, " ")})
	return nil
}
