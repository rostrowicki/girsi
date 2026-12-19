package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// markDeleted flags the window's lines matching pred as deleted and tells the front-ends to redraw them.
func (c *Core) markDeleted(id WindowID, pred func(Line) bool) {
	c.mu.Lock()
	changed := false
	if w := c.window(id, false); w != nil {
		for i := range w.lines {
			l := &w.lines[i]
			if (l.Kind == LineChat || l.Kind == LineAction) && !l.Deleted && pred(*l) {
				l.Deleted = true
				changed = true
			}
		}
	}
	c.mu.Unlock()
	if changed {
		c.emit(Event{Kind: EvLines, Window: id})
	}
}

func (c *Core) isIgnored(net, login string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.nets[net]
	if n == nil {
		return false
	}
	login = strings.ToLower(login)
	for _, ig := range n.cfg.Ignore {
		if ig == login {
			return true
		}
	}
	return false
}

// Ignored lists the ignored logins of a chatnet.
func (c *Core) Ignored(net string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n := c.nets[net]; n != nil {
		return append([]string(nil), n.cfg.Ignore...)
	}
	return nil
}

// ignoreCommand implements /ignore [nick] and /unignore nick; the list is saved in the config.
func (c *Core) ignoreCommand(id WindowID, add bool, args string) error {
	nick := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(args), "@"))
	if nick == "" {
		if !add {
			return errors.New("usage: /unignore nick")
		}
		if l := c.Ignored(id.Net); len(l) > 0 {
			c.status(id, "ignoring: %s", strings.Join(l, ", "))
		} else {
			c.status(id, "ignore list is empty (/ignore nick)")
		}
		return nil
	}
	c.mu.Lock()
	n := c.nets[id.Net]
	if n == nil {
		c.mu.Unlock()
		return fmt.Errorf("unknown chatnet %q", id.Net)
	}
	set := map[string]bool{}
	for _, ig := range n.cfg.Ignore {
		set[ig] = true
	}
	if add {
		set[nick] = true
	} else {
		delete(set, nick)
	}
	list := make([]string, 0, len(set))
	for ig := range set {
		list = append(list, ig)
	}
	sort.Strings(list)
	cn := c.cfg.Chatnets[id.Net]
	cn.Ignore = list
	c.cfg.Chatnets[id.Net] = cn
	n.cfg = cn
	var saveErr error
	if c.cfg.Path != "" {
		saveErr = c.cfg.Save()
	}
	c.mu.Unlock()
	if add {
		c.status(id, "ignoring %s", nick)
	} else {
		c.status(id, "no longer ignoring %s", nick)
	}
	if saveErr != nil {
		return fmt.Errorf("saving %s failed: %w", c.cfg.Path, saveErr)
	}
	return nil
}
