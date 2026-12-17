package twitch

import (
	"fmt"
	"strings"
)

// badgeMarks maps well-known badges to the single-character markers used in text output.
var badgeMarks = []struct{ name, mark string }{
	{"broadcaster", "~"}, {"moderator", "@"}, {"vip", "%"}, {"subscriber", "+"}, {"founder", "+"},
}

// BadgeMarks returns the prefix characters for the user's most relevant badges.
func BadgeMarks(b []Badge) string {
	var sb strings.Builder
	for _, bm := range badgeMarks {
		if HasBadge(b, bm.name) {
			sb.WriteString(bm.mark)
		}
	}
	return sb.String()
}

// Format renders an event as a single plain-text line (no timestamp, no styling).
// It returns "" for events that should not be displayed.
func Format(ev Event) string {
	switch e := ev.(type) {
	case Chat:
		bits := ""
		if e.Bits > 0 {
			bits = fmt.Sprintf(" [%d bits]", e.Bits)
		}
		if e.Action {
			return fmt.Sprintf("%s * %s%s %s%s", e.Channel, BadgeMarks(e.Badges), e.DisplayName, e.Text, bits)
		}
		return fmt.Sprintf("%s <%s%s> %s%s", e.Channel, BadgeMarks(e.Badges), e.DisplayName, e.Text, bits)
	}
	text := Describe(ev)
	if text == "" {
		return ""
	}
	ch := ""
	switch e := ev.(type) {
	case Notice:
		ch = e.Channel
	case UserNotice:
		ch = e.Channel
	case ClearChat:
		ch = e.Channel
	case ClearMsg:
		ch = e.Channel
	}
	if ch == "" {
		ch = "*"
	}
	return ch + " -!- " + text
}

// Describe returns the human-readable text of a non-chat event, without channel or timestamp.
func Describe(ev Event) string {
	switch e := ev.(type) {
	case Notice:
		return e.Text
	case UserNotice:
		s := e.SystemMsg
		if s == "" {
			s = e.MsgID
		}
		if e.Text != "" {
			s += ": " + e.Text
		}
		return s
	case ClearChat:
		switch {
		case e.Target == "":
			return "chat was cleared"
		case e.Duration > 0:
			return fmt.Sprintf("%s was timed out for %s", e.Target, e.Duration)
		default:
			return fmt.Sprintf("%s was banned", e.Target)
		}
	case ClearMsg:
		return fmt.Sprintf("message from %s was deleted: %s", e.Login, e.Text)
	case Reconnect:
		return "server requested reconnect"
	}
	return ""
}
