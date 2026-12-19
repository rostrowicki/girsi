// Package helix is a small client for the parts of the Twitch Helix REST API girsi uses (moderation and chat
// settings). Chat itself stays on IRC.
package helix

import (
	"bytes"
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

const DefaultBaseURL = "https://api.twitch.tv/helix"

// APIError is an error response from Helix.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("twitch api: %d %s", e.Status, e.Message) }

// Client calls Helix with a user access token. The token is passed per call so callers can refresh it first.
type Client struct {
	HTTP     *http.Client // default: 15 s timeout
	BaseURL  string       // default: DefaultBaseURL
	ClientID string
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

// do sends one request; body (if any) is JSON-encoded and out (if any) receives the JSON response.
func (c *Client) do(ctx context.Context, token, method, path string, q url.Values, body, out any) error {
	u := c.base() + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimPrefix(token, "oauth:"))
	req.Header.Set("Client-Id", c.ClientID)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 400 {
		var e struct {
			Message string `json:"message"`
		}
		json.Unmarshal(data, &e)
		if e.Message == "" {
			e.Message = http.StatusText(res.StatusCode)
		}
		return &APIError{res.StatusCode, e.Message}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// UserID resolves a login name to the numeric user id.
func (c *Client) UserID(ctx context.Context, token, login string) (string, error) {
	var r struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.do(ctx, token, http.MethodGet, "/users", url.Values{"login": {strings.ToLower(login)}}, nil, &r); err != nil {
		return "", err
	}
	if len(r.Data) == 0 {
		return "", fmt.Errorf("no such Twitch user %q", login)
	}
	return r.Data[0].ID, nil
}

func modQuery(broadcaster, moderator string) url.Values {
	return url.Values{"broadcaster_id": {broadcaster}, "moderator_id": {moderator}}
}

// Ban bans userID, or times them out for durationSec seconds (1..1209600) when durationSec > 0.
func (c *Client) Ban(ctx context.Context, token, broadcaster, moderator, userID string, durationSec int, reason string) error {
	data := map[string]any{"user_id": userID}
	if durationSec > 0 {
		data["duration"] = durationSec
	}
	if reason != "" {
		data["reason"] = reason
	}
	return c.do(ctx, token, http.MethodPost, "/moderation/bans", modQuery(broadcaster, moderator), map[string]any{"data": data}, nil)
}

// Unban lifts a ban or timeout.
func (c *Client) Unban(ctx context.Context, token, broadcaster, moderator, userID string) error {
	q := modQuery(broadcaster, moderator)
	q.Set("user_id", userID)
	return c.do(ctx, token, http.MethodDelete, "/moderation/bans", q, nil, nil)
}

// DeleteMessage removes one message; an empty messageID clears the whole chat.
func (c *Client) DeleteMessage(ctx context.Context, token, broadcaster, moderator, messageID string) error {
	q := modQuery(broadcaster, moderator)
	if messageID != "" {
		q.Set("message_id", messageID)
	}
	return c.do(ctx, token, http.MethodDelete, "/moderation/chat", q, nil, nil)
}

// ChatSettings changes chat modes; only the fields present in patch change (see the Helix reference:
// slow_mode, slow_mode_wait_time, follower_mode, follower_mode_duration, subscriber_mode, emote_mode, unique_chat_mode).
func (c *Client) ChatSettings(ctx context.Context, token, broadcaster, moderator string, patch map[string]any) error {
	return c.do(ctx, token, http.MethodPatch, "/chat/settings", modQuery(broadcaster, moderator), patch, nil)
}

// IsStatus reports whether err is an APIError with the given HTTP status.
func IsStatus(err error, status int) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == status
}
