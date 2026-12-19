package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rostrowicki/girsi/internal/config"
	"github.com/rostrowicki/girsi/internal/conn"
	"github.com/rostrowicki/girsi/internal/helix"
	"github.com/rostrowicki/girsi/internal/irc"
	"github.com/rostrowicki/girsi/internal/twitch"
	"github.com/rostrowicki/girsi/internal/twitchauth"
)

// LineLogger persists window lines (see package chatlog).
type LineLogger interface {
	Write(net, window string, t time.Time, text string) error
}

type Options struct {
	Logger LineLogger // optional
	// Dial overrides the network dialer (tests).
	Dial func(ctx context.Context, addr string) (net.Conn, error)
	// Auth overrides the Twitch OAuth client (tests).
	Auth *twitchauth.Client
	// Helix overrides the Twitch REST client (tests).
	Helix *helix.Client
}

type network struct {
	name     string
	cfg      config.Chatnet
	channels []string // joined channels, in join order
	client   *conn.Client
	cancel   context.CancelFunc
	done     chan struct{}
}

type Core struct {
	opts Options
	cfg  *config.Config

	mu      sync.Mutex
	ctx     context.Context
	started bool
	nets    map[string]*network
	windows []*window // creation order

	subMu sync.Mutex
	subs  map[int]chan Event
	subID int

	userIDs map[string]string // login -> Helix user id (guarded by mu)

	scopes map[string]scopeEntry // token -> validated scopes (guarded by mu)
}

func New(cfg *config.Config, opts Options) *Core {
	c := &Core{opts: opts, cfg: cfg, nets: map[string]*network{}, subs: map[int]chan Event{}, ctx: context.Background()}
	for _, name := range cfg.Names() {
		n := cfg.Chatnets[name]
		c.nets[name] = &network{name: name, cfg: n, channels: append([]string(nil), n.Channels...)}
		c.window(WindowID{name, StatusWindow}, true)
		for _, ch := range n.Channels {
			c.window(WindowID{name, ch}, true)
		}
	}
	return c
}

// Start connects all chatnets with autoconnect enabled. ctx bounds every connection.
func (c *Core) Start(ctx context.Context) {
	c.mu.Lock()
	c.ctx = ctx
	c.started = true
	var auto []string
	for name, n := range c.nets {
		if n.cfg.Autoconnect {
			auto = append(auto, name)
		}
	}
	c.mu.Unlock()
	sort.Strings(auto)
	for _, name := range auto {
		if err := c.Connect(name); err != nil {
			c.addLine(WindowID{name, StatusWindow}, Line{Kind: LineError, Text: err.Error()})
		}
	}
}

// Subscribe returns a channel of events. Events are dropped if the subscriber does not keep up;
// resynchronise with Windows/Lines when needed. Call cancel to unsubscribe.
func (c *Core) Subscribe() (events <-chan Event, cancel func()) {
	ch := make(chan Event, 256)
	c.subMu.Lock()
	id := c.subID
	c.subID++
	c.subs[id] = ch
	c.subMu.Unlock()
	return ch, func() {
		c.subMu.Lock()
		delete(c.subs, id)
		c.subMu.Unlock()
	}
}

func (c *Core) emit(ev Event) {
	c.subMu.Lock()
	defer c.subMu.Unlock()
	for _, ch := range c.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// window returns the window, creating it if needed. Caller must hold c.mu unless called from New.
func (c *Core) window(id WindowID, create bool) *window {
	for _, w := range c.windows {
		if w.id == id {
			return w
		}
	}
	if !create {
		return nil
	}
	w := &window{id: id}
	c.windows = append(c.windows, w)
	c.emit(Event{Kind: EvWindowOpened, Window: id})
	return w
}

func (c *Core) addLine(id WindowID, l Line) {
	if l.Time.IsZero() {
		l.Time = time.Now()
	}
	c.mu.Lock()
	w := c.window(id, true)
	w.add(l)
	if l.Kind != LineOwn && l.Kind != LineOwnAction && l.Kind != LineStatus {
		w.unread++
		if l.Highlight {
			w.highlights++
		}
	}
	c.mu.Unlock()
	c.emit(Event{Kind: EvLine, Window: id, Line: l})
	if c.opts.Logger != nil {
		c.opts.Logger.Write(id.Net, id.Name, l.Time, l.Plain())
	}
}

// Report adds a client-generated line (status or error) to a window.
func (c *Core) Report(id WindowID, kind LineKind, text string) {
	c.addLine(id, Line{Kind: kind, Text: text})
}

// Windows returns a snapshot of all windows in creation order.
func (c *Core) Windows() []WindowInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]WindowInfo, len(c.windows))
	for i, w := range c.windows {
		out[i] = WindowInfo{w.id, w.unread, w.highlights, w.role}
	}
	return out
}

// Lines returns a copy of the window's scrollback.
func (c *Core) Lines(id WindowID) []Line {
	c.mu.Lock()
	defer c.mu.Unlock()
	if w := c.window(id, false); w != nil {
		return append([]Line(nil), w.lines...)
	}
	return nil
}

// MarkRead clears the unread and highlight counters of a window.
func (c *Core) MarkRead(id WindowID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if w := c.window(id, false); w != nil {
		w.unread, w.highlights = 0, 0
	}
}

// Connected reports whether a connection is running for the chatnet.
func (c *Core) Connected(net string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.nets[net]
	return n != nil && n.client != nil
}

