// Package twitchauth talks to Twitch's OAuth endpoints (id.twitch.tv): token validation, refresh and the
// device-code grant used for login without a browser redirect (public client type).
package twitchauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://id.twitch.tv"
	deviceGrant    = "urn:ietf:params:oauth:grant-type:device_code"
)

// DefaultScopes are what girsi needs to read and write chat.
var DefaultScopes = []string{"chat:read", "chat:edit"}

// ModScopes additionally allow the Helix moderation commands (/ban, /timeout, /unban, /clear, /delete and the chat modes).
var ModScopes = append(append([]string{}, DefaultScopes...), "moderator:manage:banned_users", "moderator:manage:chat_messages", "moderator:manage:chat_settings")

// FullScopes add announcements, shoutouts, raids, channel title/category and whispers.
var FullScopes = append(append([]string{}, ModScopes...), "moderator:manage:announcements", "moderator:manage:shoutouts",
	"channel:manage:raids", "channel:manage:broadcast", "user:manage:whispers")

// ScopesFor returns the scopes of a login mode: "" or "chat" for chat only, "mod" for chat plus moderation,
// "full" for everything girsi can do.
func ScopesFor(mode string) ([]string, error) {
	switch strings.ToLower(mode) {
	case "", "chat":
		return DefaultScopes, nil
	case "mod":
		return ModScopes, nil
	case "full":
		return FullScopes, nil
	}
	return nil, fmt.Errorf("unknown login mode %q (chat, mod or full)", mode)
}

// APIError is an error response from Twitch (HTTP 4xx). It means the request was understood and
// rejected, as opposed to a network failure.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("twitch auth: %d %s", e.Status, e.Message) }

// ErrInvalidToken is returned by Validate for an expired or revoked access token.
var ErrInvalidToken = errors.New("twitch auth: access token is invalid or expired")

type Client struct {
	HTTP    *http.Client // default: 15 s timeout
	BaseURL string       // default: DefaultBaseURL

	PollEvery time.Duration // overrides the device-code polling interval (tests)
}

type Info struct {
	ClientID  string   `json:"client_id"`
	Login     string   `json:"login"`
	Scopes    []string `json:"scopes"`
	UserID    string   `json:"user_id"`
	ExpiresIn int      `json:"expires_in"` // seconds; 0 means it does not expire
}

type Token struct {
	Access  string   `json:"access_token"`
	Refresh string   `json:"refresh_token"`
	Scopes  []string `json:"scope"`
}

type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *Client) do(req *http.Request, out any) error {
	res, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 400 && res.StatusCode < 500 {
		var e struct {
			Message string `json:"message"`
		}
		json.Unmarshal(body, &e)
		if e.Message == "" {
			e.Message = http.StatusText(res.StatusCode)
		}
		return &APIError{res.StatusCode, e.Message}
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("twitch auth: unexpected status %d", res.StatusCode)
	}
	return json.Unmarshal(body, out)
}

func (c *Client) post(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req, out)
}

// Validate checks an access token (without the "oauth:" prefix).
func (c *Client) Validate(ctx context.Context, access string) (Info, error) {
	var info Info
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/oauth2/validate", nil)
	if err != nil {
		return info, err
	}
	req.Header.Set("Authorization", "OAuth "+access)
	err = c.do(req, &info)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusUnauthorized {
		return info, ErrInvalidToken
	}
	return info, err
}

// Refresh exchanges a refresh token for a new access/refresh pair. The old refresh token is invalidated
// by Twitch, so the result must be stored. clientSecret may be empty for public clients.
func (c *Client) Refresh(ctx context.Context, clientID, clientSecret, refresh string) (Token, error) {
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {clientID}}
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	var t Token
	if err := c.post(ctx, "/oauth2/token", form, &t); err != nil {
		return Token{}, err
	}
	if t.Access == "" {
		return Token{}, errors.New("twitch auth: response without access token")
	}
	return t, nil
}

// StartDevice begins the device-code grant. Show VerificationURI and UserCode to the user, then call Poll.
func (c *Client) StartDevice(ctx context.Context, clientID string, scopes []string) (DeviceCode, error) {
	var dc DeviceCode
	err := c.post(ctx, "/oauth2/device", url.Values{"client_id": {clientID}, "scopes": {strings.Join(scopes, " ")}}, &dc)
	if err == nil && dc.DeviceCode == "" {
		err = errors.New("twitch auth: response without device code")
	}
	return dc, err
}

// Poll waits until the user authorised the device code, it expired or ctx ends.
func (c *Client) Poll(ctx context.Context, clientID string, scopes []string, dc DeviceCode) (Token, error) {
	interval := time.Duration(dc.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if c.PollEvery > 0 {
		interval = c.PollEvery
	}
	deadline := time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	if dc.ExpiresIn <= 0 {
		deadline = time.Now().Add(15 * time.Minute)
	}
	form := url.Values{"client_id": {clientID}, "scopes": {strings.Join(scopes, " ")}, "device_code": {dc.DeviceCode}, "grant_type": {deviceGrant}}
	for {
		select {
		case <-ctx.Done():
			return Token{}, ctx.Err()
		case <-time.After(interval):
		}
		if time.Now().After(deadline) {
			return Token{}, errors.New("twitch auth: the code expired before it was authorised")
		}
		var t Token
		err := c.post(ctx, "/oauth2/token", form, &t)
		if err == nil {
			if t.Access == "" {
				return Token{}, errors.New("twitch auth: response without access token")
			}
			return t, nil
		}
		var api *APIError
		if !errors.As(err, &api) {
			continue // transient network problem: keep polling until the code expires
		}
		switch api.Message {
		case "authorization_pending":
		case "slow_down":
			interval += 5 * time.Second
		default:
			return Token{}, err
		}
	}
}
