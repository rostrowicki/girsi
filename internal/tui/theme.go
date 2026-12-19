package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Theme is a colour palette for the TUI. Colours are hex strings; the terminal background is left alone,
// only the window bar, status line and input line get a background.
type Theme struct {
	Name     string
	Tabs     []string // window bar backgrounds, cycled per tab
	StatusBG string   // status line, slightly lifted from the terminal background
	StatusFG string
	InputBG  string // input line, even subtler than the status line
	InputFG  string
	Dim      string
	Notice   string
	Error    string
	Status   string
	Highlite string // mentions, unread-with-highlight marks, prompt
	Own      string
	Nicks    []string // fallback colours for users without a Twitch colour
}

// twitchPurple is the text colour of the Twitch window tab.
const twitchPurple = "#9146FF"

// themes are the built-in palettes; the first one is the default.
var themes = []Theme{
	{ // EGA-COM Extended, https://lospec.com/palette-list/ega-com-extended
		Name:     "ega-com-extended",
		Tabs:     []string{"#7b2d2f", "#2c4267", "#538a6a", "#775780", "#6c4b37", "#38668b", "#9d446a", "#576e54", "#8c6946", "#cb8f21"},
		StatusBG: "#3a3d41", StatusFG: "#deeedc",
		InputBG: "#242426", InputFG: "#deeedc",
		Dim: "#94999e", Notice: "#82e8e8", Error: "#eb7272", Status: "#63b465", Highlite: "#e6c439", Own: "#f4a66c",
		Nicks: []string{"#eb7272", "#f4a66c", "#e6c439", "#63b465", "#82e8e8", "#cb8f21", "#d04043", "#deeedc"},
	},
	{ // Farmland-20, https://lospec.com/palette-list/farmland-20
		Name:     "farmland-20",
		Tabs:     []string{"#548ca4", "#953a2f", "#4b5431", "#50486a", "#ac6b2f", "#536871", "#2d3c56", "#725336", "#7a7b6b", "#672d20"},
		StatusBG: "#263040", StatusFG: "#b8ddd2",
		InputBG: "#181b20", InputFG: "#ecf3b0",
		Dim: "#879797", Notice: "#8bb3c1", Error: "#d4624d", Status: "#8d9855", Highlite: "#c8ad56", Own: "#b8ddd2",
		Nicks: []string{"#ecf3b0", "#b8ddd2", "#8bb3c1", "#c8ad56", "#8d9855", "#9f865b", "#548ca4", "#ac6b2f"},
	},
}

// themeNames lists the available themes.
func themeNames() []string {
	out := make([]string, len(themes))
	for i, t := range themes {
		out[i] = t.Name
	}
	return out
}

// findTheme resolves a theme by name; an empty name is the default and a unique prefix is accepted.
func findTheme(name string) (Theme, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return themes[0], nil
	}
	var match []Theme
	for _, t := range themes {
		if t.Name == name {
			return t, nil
		}
		if strings.HasPrefix(t.Name, name) {
			match = append(match, t)
		}
	}
	if len(match) == 1 {
		return match[0], nil
	}
	return Theme{}, fmt.Errorf("unknown theme %q (available: %s)", name, strings.Join(themeNames(), ", "))
}

var (
	theme     Theme
	dim       lipgloss.Style
	noticeSty lipgloss.Style
	errorSty  lipgloss.Style
	statusSty lipgloss.Style
	highlight lipgloss.Style
	ownSty    lipgloss.Style
	palette   []string
)

func init() { applyTheme(themes[0]) }

// applyTheme makes t the active theme. The TUI is a single global instance, so the styles are package state.
func applyTheme(t Theme) {
	theme = t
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
