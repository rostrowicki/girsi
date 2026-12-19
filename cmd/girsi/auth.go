package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/rostrowicki/girsi/internal/config"
	"github.com/rostrowicki/girsi/internal/twitchauth"
)

const authUsage = `usage:
  girsi auth login [-client-id ID] [-chatnet NAME] [-scopes chat|mod|full]   device-code login; saves token, refresh token and client id
  girsi auth status [-chatnet NAME]                  validate the stored token
  girsi auth refresh [-chatnet NAME]                 refresh the access token now

Register an application of client type "Public" at https://dev.twitch.tv/console to get a client id.`

// runAuth implements "girsi auth": Twitch OAuth login and token maintenance without starting the client.
func runAuth(cfg *config.Config, args []string) error {
	if len(args) == 0 {
		return errors.New(authUsage)
	}
	fs := flag.NewFlagSet("auth "+args[0], flag.ContinueOnError)
	clientID := fs.String("client-id", "", "Twitch application client id (saved to the config)")
	net := fs.String("chatnet", "twitch", "chatnet to update")
	mode := fs.String("scopes", "chat", "login scopes: chat; mod adds moderation (ban/timeout/delete/chat modes); full adds announce, shoutout, raid, title/game, whispers")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	n, ok := cfg.Chatnets[*net]
	if !ok {
		return fmt.Errorf("unknown chatnet %q", *net)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c := &twitchauth.Client{}

	switch args[0] {
	case "login":
		if *clientID != "" {
			n.ClientID = *clientID
		}
		if n.ClientID == "" {
			return errors.New("no client id: pass -client-id or run `girsi config set " + *net + ".client_id <id>`\n" + authUsage)
		}
		scopes, err := twitchauth.ScopesFor(*mode)
		if err != nil {
			return err
		}
		dc, err := c.StartDevice(ctx, n.ClientID, scopes)
		if err != nil {
			return err
		}
		fmt.Printf("Open %s and enter the code %s\nAuthorise with the account that should chat (%s). Waiting up to %d min...\n",
			dc.VerificationURI, dc.UserCode, orDash(n.Nick), dc.ExpiresIn/60)
		t, err := c.Poll(ctx, n.ClientID, scopes, dc)
		if err != nil {
			return err
		}
		if err := saveTokens(cfg, *net, n.ClientID, t); err != nil {
			return err
		}
		if info, err := c.Validate(ctx, t.Access); err == nil {
			fmt.Printf("logged in as %s\n", info.Login)
			if n.Nick == "" {
				if err := cfg.Set(*net+".nick", info.Login); err != nil {
					return err
				}
				return cfg.Save()
			}
		}
		fmt.Println("tokens saved to", cfg.Path)
		return nil
	case "status":
		tok := n.ResolveToken()
		if tok == "" {
			return errors.New("no token configured")
		}
		info, err := c.Validate(ctx, strings.TrimPrefix(tok, "oauth:"))
		if err != nil {
			return fmt.Errorf("token check failed: %w", err)
		}
		exp := "does not expire"
		if info.ExpiresIn > 0 {
			exp = "expires in " + (time.Duration(info.ExpiresIn) * time.Second).Round(time.Minute).String()
		}
		fmt.Printf("login %s, scopes %s, %s\nrefresh token: %s, client id: %s\n", info.Login, strings.Join(info.Scopes, " "), exp,
			yesNo(n.RefreshToken != ""), orDash(n.ClientID))
		return nil
	case "refresh":
		if n.ClientID == "" || n.RefreshToken == "" {
			return errors.New("no client id / refresh token: run `girsi auth login` first")
		}
		t, err := c.Refresh(ctx, n.ClientID, n.ClientSecret, n.RefreshToken)
		if err != nil {
			return err
		}
		if err := saveTokens(cfg, *net, n.ClientID, t); err != nil {
			return err
		}
		fmt.Println("access token refreshed and saved")
		return nil
	}
	return errors.New(authUsage)
}

// saveTokens persists immediately: Twitch refresh tokens are single-use.
func saveTokens(cfg *config.Config, net, clientID string, t twitchauth.Token) error {
	for k, v := range map[string]string{".client_id": clientID, ".token": t.Access, ".refresh_token": t.Refresh} {
		if v == "" {
			continue
		}
		if err := cfg.Set(net+k, v); err != nil {
			return err
		}
	}
	return cfg.Save()
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
