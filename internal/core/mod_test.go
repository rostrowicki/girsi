package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rostrowicki/girsi/internal/config"
	"github.com/rostrowicki/girsi/internal/helix"
	"github.com/rostrowicki/girsi/internal/twitchauth"
)

type modEnv struct {
	c    *Core
	mu   sync.Mutex
	reqs []string
}

func newModEnv(t *testing.T, scopes ...string) *modEnv {
	t.Helper()
	e := &modEnv{}
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"client_id": "cid", "login": "me", "user_id": "100", "scopes": scopes, "expires_in": 7200})
	}))
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		e.mu.Lock()
		e.reqs = append(e.reqs, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+string(b))
		e.mu.Unlock()
		switch r.URL.Path {
		case "/users":
			io.WriteString(w, `{"data":[{"id":"`+strings.ToUpper(r.URL.Query().Get("login"))+`ID"}]}`)
		case "/streams":
			io.WriteString(w, `{"data":[{"title":"Live!","game_name":"Chess","viewer_count":7,"started_at":"2026-01-01T00:00:00Z"}]}`)
		case "/channels":
			if r.Method == http.MethodGet {
				io.WriteString(w, `{"data":[{"title":"Old title","game_name":"Go"}]}`)
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		case "/search/categories":
			io.WriteString(w, `{"data":[{"id":"1","name":"Chess Boxing"},{"id":"2","name":"Chess"}]}`)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(auth.Close)
	t.Cleanup(api.Close)
	cfg := &config.Config{Path: filepath.Join(t.TempDir(), "config.toml"), Chatnets: map[string]config.Chatnet{"twitch": {
		Nick: "me", Token: "oauth:tok", ClientID: "cid",
	}}}
	e.c = New(cfg, Options{Auth: &twitchauth.Client{BaseURL: auth.URL}, Helix: &helix.Client{BaseURL: api.URL}})
	e.c.window(WindowID{"twitch", "#chan"}, true)
	return e
}

func (e *modEnv) last() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.reqs) == 0 {
		return ""
	}
	return e.reqs[len(e.reqs)-1]
}

func TestModCommandsCallHelix(t *testing.T) {
	e := newModEnv(t, scopeBans, scopeChat, scopeModes)
	id := WindowID{"twitch", "#chan"}
	ctx := context.Background()
	e.c.addLine(id, Line{Time: time.Now(), Kind: LineChat, Nick: "Troll", Text: "x", ID: "m-1"})

	cases := []struct{ in, want string }{
		{"/timeout @Troll 5m spam", `POST /moderation/bans?broadcaster_id=CHANID&moderator_id=100 {"data":{"duration":300,"reason":"spam","user_id":"TROLLID"}}`},
		{"/ban troll", `POST /moderation/bans?broadcaster_id=CHANID&moderator_id=100 {"data":{"user_id":"TROLLID"}}`},
		{"/unban troll", `DELETE /moderation/bans?broadcaster_id=CHANID&moderator_id=100&user_id=TROLLID `},
		{"/delete troll", `DELETE /moderation/chat?broadcaster_id=CHANID&message_id=m-1&moderator_id=100 `},
		{"/clear", `DELETE /moderation/chat?broadcaster_id=CHANID&moderator_id=100 `},
		{"/slow 20", `PATCH /chat/settings?broadcaster_id=CHANID&moderator_id=100 {"slow_mode":true,"slow_mode_wait_time":20}`},
		{"/emoteonly off", `PATCH /chat/settings?broadcaster_id=CHANID&moderator_id=100 {"emote_mode":false}`},
	}
	for _, tc := range cases {
		if err := e.c.Exec(ctx, id, tc.in); err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		if got := e.last(); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.in, got, tc.want)
		}
	}
}

func TestModCommandNeedsScope(t *testing.T) {
	e := newModEnv(t, "chat:read", "chat:edit")
	err := e.c.Exec(context.Background(), WindowID{"twitch", "#chan"}, "/ban troll")
	if err == nil || !strings.Contains(err.Error(), "/auth login mod") {
		t.Fatalf("err = %v", err)
	}
	if e.last() != "" {
		t.Fatalf("unexpected request %s", e.last())
	}
}

func TestChannelCommandsCallHelix(t *testing.T) {
	e := newModEnv(t, scopeAnnounce, scopeShoutout, scopeRaid, scopeBroadcast, scopeWhisper)
	own := WindowID{"twitch", "#me"}
	e.c.window(own, true)
	other := WindowID{"twitch", "#chan"}
	ctx := context.Background()

	cases := []struct {
		id       WindowID
		in, want string
	}{
		{other, "/announce green hello all", `POST /chat/announcements?broadcaster_id=CHANID&moderator_id=100 {"color":"green","message":"hello all"}`},
		{other, "/announce hi", `POST /chat/announcements?broadcaster_id=CHANID&moderator_id=100 {"message":"hi"}`},
		{other, "/shoutout @Pal", `POST /chat/shoutouts?from_broadcaster_id=CHANID&moderator_id=100&to_broadcaster_id=PALID `},
		{own, "/raid pal", `POST /raids?from_broadcaster_id=MEID&to_broadcaster_id=PALID `},
		{own, "/unraid", `DELETE /raids?broadcaster_id=MEID `},
		{other, "/title New title", `PATCH /channels?broadcaster_id=CHANID {"title":"New title"}`},
		{other, "/game chess", `PATCH /channels?broadcaster_id=CHANID {"game_id":"2"}`},
		{WindowID{"twitch", StatusWindow}, "/w pal hi there", `POST /whispers?from_user_id=100&to_user_id=PALID {"message":"hi there"}`},
	}
	for _, tc := range cases {
		if err := e.c.Exec(ctx, tc.id, tc.in); err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		if got := e.last(); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.in, got, tc.want)
		}
	}
	if err := e.c.Exec(ctx, other, "/raid pal"); err == nil || !strings.Contains(err.Error(), "own channel") {
		t.Errorf("raid from a foreign channel: %v", err)
	}
	if err := e.c.Exec(ctx, other, "/stream"); err != nil || !strings.Contains(lastStatus(e.c, other), "7 viewers") {
		t.Errorf("/stream: %v %q", err, lastStatus(e.c, other))
	}
	if err := e.c.Exec(ctx, other, "/title"); err != nil || lastStatus(e.c, other) != "title: Old title" {
		t.Errorf("/title: %v %q", err, lastStatus(e.c, other))
	}
}

func TestFullScopeHintForNewCommands(t *testing.T) {
	e := newModEnv(t, scopeBans, scopeChat, scopeModes)
	err := e.c.Exec(context.Background(), WindowID{"twitch", "#chan"}, "/announce hi")
	if err == nil || !strings.Contains(err.Error(), "/auth login full") {
		t.Fatalf("err = %v", err)
	}
}

func lastStatus(c *Core, id WindowID) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.window(id, false)
	return w.lines[len(w.lines)-1].Text
}

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{"600": 600 * time.Second, "10m": 10 * time.Minute, "1d": 24 * time.Hour, "2w": 14 * 24 * time.Hour} {
		if got, err := parseDuration(in); err != nil || got != want {
			t.Errorf("%s = %v, %v", in, got, err)
		}
	}
	if _, err := parseDuration("soon"); err == nil {
		t.Error("expected error")
	}
}
