package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rostrowicki/girsi/internal/config"
	"github.com/rostrowicki/girsi/internal/twitchauth"
)

func TestConnectRefreshesExpiredToken(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/validate":
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"status":401,"message":"invalid access token"}`))
		case "/oauth2/token":
			r.ParseForm()
			if r.Form.Get("refresh_token") != "r1" {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"status":400,"message":"Invalid refresh token"}`))
				return
			}
			w.Write([]byte(`{"access_token":"a2","refresh_token":"r2"}`))
		}
	}))
	t.Cleanup(api.Close)

	s := newServer(t)
	no := false
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := &config.Config{Path: path, Chatnets: map[string]config.Chatnet{"twitch": {
		Nick: "me", Address: s.ln.Addr().String(), TLS: &no, Token: "oauth:old",
		ClientID: "cid", RefreshToken: "r1",
	}}}
	c := New(cfg, Options{Auth: &twitchauth.Client{BaseURL: api.URL}})
	c.Start(context.Background())
	t.Cleanup(c.Close)
	if err := c.Connect("twitch"); err != nil {
		t.Fatal(err)
	}

	_, r := s.accept(t)
	var pass string
	for i := 0; i < 6 && pass == ""; i++ {
		if l := line(t, r); strings.HasPrefix(l, "PASS ") {
			pass = l
		}
	}
	if pass != "PASS oauth:a2" {
		t.Fatalf("got %q", pass)
	}

	saved, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := saved.Chatnets["twitch"]; n.Token != "a2" && n.Token != "oauth:a2" || n.RefreshToken != "r2" {
		t.Fatalf("tokens not persisted: %+v", n)
	}
	for _, l := range c.Lines(WindowID{"twitch", StatusWindow}) {
		if strings.Contains(l.Text, "a2") || strings.Contains(l.Text, "r2") {
			t.Fatalf("token leaked into window: %q", l.Text)
		}
	}
}

func TestConnectFailsOnRejectedRefresh(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth2/validate" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"status":401,"message":"invalid access token"}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"status":400,"message":"Invalid refresh token"}`))
	}))
	t.Cleanup(api.Close)
	c := New(&config.Config{Chatnets: map[string]config.Chatnet{"twitch": {
		Nick: "me", Address: "127.0.0.1:1", Token: "x", ClientID: "cid", RefreshToken: "bad",
	}}}, Options{Auth: &twitchauth.Client{BaseURL: api.URL}})
	c.Start(context.Background())
	t.Cleanup(c.Close)

	// An ErrAuth failure ends Run without retrying.
	if _, err := c.passFor("twitch")(context.Background()); err == nil || !strings.Contains(err.Error(), "/auth login") {
		t.Fatalf("err = %v", err)
	}
}
