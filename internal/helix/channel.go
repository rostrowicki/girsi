package helix

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Announce posts a highlighted chat announcement; color is primary, blue, green, orange, purple or empty.
func (c *Client) Announce(ctx context.Context, token, broadcaster, moderator, message, color string) error {
	body := map[string]any{"message": message}
	if color != "" && color != "primary" {
		body["color"] = color
	}
	return c.do(ctx, token, http.MethodPost, "/chat/announcements", modQuery(broadcaster, moderator), body, nil)
}

// Shoutout sends an official shoutout from the channel to another broadcaster.
func (c *Client) Shoutout(ctx context.Context, token, from, to, moderator string) error {
	q := url.Values{"from_broadcaster_id": {from}, "to_broadcaster_id": {to}, "moderator_id": {moderator}}
	return c.do(ctx, token, http.MethodPost, "/chat/shoutouts", q, nil, nil)
}

// Raid starts a raid; it only works for the broadcaster's own channel.
func (c *Client) Raid(ctx context.Context, token, from, to string) error {
	q := url.Values{"from_broadcaster_id": {from}, "to_broadcaster_id": {to}}
	return c.do(ctx, token, http.MethodPost, "/raids", q, nil, nil)
}

// CancelRaid cancels a pending raid.
func (c *Client) CancelRaid(ctx context.Context, token, broadcaster string) error {
	return c.do(ctx, token, http.MethodDelete, "/raids", url.Values{"broadcaster_id": {broadcaster}}, nil, nil)
}

// Whisper sends a private message.
func (c *Client) Whisper(ctx context.Context, token, from, to, message string) error {
	q := url.Values{"from_user_id": {from}, "to_user_id": {to}}
	return c.do(ctx, token, http.MethodPost, "/whispers", q, map[string]any{"message": message}, nil)
}

// Stream is a live broadcast.
type Stream struct {
	Title     string    `json:"title"`
	GameName  string    `json:"game_name"`
	Viewers   int       `json:"viewer_count"`
	StartedAt time.Time `json:"started_at"`
}

// Stream returns the live stream of a channel, or nil when it is offline.
func (c *Client) Stream(ctx context.Context, token, login string) (*Stream, error) {
	var r struct {
		Data []Stream `json:"data"`
	}
	if err := c.do(ctx, token, http.MethodGet, "/streams", url.Values{"user_login": {strings.ToLower(login)}}, nil, &r); err != nil {
		return nil, err
	}
	if len(r.Data) == 0 {
		return nil, nil
	}
	return &r.Data[0], nil
}

// Channel is the stored (not live) channel information.
type Channel struct {
	Title    string `json:"title"`
	GameName string `json:"game_name"`
}

func (c *Client) Channel(ctx context.Context, token, broadcaster string) (Channel, error) {
	var r struct {
		Data []Channel `json:"data"`
	}
	if err := c.do(ctx, token, http.MethodGet, "/channels", url.Values{"broadcaster_id": {broadcaster}}, nil, &r); err != nil {
		return Channel{}, err
	}
	if len(r.Data) == 0 {
		return Channel{}, &APIError{Status: http.StatusNotFound, Message: "channel not found"}
	}
	return r.Data[0], nil
}

// SetChannel updates the title and/or category (set the keys "title" and "game_id" in patch).
func (c *Client) SetChannel(ctx context.Context, token, broadcaster string, patch map[string]any) error {
	return c.do(ctx, token, http.MethodPatch, "/channels", url.Values{"broadcaster_id": {broadcaster}}, patch, nil)
}

// Category finds a game/category by name: an exact (case-insensitive) match wins, otherwise the first search hit.
func (c *Client) Category(ctx context.Context, token, name string) (id, found string, err error) {
	var r struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err = c.do(ctx, token, http.MethodGet, "/search/categories", url.Values{"query": {name}, "first": {"10"}}, nil, &r); err != nil {
		return "", "", err
	}
	if len(r.Data) == 0 {
		return "", "", &APIError{Status: http.StatusNotFound, Message: "no category matches " + name}
	}
	for _, d := range r.Data {
		if strings.EqualFold(d.Name, name) {
			return d.ID, d.Name, nil
		}
	}
	return r.Data[0].ID, r.Data[0].Name, nil
}
