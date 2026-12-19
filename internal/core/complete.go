package core

import (
	"sort"
	"strings"

	"github.com/rostrowicki/girsi/internal/config"
)

var commandNames = []string{
	"auth", "announce", "ban", "clear", "config", "connect", "delete", "disconnect", "emoteonly", "exit", "followers", "game", "help", "ignore", "join", "keys",
	"leave", "me", "msg", "names", "part", "quit", "raid", "raw", "say", "set", "shoutout", "slow", "stream", "subscribers", "theme", "timeout", "title", "token",
	"unban", "unignore", "uniquechat", "unraid", "untimeout", "w", "who", "whisper", "win", "window",
}

// Complete returns tab-completion candidates for the last word of input typed in window id.
// Each candidate replaces input[start:]. Commands, chatnets, setting keys, channels and recent chatters
// are offered depending on the position; nicks need at least one typed character.
func (c *Core) Complete(id WindowID, input string) (start int, cands []string) {
	start = strings.LastIndexByte(input, ' ') + 1
	word := input[start:]
	words := strings.Fields(input[:start])
	lower := strings.ToLower(word)

	if len(words) == 0 && strings.HasPrefix(word, "/") {
		return start, filterPrefix(withSlash(commandNames), lower)
	}

	cmd := ""
	if len(words) > 0 && strings.HasPrefix(words[0], "/") {
		cmd = strings.ToLower(words[0][1:])
	}
	firstArg := cmd != "" && len(words) == 1

	switch {
	case firstArg && (cmd == "connect" || cmd == "disconnect"):
		return start, filterPrefix(c.netNames(), lower)
	case firstArg && cmd == "set":
		keys := []string{"log_dir", "theme"}
		for _, n := range c.netNames() {
			for _, k := range config.ChatnetKeys() {
				keys = append(keys, n+"."+k)
			}
		}
		return start, filterPrefix(keys, lower)
	case cmd == "token":
		return start, nil
	case firstArg && (cmd == "join" || cmd == "j" || cmd == "part" || cmd == "leave" || cmd == "msg"):
		return start, filterPrefix(c.channelNames(id.Net), lower)
	}

	if strings.HasPrefix(word, "#") {
		return start, filterPrefix(c.channelNames(id.Net), lower)
	}
	prefix := ""
	if strings.HasPrefix(word, "@") {
		prefix, lower = "@", lower[1:]
	}
	if lower == "" {
		return start, nil
	}
	suffix := ""
	if start == 0 {
		suffix = ": " // addressing someone at the start of a message
	}
	for _, n := range c.recentNicks(id) {
		if strings.HasPrefix(strings.ToLower(n), lower) {
			cands = append(cands, prefix+n+suffix)
		}
	}
	return start, cands
}

func withSlash(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "/" + n
	}
	return out
}

func filterPrefix(items []string, lowerPrefix string) []string {
	var out []string
	for _, it := range items {
		if strings.HasPrefix(strings.ToLower(it), lowerPrefix) {
			out = append(out, it)
		}
	}
	return out
}

func (c *Core) netNames() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	names := make([]string, 0, len(c.nets))
	for n := range c.nets {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (c *Core) channelNames(net string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, w := range c.windows {
		if w.id.Net == net && w.id.IsChannel() {
			out = append(out, w.id.Name)
		}
	}
	return out
}

// recentNicks returns the chatters of a window, most recent first, without duplicates.
func (c *Core) recentNicks(id WindowID) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.window(id, false)
	if w == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for i := len(w.lines) - 1; i >= 0; i-- {
		l := w.lines[i]
		if l.Nick == "" || l.Kind == LineOwn || l.Kind == LineOwnAction || seen[strings.ToLower(l.Nick)] {
			continue
		}
		seen[strings.ToLower(l.Nick)] = true
		out = append(out, l.Nick)
	}
	return out
}
