package core

import (
	"strings"

	"github.com/rostrowicki/girsi/internal/theme"
)

// CurrentTheme returns the configured colour theme. An unknown saved name yields the default theme
// together with an error describing the problem.
func (c *Core) CurrentTheme() (theme.Theme, error) {
	c.mu.Lock()
	name := c.cfg.Theme
	c.mu.Unlock()
	t, err := theme.Find(name)
	if err != nil {
		return theme.Default(), err
	}
	return t, nil
}

// themeCommand implements /theme: without an argument it lists the themes, otherwise it switches to
// one, saves the choice and tells the UIs through EvTheme.
func (c *Core) themeCommand(id WindowID, args string) error {
	if args = strings.TrimSpace(args); args == "" {
		cur, _ := c.CurrentTheme()
		c.addLine(id, Line{Kind: LineStatus, Text: "theme: " + cur.Name + " (available: " + strings.Join(theme.Names(), ", ") + "; /theme <name> switches)"})
		return nil
	}
	t, err := theme.Find(args)
	if err != nil {
		return err
	}
	msg, err := c.SetConfig("theme", t.Name)
	if err != nil {
		return err
	}
	c.addLine(id, Line{Kind: LineStatus, Text: "theme " + t.Name + ": " + msg})
	return nil
}
