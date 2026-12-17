// Package conn manages a resilient IRC connection: TLS, CAP negotiation,
// authentication, PING/PONG, client-side rate limiting and reconnect with backoff.
package conn

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/rostrowicki/girsi/internal/irc"
)

// ErrAuth is returned by Run when the server rejects the credentials; no retry is attempted.
var ErrAuth = errors.New("conn: authentication failed")

var errReconnect = errors.New("conn: server requested reconnect")

type Config struct {
	Addr string // host:port
	TLS  bool   // wrap connection in TLS
	Nick string
	Pass string // sent as PASS, e.g. "oauth:..."
	// PassFunc, if set, supplies the PASS value before every connection attempt (token refresh).
	// An error wrapping ErrAuth stops Run; any other error is retried with backoff.
	PassFunc func(ctx context.Context) (string, error)
	Caps     []string // capabilities to request, e.g. twitch.tv/tags
	Channels []string // joined after welcome and again after every reconnect

	RateLimit  int // messages per RateWindow; default 20 per 30s
	RateWindow time.Duration
	MinBackoff time.Duration // default 1s
	MaxBackoff time.Duration // default 60s
	ReadIdle   time.Duration // reconnect if nothing is received; default 6m

	// Dial overrides the network dialer (tests).
	Dial func(ctx context.Context, addr string) (net.Conn, error)
	// Logf receives connection state diagnostics; may be nil.
	Logf func(format string, args ...any)
}

type Client struct {
	cfg Config
	lim *limiter

	mu       sync.Mutex
	conn     net.Conn
	channels map[string]struct{}
}

func New(cfg Config) *Client {
	if cfg.RateLimit <= 0 {
		cfg.RateLimit = 20
	}
	if cfg.RateWindow <= 0 {
		cfg.RateWindow = 30 * time.Second
	}
	if cfg.MinBackoff <= 0 {
		cfg.MinBackoff = time.Second
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = time.Minute
	}
	if cfg.ReadIdle <= 0 {
		cfg.ReadIdle = 6 * time.Minute
	}
	c := &Client{cfg: cfg, lim: newLimiter(cfg.RateLimit, cfg.RateWindow), channels: map[string]struct{}{}}
	for _, ch := range cfg.Channels {
		c.channels[strings.ToLower(ch)] = struct{}{}
	}
	return c
}

func (c *Client) logf(format string, args ...any) {
	if c.cfg.Logf != nil {
		c.cfg.Logf(format, args...)
	}
}

// Run connects and delivers every received message to handle until ctx is
// cancelled or authentication fails. Connection errors trigger reconnects with
// exponential backoff. handle is called from a single goroutine.
func (c *Client) Run(ctx context.Context, handle func(*irc.Message)) error {
	backoff := c.cfg.MinBackoff
	for {
		start := time.Now()
		err := c.session(ctx, handle)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrAuth) {
			return err
		}
		if time.Since(start) > 30*time.Second || errors.Is(err, errReconnect) {
			backoff = c.cfg.MinBackoff
		}
		c.logf("disconnected: %v; reconnecting in %s", err, backoff)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff *= 2; backoff > c.cfg.MaxBackoff {
			backoff = c.cfg.MaxBackoff
		}
	}
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	if c.cfg.Dial != nil {
		return c.cfg.Dial(ctx, c.cfg.Addr)
	}
	d := &net.Dialer{Timeout: 15 * time.Second}
	if c.cfg.TLS {
		td := &tls.Dialer{NetDialer: d}
		return td.DialContext(ctx, "tcp", c.cfg.Addr)
	}
	return d.DialContext(ctx, "tcp", c.cfg.Addr)
}

func (c *Client) session(ctx context.Context, handle func(*irc.Message)) error {
	pass := c.cfg.Pass
	if c.cfg.PassFunc != nil {
		p, err := c.cfg.PassFunc(ctx)
		if err != nil {
			return err
		}
		pass = p
	}
	nc, err := c.dial(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.conn = nc
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.conn = nil
		c.mu.Unlock()
		nc.Close()
	}()
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer stop()
	c.logf("connected to %s", c.cfg.Addr)

	// Registration lines are few and sent before any rate-limited traffic.
	if len(c.cfg.Caps) > 0 {
		c.writeRaw("CAP REQ :" + strings.Join(c.cfg.Caps, " "))
	}
	if pass != "" {
		c.writeRaw("PASS " + pass)
	}
	c.writeRaw("NICK " + c.cfg.Nick)

	sc := bufio.NewScanner(nc)
	sc.Buffer(make([]byte, 0, 4096), 64*1024)
	for {
		nc.SetReadDeadline(time.Now().Add(c.cfg.ReadIdle))
		if !sc.Scan() {
			if err := sc.Err(); err != nil {
				return err
			}
			return errors.New("connection closed by server")
		}
		m, err := irc.Parse(sc.Text())
		if err != nil {
			continue
		}
		switch m.Command {
		case "PING":
			c.writeRaw("PONG :" + m.Trailing())
		case "001":
			c.joinAll(ctx)
		case "RECONNECT":
			handle(m)
			return errReconnect
		case "NOTICE":
			if strings.Contains(strings.ToLower(m.Trailing()), "login authentication failed") ||
				strings.Contains(strings.ToLower(m.Trailing()), "improperly formatted auth") {
				handle(m)
				return ErrAuth
			}
		}
		handle(m)
	}
}

func (c *Client) joinAll(ctx context.Context) {
	c.mu.Lock()
	chans := make([]string, 0, len(c.channels))
	for ch := range c.channels {
		chans = append(chans, ch)
	}
	c.mu.Unlock()
	// Run asynchronously so the read loop keeps answering PING while the limiter waits.
	go func() {
		for _, ch := range chans {
			if c.Send(ctx, "JOIN "+ch) != nil {
				return
			}
		}
	}()
}

func (c *Client) writeRaw(line string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return errors.New("conn: not connected")
	}
	if strings.ContainsAny(line, "\r\n") {
		return errors.New("conn: line contains CR/LF")
	}
	c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := fmt.Fprintf(c.conn, "%s\r\n", line)
	return err
}

// Send writes a raw IRC line, waiting for the rate limiter first.
func (c *Client) Send(ctx context.Context, line string) error {
	if err := c.lim.Wait(ctx); err != nil {
		return err
	}
	return c.writeRaw(line)
}

// Join joins a channel now (if connected) and remembers it for reconnects.
func (c *Client) Join(ctx context.Context, channel string) error {
	channel = strings.ToLower(channel)
	c.mu.Lock()
	c.channels[channel] = struct{}{}
	c.mu.Unlock()
	return c.Send(ctx, "JOIN "+channel)
}

// Part leaves a channel and forgets it.
func (c *Client) Part(ctx context.Context, channel string) error {
	channel = strings.ToLower(channel)
	c.mu.Lock()
	delete(c.channels, channel)
	c.mu.Unlock()
	return c.Send(ctx, "PART "+channel)
}

// Say sends a PRIVMSG.
func (c *Client) Say(ctx context.Context, target, text string) error {
	return c.Send(ctx, (&irc.Message{Command: "PRIVMSG", Params: []string{target, text}}).String())
}
