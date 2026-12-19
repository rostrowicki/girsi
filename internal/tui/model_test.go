package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/rostrowicki/girsi/internal/config"
	"github.com/rostrowicki/girsi/internal/core"
)

func testModel(t *testing.T) (Model, *core.Core) {
	cfg := &config.Config{Chatnets: map[string]config.Chatnet{
		"twitch": {Nick: "me", Address: "127.0.0.1:1", Channels: []string{"#a", "#b"}},
	}}
	c := core.New(cfg, core.Options{})
	events, cancel := c.Subscribe()
	t.Cleanup(cancel)
	m := New(context.Background(), c, events)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return next.(Model), c
}

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	return m
}

func enter(m Model) (Model, tea.Cmd) {
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return next.(Model), cmd
}

func TestWindowSwitching(t *testing.T) {
	m, _ := testModel(t)
	if m.cur.Name != "#a" {
		t.Fatalf("initial window %v", m.cur)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlN})
	m = next.(Model)
	if m.cur.Name != "#b" {
		t.Fatal(m.cur)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}, Alt: true})
	m = next.(Model)
	if m.cur.Name != core.StatusWindow {
		t.Fatal(m.cur)
	}
	m = typeText(t, m, "/win b")
	m, _ = enter(m)
	if m.cur.Name != "#b" {
		t.Fatal(m.cur)
	}
	m = typeText(t, m, "/win 99")
	m, _ = enter(m)
	if m.cur.Name != "#b" {
		t.Fatal(m.cur)
	}
	if ls := m.c.Lines(m.cur); len(ls) == 0 || !strings.Contains(ls[len(ls)-1].Text, "no such window") {
		t.Fatalf("%+v", ls)
	}
}

func TestSubmitRunsCommandAndShowsOutput(t *testing.T) {
	m, c := testModel(t)
	m = typeText(t, m, "/help")
	m, cmd := enter(m)
	if cmd == nil {
		t.Fatal("expected exec cmd")
	}
	msg := cmd()
	if _, ok := msg.(execDoneMsg); !ok {
		t.Fatalf("%T", msg)
	}
	next, _ := m.Update(coreEventMsg(core.Event{Kind: core.EvLine, Window: m.cur}))
	m = next.(Model)
	if !strings.Contains(m.View(), "Typing text without") {
		t.Fatalf("help output not visible:\n%s", m.View())
	}
	if c.Windows()[1].Unread != 0 {
		t.Fatal("current window must be marked read")
	}
}

func TestJoinSwitchesToNewWindow(t *testing.T) {
	m, _ := testModel(t)
	m = typeText(t, m, "/join Newchan")
	m, cmd := enter(m)
	next, _ := m.Update(cmd())
	m = next.(Model)
	if m.cur.Name != "#newchan" {
		t.Fatalf("current window %v", m.cur)
	}
	m = typeText(t, m, "/join #a") // already known: still switches
	m, cmd = enter(m)
	next, _ = m.Update(cmd())
	if next.(Model).cur.Name != "#a" {
		t.Fatalf("current window %v", next.(Model).cur)
	}
}

func TestAltNTogglesMemberPanel(t *testing.T) {
	m, _ := testModel(t)
	if m.cur.Name != "#a" || m.nickPanel() {
		t.Fatalf("cur %v panel %v", m.cur, m.nickPanel())
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}, Alt: true})
	got := next.(Model)
	if !got.nickPanel() || got.vp.Width != 80-nickPanelWidth || !strings.Contains(got.View(), "0 here") {
		t.Fatalf("panel not shown: width %d", got.vp.Width)
	}
	got.switchTo(core.WindowID{Net: "twitch", Name: core.StatusWindow})
	if got.vp.Width != 80 {
		t.Fatalf("status window must use full width, got %d", got.vp.Width)
	}
}

func TestAltWLeavesChannel(t *testing.T) {
	m, _ := testModel(t)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}, Alt: true})
	if cmd == nil {
		t.Fatal("expected part cmd")
	}
	cmd()
	next, _ = next.Update(coreEventMsg(core.Event{Kind: core.EvWindowClosed, Window: m.cur}))
	got := next.(Model)
	for _, w := range got.wins {
		if w.ID.Name == "#a" {
			t.Fatal("#a still open")
		}
	}
	if got.cur.Name == "#a" {
		t.Fatal(got.cur)
	}
	// status window: no-op
	got.cur = core.WindowID{Net: "twitch", Name: core.StatusWindow}
	if _, cmd := got.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}, Alt: true}); cmd != nil {
		t.Fatal("status window must not be parted")
	}
}

