package conn

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/rostrowicki/girsi/internal/irc"
)

type fakeServer struct {
	ln    net.Listener
	conns chan net.Conn
}

func newFakeServer(t *testing.T) *fakeServer {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{ln: ln, conns: make(chan net.Conn, 8)}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.conns <- c
		}
	}()
	return s
}

func (s *fakeServer) accept(t *testing.T) (net.Conn, *bufio.Reader) {
	select {
	case c := <-s.conns:
		t.Cleanup(func() { c.Close() })
		return c, bufio.NewReader(c)
	case <-time.After(5 * time.Second):
		t.Fatal("no connection")
		return nil, nil
	}
}

func readLine(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	l, err := r.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(l, "\r\n")
}

func startClient(t *testing.T, s *fakeServer, mod func(*Config)) (*Client, <-chan error, <-chan *irc.Message) {
	cfg := Config{Addr: s.ln.Addr().String(), Nick: "me", Pass: "oauth:x", Caps: []string{"twitch.tv/tags", "twitch.tv/commands"},
		Channels: []string{"#Chan"}, MinBackoff: 10 * time.Millisecond}
	if mod != nil {
		mod(&cfg)
	}
	c := New(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	msgs := make(chan *irc.Message, 64)
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, func(m *irc.Message) { msgs <- m }) }()
	return c, done, msgs
}

func TestRegisterPingJoinAndReconnect(t *testing.T) {
	s := newFakeServer(t)
	_, _, msgs := startClient(t, s, nil)

	c1, r1 := s.accept(t)
	for _, want := range []string{"CAP REQ :twitch.tv/tags twitch.tv/commands", "PASS oauth:x", "NICK me"} {
		if got := readLine(t, r1); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	c1.Write([]byte("PING :tmi.twitch.tv\r\n:tmi.twitch.tv 001 me :Welcome\r\n"))
	if got := readLine(t, r1); got != "PONG :tmi.twitch.tv" {
		t.Fatal(got)
	}
	if got := readLine(t, r1); got != "JOIN #chan" {
		t.Fatal(got)
	}

	c1.Write([]byte(":tmi.twitch.tv RECONNECT\r\n"))
	c2, r2 := s.accept(t)
	for i := 0; i < 3; i++ {
		readLine(t, r2)
	}
	c2.Write([]byte(":tmi.twitch.tv 001 me :Welcome\r\n"))
	if got := readLine(t, r2); got != "JOIN #chan" {
		t.Fatalf("channel not rejoined: %q", got)
	}
	var sawReconnect bool
	for len(msgs) > 0 {
		if (<-msgs).Command == "RECONNECT" {
			sawReconnect = true
		}
	}
	if !sawReconnect {
		t.Fatal("RECONNECT not delivered to handler")
	}
}

func TestAuthFailureStopsRun(t *testing.T) {
	s := newFakeServer(t)
	_, done, _ := startClient(t, s, nil)
	c, r := s.accept(t)
	for i := 0; i < 3; i++ {
		readLine(t, r)
	}
	c.Write([]byte(":tmi.twitch.tv NOTICE * :Login authentication failed\r\n"))
	select {
	case err := <-done:
		if !errors.Is(err, ErrAuth) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestReconnectAfterDrop(t *testing.T) {
	s := newFakeServer(t)
	startClient(t, s, nil)
	c1, _ := s.accept(t)
	c1.Close()
	s.accept(t)
}

func TestLimiter(t *testing.T) {
	l := newLimiter(2, 100*time.Millisecond)
	start := time.Now()
	for i := 0; i < 3; i++ {
		if err := l.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 90*time.Millisecond {
		t.Fatalf("third event not delayed: %s", d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l2 := newLimiter(1, time.Hour)
	l2.Wait(context.Background())
	if l2.Wait(ctx) == nil {
		t.Fatal("expected ctx error")
	}
}

func TestSayRejectsInjectedLines(t *testing.T) {
	s := newFakeServer(t)
	c, _, _ := startClient(t, s, nil)
	_, r := s.accept(t)
	for i := 0; i < 3; i++ {
		readLine(t, r)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := c.Say(context.Background(), "#chan", "a\r\nQUIT")
		if err != nil && strings.Contains(err.Error(), "CR/LF") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected CR/LF rejection, got %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
