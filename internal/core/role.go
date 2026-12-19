package core

import (
	"context"
	"strings"
	"time"

	"github.com/rostrowicki/girsi/internal/twitch"
)

const scopeCacheTTL = 5 * time.Minute

type scopeEntry struct {
	scopes []string
	at     time.Time
}

// roleOf derives the user's role from a USERSTATE: the broadcaster badge, or any moderator-level badge / mod tag.
func roleOf(e twitch.UserState) Role {
	role := RoleNone
	if e.Mod {
		role = RoleMod
	}
	for _, b := range e.Badges {
		switch b.Name {
		case "broadcaster":
			return RoleBroadcaster
		case "moderator", "global_mod", "admin", "staff":
			role = RoleMod
		}
	}
	return role
}

func (c *Core) setRole(id WindowID, r Role) {
	c.mu.Lock()
	w := c.window(id, false)
	changed := w != nil && w.role != r
	if changed {
		w.role = r
	}
	c.mu.Unlock()
	if changed {
		c.emit(Event{Kind: EvRole, Window: id})
	}
}

// Role returns the logged-in user's role in the channel window, as last reported by Twitch.
func (c *Core) Role(id WindowID) Role {
	c.mu.Lock()
	defer c.mu.Unlock()
	if w := c.window(id, false); w != nil {
		return w.role
	}
	return RoleNone
}

// Scopes returns the OAuth scopes of the chatnet's current token. Results are cached per token for a few
// minutes; force bypasses the cache (e.g. right after a login).
func (c *Core) Scopes(ctx context.Context, net string, force bool) ([]string, error) {
	tok, err := c.passFor(net)(ctx)
	if err != nil {
		return nil, err
	}
	tok = strings.TrimPrefix(tok, "oauth:")
	c.mu.Lock()
	e, ok := c.scopes[tok]
	c.mu.Unlock()
	if ok && !force && time.Since(e.at) < scopeCacheTTL {
		return e.scopes, nil
	}
	info, err := c.authClient().Validate(ctx, tok)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.scopes == nil {
		c.scopes = map[string]scopeEntry{}
	}
	c.scopes[tok] = scopeEntry{info.Scopes, time.Now()}
	c.mu.Unlock()
	return info.Scopes, nil
}
