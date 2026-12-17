package core

import (
	"bufio"
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rostrowicki/girsi/internal/config"
)

type server struct {
	ln net.Listener
}

func newServer(t *testing.T) *server {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return &server{ln}
}

func (s *server) accept(t *testing.T) (net.Conn, *bufio.Reader) {
	t.Helper()
	ln := s.ln.(*net.TCPListener)
	ln.SetDeadline(time.Now().Add(5 * time.Second))
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c, bufio.NewReader(c)
}

func line(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	l, err := r.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(l, "\r\n")
}

func newCore(t *testing.T, s *server, channels ...string) *Core {
	no := false
	cfg := &config.Config{Chatnets: map[string]config.Chatnet{"twitch": {
		Nick: "me", Address: s.ln.Addr().String(), TLS: &no, Token: "oauth:x", Channels: channels,
	}}}
	c := New(cfg, Options{})
	c.Start(context.Background())
	t.Cleanup(c.Close)
	return c
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestChatFlowAndCommands(t *testing.T) {
	s := newServer(t)
	c := newCore(t, s, "#chan")
	id := WindowID{"twitch", "#chan"}

	if err := c.Connect("twitch"); err != nil {
		t.Fatal(err)
	}
	conn, r := s.accept(t)
	for i := 0; i < 3; i++ { // CAP, PASS, NICK
		line(t, r)
	}
	conn.Write([]byte(":tmi.twitch.tv 001 me :Welcome\r\n"))
	if got := line(t, r); got != "JOIN #chan" {
		t.Fatal(got)
	}

	conn.Write([]byte("@display-name=Bob;badges=moderator/1 :bob!bob@bob.tmi.twitch.tv PRIVMSG #chan :hey ME, hello\r\n"))
	waitFor(t, "chat line", func() bool { return len(c.Lines(id)) == 1 })
	l := c.Lines(id)[0]
	if l.Nick != "Bob" || !l.Highlight || l.Plain() != "<@Bob> hey ME, hello" {
		t.Fatalf("%+v %q", l, l.Plain())
	}
	for _, w := range c.Windows() {
		if w.ID == id && (w.Unread != 1 || w.Highlights != 1) {
			t.Fatalf("%+v", w)
		}
	}
	c.MarkRead(id)

	ctx := context.Background()
	if err := c.Exec(ctx, id, "hello there"); err != nil {
		t.Fatal(err)
	}
	if got := line(t, r); got != "PRIVMSG #chan :hello there" {
		t.Fatal(got)
	}
	if err := c.Exec(ctx, id, "/me waves"); err != nil {
		t.Fatal(err)
	}
	if got := line(t, r); got != "PRIVMSG #chan :\x01ACTION waves\x01" {
		t.Fatalf("%q", got)
	}
	if err := c.Exec(ctx, id, "/join Other"); err != nil {
		t.Fatal(err)
	}
	if got := line(t, r); got != "JOIN #other" {
		t.Fatal(got)
	}
	if err := c.Exec(ctx, id, "/part #other"); err != nil {
		t.Fatal(err)
	}
	if got := line(t, r); got != "PART #other" {
		t.Fatal(got)
	}
	if err := c.Exec(ctx, id, "//shrug"); err != nil {
		t.Fatal(err)
	}
	if got := line(t, r); got != "PRIVMSG #chan /shrug" {
		t.Fatal(got)
	}

	lines := c.Lines(id)
	if last := lines[len(lines)-1]; last.Kind != LineOwn || last.Text != "/shrug" {
		t.Fatalf("%+v", last)
	}
	for _, w := range c.Windows() {
		if w.ID == id && w.Unread != 0 {
			t.Fatalf("own lines must not count as unread: %+v", w)
		}
		if w.ID.Name == "#other" {
			t.Fatal("parted window still listed")
		}
	}
}

func TestSetConfigPersistsAndAutoconnects(t *testing.T) {
	s := newServer(t)
	no := false
	path := filepath.Join(t.TempDir(), "config.toml")
	if _, err := config.EnsureFile(path); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load(path)
	n := cfg.Chatnets["twitch"]
	n.Address, n.TLS = s.ln.Addr().String(), &no
	cfg.Chatnets["twitch"] = n
	c := New(cfg, Options{})
	c.Start(context.Background())
	t.Cleanup(c.Close)

	status := WindowID{"twitch", StatusWindow}
	if err := c.Exec(context.Background(), status, "/connect"); err == nil || !strings.Contains(err.Error(), "/set twitch.nick") {
		t.Fatalf("want nick hint, got %v", err)
	}
	if err := c.Exec(context.Background(), status, "/set nick Me"); err != nil {
		t.Fatal(err)
	}
	if err := c.Exec(context.Background(), status, "/connect"); err == nil || !strings.Contains(err.Error(), "/token") {
		t.Fatalf("want token hint, got %v", err)
	}
	if err := c.Exec(context.Background(), status, "/token oauth:sekret"); err != nil {
		t.Fatal(err)
	}
	conn, r := s.accept(t) // setting the token completed the setup and autoconnected
	_ = conn
	var seen []string
	for len(seen) < 3 {
		seen = append(seen, line(t, r))
	}
	if !strings.Contains(strings.Join(seen, "|"), "PASS oauth:sekret") || !strings.Contains(strings.Join(seen, "|"), "NICK me") {
		t.Fatal(seen)
	}

	saved, err := config.Load(path)
	if err != nil || saved.Chatnets["twitch"].Nick != "me" || saved.Chatnets["twitch"].ResolveToken() != "oauth:sekret" {
		t.Fatalf("%+v %v", saved, err)
	}
	for _, l := range c.Lines(status) {
		if strings.Contains(l.Text, "sekret") {
			t.Fatalf("token leaked into window: %q", l.Text)
		}
	}
	if v := c.ConfigView(); !v.Chatnets[0].TokenSet {
		t.Fatalf("%+v", v)
	}
	if strings.Contains(strings.Join(c.ConfigLines(), "\n"), "sekret") {
		t.Fatal("ConfigLines leaked the token")
	}
}

func TestKeysCommand(t *testing.T) {
	c := New(&config.Config{Chatnets: map[string]config.Chatnet{"twitch": {Nick: "me"}}}, Options{})
	id := WindowID{"twitch", StatusWindow}
	if err := c.Exec(context.Background(), id, "/keys"); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range c.Lines(id) {
		out = append(out, l.Text)
	}
	if got := strings.Join(out, "\n"); !strings.Contains(got, "Ctrl+N") || !strings.Contains(got, "Alt+1") {
		t.Fatal(got)
	}
}

func TestExecErrors(t *testing.T) {
	s := newServer(t)
	c := newCore(t, s, "#chan")
	ctx := context.Background()
	id := WindowID{"twitch", "#chan"}
	_ = c.Connect("twitch") // may or may not have connected yet; error cases below don't depend on it

	for in, want := range map[string]string{
		"/bogus":        "unknown command",
		"/msg":          "usage",
		"/join":         "usage",
		"/raw":          "usage",
		"/join bad,one": "invalid channel",
	} {
		if err := c.Exec(ctx, id, in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", in, err)
		}
	}
	if err := c.Exec(ctx, WindowID{"twitch", StatusWindow}, "hi"); err == nil || !strings.Contains(err.Error(), "no channel") {
		t.Fatal(err)
	}
}

func TestNotConnectedAndQuit(t *testing.T) {
	cfg := &config.Config{Chatnets: map[string]config.Chatnet{"twitch": {Nick: "me", Address: "127.0.0.1:1", Token: "x"}}}
	c := New(cfg, Options{})
	id := WindowID{"twitch", "#c"}
	if err := c.Exec(context.Background(), id, "hi"); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatal(err)
	}
	if err := c.Exec(context.Background(), id, "/quit"); !errors.Is(err, ErrQuit) {
		t.Fatal(err)
	}
	// /join while disconnected only registers the window.
	if err := c.Exec(context.Background(), id, "/join #c"); err != nil {
		t.Fatal(err)
	}
	if len(c.Lines(id)) == 0 { // the "not connected" error line from the first Exec
		t.Fatal("expected error line logged to window")
	}
}

func TestScrollbackCap(t *testing.T) {
	c := New(&config.Config{Chatnets: map[string]config.Chatnet{}}, Options{})
	id := WindowID{"n", "#c"}
	for i := 0; i < scrollback+50; i++ {
		c.addLine(id, Line{Text: "x"})
	}
	if n := len(c.Lines(id)); n != scrollback {
		t.Fatal(n)
	}
}
