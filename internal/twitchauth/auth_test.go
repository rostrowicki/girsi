package twitchauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return &Client{BaseURL: ts.URL, PollEvery: 5 * time.Millisecond}
}

func TestValidate(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "OAuth good" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"status":401,"message":"invalid access token"}`))
			return
		}
		w.Write([]byte(`{"client_id":"cid","login":"me","scopes":["chat:read"],"expires_in":3600}`))
	})
	info, err := c.Validate(context.Background(), "good")
	if err != nil || info.Login != "me" || info.ExpiresIn != 3600 {
		t.Fatalf("%+v %v", info, err)
	}
	if _, err := c.Validate(context.Background(), "bad"); !errors.Is(err, ErrInvalidToken) {
		t.Fatal(err)
	}
}

func TestRefresh(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "r1" || r.Form.Get("client_id") != "cid" || r.Form.Has("client_secret") {
			t.Errorf("unexpected form %v", r.Form)
		}
		w.Write([]byte(`{"access_token":"a2","refresh_token":"r2","scope":["chat:read","chat:edit"]}`))
	})
	tok, err := c.Refresh(context.Background(), "cid", "", "r1")
	if err != nil || tok.Access != "a2" || tok.Refresh != "r2" {
		t.Fatalf("%+v %v", tok, err)
	}

	bad := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"status":400,"message":"Invalid refresh token"}`))
	})
	_, err = bad.Refresh(context.Background(), "cid", "", "x")
	var api *APIError
	if !errors.As(err, &api) || api.Message != "Invalid refresh token" {
		t.Fatal(err)
	}
}

func TestDeviceFlowPollsUntilAuthorised(t *testing.T) {
	var polls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch r.URL.Path {
		case "/oauth2/device":
			if r.Form.Get("scopes") != "chat:read chat:edit" {
				t.Errorf("scopes %q", r.Form.Get("scopes"))
			}
			w.Write([]byte(`{"device_code":"dc","user_code":"ABCD","verification_uri":"https://twitch.example/activate","expires_in":60,"interval":1}`))
		case "/oauth2/token":
			if r.Form.Get("device_code") != "dc" {
				t.Errorf("form %v", r.Form)
			}
			if polls.Add(1) < 3 {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"status":400,"message":"authorization_pending"}`))
				return
			}
			w.Write([]byte(`{"access_token":"a","refresh_token":"r","scope":["chat:read"]}`))
		}
	})
	ctx := context.Background()
	dc, err := c.StartDevice(ctx, "cid", DefaultScopes)
	if err != nil || dc.UserCode != "ABCD" {
		t.Fatalf("%+v %v", dc, err)
	}
	tok, err := c.Poll(ctx, "cid", DefaultScopes, dc)
	if err != nil || tok.Access != "a" || polls.Load() != 3 {
		t.Fatalf("%+v %v polls=%d", tok, err, polls.Load())
	}
}

func TestPollStopsOnDenied(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"status":400,"message":"invalid device code"}`))
	})
	if _, err := c.Poll(context.Background(), "cid", DefaultScopes, DeviceCode{DeviceCode: "x", ExpiresIn: 60}); err == nil {
		t.Fatal("expected error")
	}
}
