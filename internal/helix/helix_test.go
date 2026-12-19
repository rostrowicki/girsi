package helix

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestsCarryAuthAndBody(t *testing.T) {
	var method, path, query, auth, cid, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		auth, cid = r.Header.Get("Authorization"), r.Header.Get("Client-Id")
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"data":[{"id":"42"}]}`)
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, ClientID: "cid"}
	ctx := context.Background()

	if id, err := c.UserID(ctx, "oauth:tok", "Bob"); err != nil || id != "42" {
		t.Fatalf("UserID = %q, %v", id, err)
	}
	if method != "GET" || path != "/users" || query != "login=bob" || auth != "Bearer tok" || cid != "cid" {
		t.Fatalf("users request: %s %s?%s auth=%q cid=%q", method, path, query, auth, cid)
	}

	if err := c.Ban(ctx, "tok", "b1", "m1", "u1", 600, "spam"); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Data map[string]any `json:"data"`
	}
	json.Unmarshal([]byte(body), &got)
	if method != "POST" || path != "/moderation/bans" || query != "broadcaster_id=b1&moderator_id=m1" ||
		got.Data["user_id"] != "u1" || got.Data["duration"] != float64(600) || got.Data["reason"] != "spam" {
		t.Fatalf("ban: %s %s?%s %s", method, path, query, body)
	}

	if err := c.Unban(ctx, "tok", "b1", "m1", "u1"); err != nil || method != "DELETE" || query != "broadcaster_id=b1&moderator_id=m1&user_id=u1" {
		t.Fatalf("unban: %v %s %s", err, method, query)
	}
	if err := c.DeleteMessage(ctx, "tok", "b1", "m1", ""); err != nil || path != "/moderation/chat" || query != "broadcaster_id=b1&moderator_id=m1" {
		t.Fatalf("clear: %v %s?%s", err, path, query)
	}
	if err := c.ChatSettings(ctx, "tok", "b1", "m1", map[string]any{"slow_mode": true, "slow_mode_wait_time": 30}); err != nil ||
		method != "PATCH" || path != "/chat/settings" {
		t.Fatalf("settings: %v %s %s", err, method, path)
	}
}

func TestAPIErrorCarriesStatusAndMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"message":"The user in moderator_id is not a moderator"}`)
	}))
	defer srv.Close()
	err := (&Client{BaseURL: srv.URL}).Unban(context.Background(), "t", "b", "m", "u")
	if !IsStatus(err, 403) || err.Error() != "twitch api: 403 The user in moderator_id is not a moderator" {
		t.Fatalf("err = %v", err)
	}
}
