// Package tui is girsi's bubbletea terminal front-end.
package tui

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"github.com/rostrowicki/girsi/internal/core"
	"github.com/rostrowicki/girsi/internal/theme"
	"github.com/rostrowicki/girsi/internal/twitch"
)

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// nickColor returns the Twitch-provided color or a stable per-name fallback from the theme.
func nickColor(color, name string) lipgloss.Color {
	if hexColor.MatchString(color) {
		return lipgloss.Color(color)
	}
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(name)))
	return lipgloss.Color(palette[int(h.Sum32())%len(palette)])
}

// nickPanelWidth is the width of the member list including its left border.
const nickPanelWidth = 22

// renderNicks renders the member list as a width x height block.
func renderNicks(members []core.Member, width, height int) string {
	inner := width - 2
	rows := make([]string, 0, height)
	rows = append(rows, dim.Render(fmt.Sprintf("%d here", len(members))))
	for i, m := range members {
		if len(rows) >= height {
			rows[height-1] = dim.Render(fmt.Sprintf("+%d more", len(members)-i+1))
			break
		}
		name := sanitize(m.Name)
		rows = append(rows, lipgloss.NewStyle().MaxWidth(inner).Foreground(nickColor(m.Color, name)).Render(name))
	}
	for len(rows) < height {
		rows = append(rows, "")
	}
	return lipgloss.NewStyle().Width(width - 1).BorderStyle(lipgloss.NormalBorder()).BorderLeft(true).
		BorderForeground(lipgloss.Color(active.Dim)).Render(strings.Join(rows, "\n"))
}

// sanitize drops control characters so remote text cannot inject terminal escape sequences.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// renderLine renders one scrollback line with timestamp, wrapped to width (0 = no wrapping).
func renderLine(l core.Line, width int) string {
	ts := dim.Render(l.Time.Format("15:04"))
	text := sanitize(l.Text)
	nick := sanitize(l.Nick)
	marks := sanitize(twitch.BadgeMarks(l.Badges))

	var body string
	switch l.Kind {
	case core.LineChat, core.LineOwn:
		n := lipgloss.NewStyle().Bold(true).Foreground(nickColor(l.Color, nick)).Render(nick)
		if l.Kind == core.LineOwn {
			n = ownSty.Render(nick)
		}
		body = dim.Render("<") + marks + n + dim.Render(">") + " " + styleText(text, l.Highlight)
		if l.Bits > 0 {
			body += dim.Render(fmt.Sprintf(" [%d bits]", l.Bits))
		}
	case core.LineAction, core.LineOwnAction:
		n := lipgloss.NewStyle().Bold(true).Foreground(nickColor(l.Color, nick)).Render(nick)
		if l.Kind == core.LineOwnAction {
			n = ownSty.Render(nick)
		}
		body = "* " + marks + n + " " + styleText(text, l.Highlight)
	case core.LineError:
		body = errorSty.Render("!!! " + text)
	case core.LineStatus:
		body = statusSty.Render("-!- " + text)
	default:
		body = noticeSty.Render("-!- " + text)
	}
	out := ts + " " + body
	if l.Deleted {
		out = ts + " " + lipgloss.NewStyle().Strikethrough(true).Faint(true).Render("<"+marks+nick+"> "+text)
	}
	if width > 0 {
		out = lipgloss.NewStyle().Width(width).Render(out)
	}
	return out
}

func styleText(s string, hl bool) string {
	if hl {
		return highlight.Render(s)
	}
	return s
}

// windowLabel is the short name shown in the window bar.
func windowLabel(id core.WindowID, multiNet bool) string {
	if id.Name == core.StatusWindow {
		return id.Net
	}
	if multiNet {
		return id.Net + "/" + id.Name
	}
	return id.Name
}

// renderBar renders the window list: each tab has its own background from the theme, the Twitch status
// tab is purple text without background, the current tab is bold and underlined, unread tabs carry a counter.
func renderBar(wins []core.WindowInfo, cur core.WindowID, width int) string {
	nets := map[string]struct{}{}
	for _, w := range wins {
		nets[w.ID.Net] = struct{}{}
	}
	parts := make([]string, 0, len(wins))
	for i, w := range wins {
		label := fmt.Sprintf("%d:%s", i+1, sanitize(windowLabel(w.ID, len(nets) > 1)))
		switch {
		case w.Highlights > 0:
			label = fmt.Sprintf(" %s !%d ", label, w.Highlights)
		case w.Unread > 0:
			label = fmt.Sprintf(" %s +%d ", label, w.Unread)
		default:
			label = " " + label + " "
		}
		st := lipgloss.NewStyle()
		if w.ID.Name == core.StatusWindow && strings.EqualFold(w.ID.Net, "twitch") {
			st = st.Foreground(lipgloss.Color(theme.TwitchPurple))
		} else if len(active.Tabs) > 0 {
			bg := active.Tabs[i%len(active.Tabs)]
			st = st.Background(lipgloss.Color(bg)).Foreground(contrastFG(bg))
		}
		if w.ID == cur {
			st = st.Bold(true).Underline(true)
		} else if w.Highlights > 0 {
			st = st.Bold(true)
		}
		parts = append(parts, st.Render(label))
	}
	return lipgloss.NewStyle().MaxWidth(max(width, 1)).Render(strings.Join(parts, " "))
}

// resolveWindow finds a window by 1-based index or by (case-insensitive) name with optional '#'.
func resolveWindow(wins []core.WindowInfo, arg string) (core.WindowID, bool) {
	arg = strings.TrimSpace(arg)
	if n, err := strconv.Atoi(arg); err == nil {
		if n >= 1 && n <= len(wins) {
			return wins[n-1].ID, true
		}
		return core.WindowID{}, false
	}
	for _, w := range wins {
		if strings.EqualFold(w.ID.Name, arg) || strings.EqualFold(w.ID.Name, "#"+arg) ||
			(w.ID.Name == core.StatusWindow && strings.EqualFold(w.ID.Net, arg)) {
			return w.ID, true
		}
	}
	return core.WindowID{}, false
}
