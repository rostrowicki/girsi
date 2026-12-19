package tui

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"

	"github.com/rostrowicki/girsi/internal/theme"
)

var (
	active    theme.Theme
	dim       lipgloss.Style
	noticeSty lipgloss.Style
	errorSty  lipgloss.Style
	statusSty lipgloss.Style
	highlight lipgloss.Style
	ownSty    lipgloss.Style
	palette   []string
)

func init() { applyTheme(theme.Default()) }

// applyTheme makes t the active theme. The TUI is a single global instance, so the styles are package state.
func applyTheme(t theme.Theme) {
	active = t
	fg := func(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }
	dim = fg(t.Dim)
	noticeSty = fg(t.Notice).Italic(true)
	errorSty = fg(t.Error).Bold(true)
	statusSty = fg(t.Status)
	highlight = fg(t.Highlite).Bold(true)
	ownSty = fg(t.Own).Bold(true)
	palette = t.Nicks
}

// contrastFG picks black or white text for a hex background.
func contrastFG(bg string) lipgloss.Color {
	var r, g, b int
	if _, err := fmt.Sscanf(bg, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return lipgloss.Color("#ffffff")
	}
	if (299*r+587*g+114*b)/1000 > 140 {
		return lipgloss.Color("#000000")
	}
	return lipgloss.Color("#ffffff")
}
