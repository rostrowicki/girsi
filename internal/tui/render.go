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
	"github.com/rostrowicki/girsi/internal/twitch"
)

var (
	dim       = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	noticeSty = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Italic(true)
	errorSty  = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
	statusSty = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	highlight = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("5"))
	ownSty    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))
)

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// palette is used for users without a Twitch color.
var palette = []string{"#FF4500", "#2E8B57", "#1E90FF", "#DAA520", "#FF69B4", "#00CED1", "#9ACD32", "#B22222", "#8A2BE2", "#5F9EA0"}

// nickColor returns the Twitch-provided color or a stable per-name fallback.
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
func renderNicks(nicks []string, width, height int) string {
	inner := width - 2
	rows := make([]string, 0, height)
	rows = append(rows, dim.Render(fmt.Sprintf("%d here", len(nicks))))
	for i, n := range nicks {
		if len(rows) >= height {
			rows[height-1] = dim.Render(fmt.Sprintf("+%d more", len(nicks)-i+1))
			break
		}
		rows = append(rows, lipgloss.NewStyle().MaxWidth(inner).Render(sanitize(n)))
	}
	for len(rows) < height {
		rows = append(rows, "")
	}
	return lipgloss.NewStyle().Width(width - 1).BorderStyle(lipgloss.NormalBorder()).BorderLeft(true).
		BorderForeground(lipgloss.Color("8")).Render(strings.Join(rows, "\n"))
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

// renderBar renders the window list; the current window is reversed, unread windows are marked.
func renderBar(wins []core.WindowInfo, cur core.WindowID, width int) string {
	nets := map[string]struct{}{}
	for _, w := range wins {
		nets[w.ID.Net] = struct{}{}
	}
	parts := make([]string, 0, len(wins))
	for i, w := range wins {
		label := fmt.Sprintf("%d:%s", i+1, sanitize(windowLabel(w.ID, len(nets) > 1)))
		switch {
		case w.ID == cur:
			label = lipgloss.NewStyle().Reverse(true).Render(" " + label + " ")
		case w.Highlights > 0:
			label = highlight.Render(fmt.Sprintf(" %s !%d ", label, w.Highlights))
		case w.Unread > 0:
			label = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Render(fmt.Sprintf(" %s +%d ", label, w.Unread))
		default:
			label = dim.Render(" " + label + " ")
		}
		parts = append(parts, label)
	}
	return lipgloss.NewStyle().MaxWidth(max(width, 1)).Render(strings.Join(parts, ""))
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
