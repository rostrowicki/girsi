// Package core holds girsi's session state (networks, windows, scrollback), the event bus
// and the command dispatcher shared by the CLI and web front-ends.
package core

import (
	"strconv"
	"strings"
	"time"

	"github.com/rostrowicki/girsi/internal/twitch"
)

// StatusWindow is the name of the per-network window for connection and server messages.
const StatusWindow = "(status)"

const scrollback = 1000

type WindowID struct{ Net, Name string }

func (id WindowID) IsChannel() bool { return strings.HasPrefix(id.Name, "#") }

type LineKind int

const (
	LineChat LineKind = iota
	LineAction
	LineOwn
	LineOwnAction
	LineNotice // server/room notices, moderation events, subs
	LineStatus // client status and command output
	LineError
)

type Line struct {
	Time      time.Time
	Kind      LineKind
	Nick      string // display name for chat lines
	Color     string
	Badges    []twitch.Badge
	Emotes    []twitch.Emote
	Text      string
	Bits      int
	Highlight bool
	Deleted   bool   // removed by a moderator (timeout, ban or delete)
	ID        string // Twitch message id (chat lines)
}

// Plain renders the line without timestamp.
func (l Line) Plain() string {
	marks := twitch.BadgeMarks(l.Badges)
	switch l.Kind {
	case LineChat, LineOwn:
		s := "<" + marks + l.Nick + "> " + l.Text
		if l.Bits > 0 {
			s += " [bits: " + itoa(l.Bits) + "]"
		}
		return s
	case LineAction, LineOwnAction:
		return "* " + marks + l.Nick + " " + l.Text
	case LineError:
		return "!!! " + l.Text
	default:
		return "-!- " + l.Text
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

type window struct {
	id         WindowID
	lines      []Line
	unread     int
	highlights int
	nicks      map[string]string // lowercase -> display name
	colors     map[string]string // lowercase -> last Twitch colour seen in chat
	role       Role              // the logged-in user's role here, from USERSTATE
}

// Role is the logged-in user's standing in a channel.
type Role string

const (
	RoleNone        Role = ""
	RoleMod         Role = "mod"
	RoleBroadcaster Role = "broadcaster"
)

func (w *window) add(l Line) {
	if len(w.lines) >= scrollback {
		w.lines = append(w.lines[:0], w.lines[len(w.lines)-scrollback+1:]...)
	}
	w.lines = append(w.lines, l)
}

// WindowInfo is a read-only snapshot of a window.
type WindowInfo struct {
	ID         WindowID
	Unread     int
	Highlights int
	Role       Role
}

type EventKind int

const (
	EvLine EventKind = iota
	EvWindowOpened
	EvWindowClosed
	EvNetwork // connection state of Window.Net changed
	EvNicks   // the member list of Window changed
	EvTheme   // the colour theme changed
	EvLines   // existing lines of Window changed (e.g. marked deleted)
	EvRole    // the user's role in Window changed
)

type Event struct {
	Kind   EventKind
	Window WindowID
	Line   Line // EvLine only
}
