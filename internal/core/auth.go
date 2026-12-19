package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rostrowicki/girsi/internal/conn"
	"github.com/rostrowicki/girsi/internal/twitchauth"
)

func (c *Core) authClient() *twitchauth.Client {
	if c.opts.Auth != nil {
		return c.opts.Auth
	}
	return &twitchauth.Client{}
}

func (c *Core) status(id WindowID, format string, args ...any) {
	c.addLine(id, Line{Kind: LineStatus, Text: fmt.Sprintf(format, args...)})
}

// passFor returns the PASS supplier of a chatnet. It runs before every connection attempt: with a client id
// and refresh token configured, an expired or soon-to-expire access token is refreshed and stored first.
func (c *Core) passFor(name string) func(context.Context) (string, error) {
	status := WindowID{name, StatusWindow}
	return func(ctx context.Context) (string, error) {
		c.mu.Lock()
		cfg := c.nets[name].cfg
		c.mu.Unlock()

		tok := cfg.ResolveToken()
		if cfg.ClientID == "" || cfg.RefreshToken == "" {
			if tok == "" {
				return "", fmt.Errorf("%w: no token", conn.ErrAuth)
			}
			return tok, nil
		}
		if cfg.Token != "" {
			info, err := c.authClient().Validate(ctx, strings.TrimPrefix(cfg.Token, "oauth:"))
			switch {
			case err == nil && (info.ExpiresIn == 0 || info.ExpiresIn > 600):
				return tok, nil
			case err == nil:
				c.status(status, "access token expires in %d min, refreshing", info.ExpiresIn/60)
			case errors.Is(err, twitchauth.ErrInvalidToken):
				c.status(status, "access token expired, refreshing")
			default:
				c.status(status, "could not validate the token (%v); trying it as is", err)
				return tok, nil
			}
		}
		t, err := c.authClient().Refresh(ctx, cfg.ClientID, cfg.ClientSecret, cfg.RefreshToken)
		if err != nil {
			var api *twitchauth.APIError
			if errors.As(err, &api) {
				return "", fmt.Errorf("%w: token refresh rejected (%s); run /auth login", conn.ErrAuth, api.Message)
			}
			return "", err // network problem: the client retries with backoff
		}
		if err := c.storeTokens(name, t); err != nil {
			c.addLine(status, Line{Kind: LineError, Text: err.Error()})
		}
		c.status(status, "access token refreshed")
		return "oauth:" + t.Access, nil
	}
}

// storeTokens keeps the new tokens in memory (the old refresh token is already invalid) and saves the config.
func (c *Core) storeTokens(name string, t twitchauth.Token) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.cfg.Set(name+".token", t.Access); err != nil {
		return err
	}
	if t.Refresh != "" {
		if err := c.cfg.Set(name+".refresh_token", t.Refresh); err != nil {
			return err
		}
	}
	c.nets[name].cfg = c.cfg.Chatnets[name]
	if c.cfg.Path == "" {
		return nil
	}
	if err := c.cfg.Save(); err != nil {
		return fmt.Errorf("new tokens are active but saving %s failed: %w", c.cfg.Path, err)
	}
	return nil
}

const authUsage = "usage: /auth login [mod|full] | status | refresh  (mod adds the moderation scopes, full adds announce, shoutout, raid, title/game and whispers)"

func (c *Core) authCommand(ctx context.Context, id WindowID, args string) error {
	c.mu.Lock()
	n := c.nets[id.Net]
	if n == nil {
		c.mu.Unlock()
		return fmt.Errorf("unknown chatnet %q", id.Net)
	}
	chat := n.cfg
	c.mu.Unlock()

	sub, mode, _ := strings.Cut(strings.ToLower(strings.TrimSpace(args)), " ")
	switch sub {
	case "login":
		scopes, err := twitchauth.ScopesFor(strings.TrimSpace(mode))
		if err != nil {
			return err
		}
		if chat.ClientID == "" {
			return fmt.Errorf("no client id: register an application (public client type) at dev.twitch.tv/console, then /set client_id <id>")
		}
		go c.authLogin(id, scopes)
		return nil
	case "status":
		if chat.ResolveToken() == "" {
			return errors.New("no token (use /auth login or /token)")
		}
		info, err := c.authClient().Validate(ctx, strings.TrimPrefix(chat.ResolveToken(), "oauth:"))
		if err != nil {
			return fmt.Errorf("token check failed: %w (try /auth refresh)", err)
		}
		exp := "does not expire"
		if info.ExpiresIn > 0 {
			exp = fmt.Sprintf("expires in %s", (time.Duration(info.ExpiresIn) * time.Second).Round(time.Minute))
		}
		c.status(id, "token for %s, scopes: %s, %s; refresh token: %s", info.Login, strings.Join(info.Scopes, " "), exp, setOrNot(chat.RefreshToken))
		return nil
	case "refresh":
		if chat.ClientID == "" || chat.RefreshToken == "" {
			return errors.New("no client id / refresh token: run /auth login first")
		}
		t, err := c.authClient().Refresh(ctx, chat.ClientID, chat.ClientSecret, chat.RefreshToken)
		if err != nil {
			return err
		}
		if err := c.storeTokens(id.Net, t); err != nil {
			return err
		}
		c.status(id, "access token refreshed and saved; /disconnect and /connect to use it on a live connection")
		return nil
	}
	return errors.New(authUsage)
}

func setOrNot(s string) string {
	if s == "" {
		return "not set"
	}
	return "set"
}

// authLogin runs the device-code flow in the background, reporting progress in window id.
func (c *Core) authLogin(id WindowID, scopes []string) {
	c.mu.Lock()
	ctx, cfg := c.ctx, c.nets[id.Net].cfg
	c.mu.Unlock()

	dc, err := c.authClient().StartDevice(ctx, cfg.ClientID, scopes)
	if err != nil {
		c.addLine(id, Line{Kind: LineError, Text: "auth login: " + err.Error()})
		return
	}
	c.status(id, "Open %s and enter the code %s (waiting up to %d min; authorise with the account %q)",
		dc.VerificationURI, dc.UserCode, dc.ExpiresIn/60, cfg.Nick)
	t, err := c.authClient().Poll(ctx, cfg.ClientID, scopes, dc)
	if err != nil {
		c.addLine(id, Line{Kind: LineError, Text: "auth login: " + err.Error()})
		return
	}
	if err := c.storeTokens(id.Net, t); err != nil {
		c.addLine(id, Line{Kind: LineError, Text: err.Error()})
	}
	login := ""
	if info, err := c.authClient().Validate(ctx, t.Access); err == nil {
		login = info.Login
	}
	if login != "" && cfg.Nick == "" {
		c.SetConfig(id.Net+".nick", login)
	}
	c.status(id, "logged in%s; tokens saved", map[bool]string{true: " as " + login, false: ""}[login != ""])

	c.mu.Lock()
	n := c.nets[id.Net]
	connect := n.client == nil && c.started && n.cfg.Autoconnect && n.cfg.Nick != ""
	c.mu.Unlock()
	if connect {
		if err := c.Connect(id.Net); err != nil {
			c.addLine(id, Line{Kind: LineError, Text: err.Error()})
		}
	} else if n.client != nil {
		c.status(id, "/disconnect and /connect to use the new token")
	}
}