// Connect starts the connection of a configured chatnet; no-op error if already running.
func (c *Core) Connect(name string) error {
	c.mu.Lock()
	n := c.nets[name]
	if n == nil {
		c.mu.Unlock()
		return fmt.Errorf("unknown chatnet %q", name)
	}
	if n.client != nil {
		c.mu.Unlock()
		return fmt.Errorf("%s is already connected", name)
	}
	nick := n.cfg.Nick
	if nick == "" {
		c.mu.Unlock()
		return fmt.Errorf("no nick for %s: run /set %s.nick <twitch login>", name, name)
	}
	token := n.cfg.ResolveToken()
	if token == "" {
		c.mu.Unlock()
		return fmt.Errorf("no token for %s: run /token <oauth token> (scopes chat:read chat:edit; saved to the config file) or set %s", name, n.cfg.TokenEnv)
	}
	ctx, cancel := context.WithCancel(c.ctx)
	status := WindowID{name, StatusWindow}
	cl := conn.New(conn.Config{
		Addr: n.cfg.Address, TLS: n.cfg.UseTLS(), Nick: nick, Pass: token, PassFunc: c.passFor(name),
		Caps: twitch.Caps, Channels: append([]string(nil), n.channels...), Dial: c.opts.Dial,
		Logf: func(f string, a ...any) { c.addLine(status, Line{Kind: LineStatus, Text: fmt.Sprintf(f, a...)}) },
	})
	n.client, n.cancel, n.done = cl, cancel, make(chan struct{})
	done := n.done
	c.mu.Unlock()

	c.emit(Event{Kind: EvNetwork, Window: status})
	go func() {
		err := cl.Run(ctx, c.handler(name, nick))
		c.mu.Lock()
		if n.client == cl {
			n.client, n.cancel = nil, nil
		}
		c.mu.Unlock()
		if err != nil && !errors.Is(err, context.Canceled) {
			c.addLine(status, Line{Kind: LineError, Text: err.Error()})
		}
		c.addLine(status, Line{Kind: LineStatus, Text: "disconnected"})
		c.emit(Event{Kind: EvNetwork, Window: status})
		close(done)
	}()
	return nil
}

// Disconnect stops the connection of a chatnet and waits for it to finish.
func (c *Core) Disconnect(name string) error {
	c.mu.Lock()
	n := c.nets[name]
	if n == nil {
		c.mu.Unlock()
		return fmt.Errorf("unknown chatnet %q", name)
	}
	if n.client == nil {
		c.mu.Unlock()
		return fmt.Errorf("%s is not connected", name)
	}
	cancel, done := n.cancel, n.done
	c.mu.Unlock()
	cancel()
	<-done
	return nil
}

// Close disconnects every network.
func (c *Core) Close() {
	c.mu.Lock()
	names := make([]string, 0, len(c.nets))
	for name := range c.nets {
		names = append(names, name)
	}
	c.mu.Unlock()
	for _, name := range names {
		c.Disconnect(name)
	}
}

func (c *Core) handler(net, nick string) func(*irc.Message) {
	status := WindowID{net, StatusWindow}
	return func(m *irc.Message) {
		if m.Command == "001" {
			c.resetNicks(net)
			c.addLine(status, Line{Kind: LineStatus, Text: "connected as " + nick})
			return
		}
		c.updateNicks(net, m)
		switch e := twitch.Decode(m).(type) {
		case twitch.Chat:
			if c.isIgnored(net, e.Login) {
				return
			}
			c.mu.Lock()
			added := false
			if w := c.window(WindowID{net, e.Channel}, false); w != nil {
				added = w.addNick(e.DisplayName)
				if e.Color != "" {
					if w.colors == nil {
						w.colors = map[string]string{}
					}
					w.colors[strings.ToLower(e.DisplayName)] = e.Color
				}
			}
			c.mu.Unlock()
			if added {
				c.emit(Event{Kind: EvNicks, Window: WindowID{net, e.Channel}})
			}
			l := Line{Time: e.Time, Kind: LineChat, Nick: e.DisplayName, Color: e.Color, Badges: e.Badges, ID: e.ID,
				Emotes: e.Emotes, Text: e.Text, Bits: e.Bits, Highlight: mentions(e.Text, nick)}
			if e.Action {
				l.Kind = LineAction
			}
			c.addLine(WindowID{net, e.Channel}, l)
		case twitch.Notice:
			c.addLine(c.target(net, e.Channel), Line{Kind: LineNotice, Text: twitch.Describe(e)})
		case twitch.UserNotice:
			c.addLine(WindowID{net, e.Channel}, Line{Time: e.Time, Kind: LineNotice, Text: twitch.Describe(e)})
		case twitch.ClearChat:
			wid := WindowID{net, e.Channel}
			c.addLine(wid, Line{Kind: LineNotice, Text: twitch.Describe(e)})
			c.markDeleted(wid, func(l Line) bool { return e.Target == "" || strings.EqualFold(l.Nick, e.Target) })
		case twitch.ClearMsg:
			wid := WindowID{net, e.Channel}
			c.addLine(wid, Line{Kind: LineNotice, Text: twitch.Describe(e)})
			c.markDeleted(wid, func(l Line) bool { return e.TargetMsgID != "" && l.ID == e.TargetMsgID })
		case twitch.UserState:
			c.setRole(WindowID{net, e.Channel}, roleOf(e))
		case twitch.Reconnect:
			c.addLine(status, Line{Kind: LineStatus, Text: twitch.Describe(e)})
		}
	}
}

func (c *Core) target(net, channel string) WindowID {
	if channel == "" {
		return WindowID{net, StatusWindow}
	}
	return WindowID{net, channel}
}

func mentions(text, nick string) bool {
	return nick != "" && strings.Contains(strings.ToLower(text), nick)
}