func TestTabCompletionCycles(t *testing.T) {
	m, c := testModel(t)
	c.Report(m.cur, core.LineError, "x") // ensure the window exists with lines
	m = typeText(t, m, "/part #")
	tab := tea.KeyMsg{Type: tea.KeyTab}
	next, _ := m.Update(tab)
	m = next.(Model)
	first := m.in.Value()
	next, _ = m.Update(tab)
	m = next.(Model)
	second := m.in.Value()
	if first == second || !strings.HasPrefix(first, "/part #") || !strings.HasPrefix(second, "/part #") {
		t.Fatalf("%q then %q", first, second)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = next.(Model)
	if m.in.Value() != first {
		t.Fatalf("shift+tab: %q, want %q", m.in.Value(), first)
	}
	m = typeText(t, m, "x") // any other key ends the cycle
	if m.comp.cands != nil {
		t.Fatal("cycle not reset")
	}
}

func TestQuitCommand(t *testing.T) {
	m, _ := testModel(t)
	m = typeText(t, m, "/quit")
	_, cmd := enter(m)
	next, quit := m.Update(cmd())
	_ = next
	if quit == nil {
		t.Fatal("expected tea.Quit")
	}
	if _, ok := quit().(tea.QuitMsg); !ok {
		t.Fatal("not a quit message")
	}
}

func TestHistory(t *testing.T) {
	m, _ := testModel(t)
	m = typeText(t, m, "/win a")
	m, _ = enter(m)
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = next.(Model)
	if m.in.Value() != "/win a" {
		t.Fatalf("%q", m.in.Value())
	}
}

func TestSanitizeAndColors(t *testing.T) {
	if got := sanitize("a\x1b[31mb\x07\tc\u009d"); got != "a[31mb c" {
		t.Fatalf("%q", got)
	}
	if nickColor("#ff0000", "x") != "#ff0000" || nickColor("javascript", "x") == "javascript" {
		t.Fatal("color validation")
	}
	if nickColor("", "Bob") != nickColor("", "bob") {
		t.Fatal("fallback must be stable and case-insensitive")
	}
}

func TestRenderLineAndBar(t *testing.T) {
	l := core.Line{Time: time.Date(2026, 1, 1, 12, 30, 0, 0, time.UTC), Kind: core.LineChat, Nick: "Bob", Text: "hi\x1b[2J there"}
	out := renderLine(l, 80)
	if !strings.Contains(out, "12:30") || !strings.Contains(out, "<") || strings.Contains(out, "\x1b[2J") {
		t.Fatalf("%q", out)
	}
	bar := renderBar([]core.WindowInfo{
		{ID: core.WindowID{Net: "twitch", Name: core.StatusWindow}},
		{ID: core.WindowID{Net: "twitch", Name: "#a"}, Unread: 3},
	}, core.WindowID{Net: "twitch", Name: core.StatusWindow}, 80)
	if !strings.Contains(bar, "1:twitch") || !strings.Contains(bar, "2:#a +3") {
		t.Fatalf("%q", bar)
	}
}

func TestInputAboveStatusAtBottom(t *testing.T) {
	m, _ := testModel(t)
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 24 {
		t.Fatalf("view has %d lines, want 24", len(lines))
	}
	if !strings.HasPrefix(lines[22], "> ") || !strings.Contains(lines[23], "connected") && !strings.Contains(lines[23], "offline") {
		t.Fatalf("input must be above the status line:\n%q\n%q", lines[22], lines[23])
	}
}

func TestThemeCommandSwitchesAndPersists(t *testing.T) {
	t.Cleanup(func() { applyTheme(themes[0]) })
	m, c := testModel(t)
	m = typeText(t, m, "/theme farm")
	m, _ = enter(m)
	if theme.Name != "farmland-20" || c.Theme() != "farmland-20" {
		t.Fatalf("theme = %q, config = %q", theme.Name, c.Theme())
	}
	m = typeText(t, m, "/theme nope")
	m, _ = enter(m)
	if theme.Name != "farmland-20" || !strings.Contains(lastLines(c, m.cur), "unknown theme") {
		t.Fatalf("bad theme must be rejected: %s", lastLines(c, m.cur))
	}
}

func lastLines(c *core.Core, id core.WindowID) string {
	var sb strings.Builder
	for _, l := range c.Lines(id) {
		sb.WriteString(l.Text + "\n")
	}
	return sb.String()
}

func TestRenderNicksUsesChatColors(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	out := renderNicks([]core.Member{{Name: "Zoe", Color: "#FF0000"}}, nickPanelWidth, 4)
	if !strings.Contains(out, "38;2;255;0;0") {
		t.Fatalf("member not drawn in its chat colour: %q", out)
	}
}

func TestBarTwitchTabHasNoBackground(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	tw := core.WindowID{Net: "twitch", Name: core.StatusWindow}
	bar := renderBar([]core.WindowInfo{{ID: tw}, {ID: core.WindowID{Net: "twitch", Name: "#a"}}}, tw, 80)
	first, _, _ := strings.Cut(bar, "48;2;")
	if !strings.Contains(first, "38;2;145;70;255") || !strings.Contains(first, "mh\x1b") {
		t.Fatalf("twitch tab must be purple text without background: %q", bar)
	}
	if !strings.Contains(bar, "48;2;") {
		t.Fatalf("other tabs need a background: %q", bar)
	}
}
