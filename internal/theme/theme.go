// Package theme holds girsi's colour themes, shared by the TUI and the web UI.
package theme

import (
	"fmt"
	"strings"
)

// Theme is a colour palette. Colours are #rrggbb strings; the terminal/page background is left alone,
// only the tab bar, status line and input line get a background.
type Theme struct {
	Name     string   `json:"name"`
	Tabs     []string `json:"tabs"`     // tab backgrounds, cycled per tab
	StatusBG string   `json:"statusBg"` // status line, slightly lifted from the background
	StatusFG string   `json:"statusFg"`
	InputBG  string   `json:"inputBg"` // input line, even subtler than the status line
	InputFG  string   `json:"inputFg"`
	Dim      string   `json:"dim"`
	Notice   string   `json:"notice"`
	Error    string   `json:"error"`
	Status   string   `json:"status"`
	Highlite string   `json:"highlight"` // mentions, unread-with-highlight marks, prompt
	Own      string   `json:"own"`
	Nicks    []string `json:"nicks"` // fallback colours for users without a Twitch colour
}

// TwitchPurple is the text colour of the Twitch window tab.
const TwitchPurple = "#9146FF"

// all are the built-in palettes; the first one is the default.
var all = []Theme{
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

// Default returns the default theme.
func Default() Theme { return all[0] }

// Names lists the available themes.
func Names() []string {
	out := make([]string, len(all))
	for i, t := range all {
		out[i] = t.Name
	}
	return out
}

// Find resolves a theme by name; an empty name is the default and a unique prefix is accepted.
func Find(name string) (Theme, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return Default(), nil
	}
	var match []Theme
	for _, t := range all {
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
	return Theme{}, fmt.Errorf("unknown theme %q (available: %s)", name, strings.Join(Names(), ", "))
}
