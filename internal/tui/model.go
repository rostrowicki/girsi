package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/rostrowicki/girsi/internal/core"
)

type coreEventMsg core.Event
type execDoneMsg struct {
	err   error
	focus core.WindowID // window to switch to, if set
}

const maxHistory = 200

// Model is the bubbletea model.
type Model struct {
	c      *core.Core
	ctx    context.Context
	events <-chan core.Event

	cur  core.WindowID
	wins []core.WindowInfo
	vp   viewport.Model
	in   textinput.Model
	w, h int

	hist    []string
	histPos int // == len(hist) when not browsing history

	comp completion

	showNicks bool // member list panel, toggled with Alt+N
}

// completion is the state of a Tab cycle; any other key resets it.
type completion struct {
	base  string // input before the completed word
	cands []string
	idx   int
}

// complete replaces the last word with the next (or previous) candidate.
func (m *Model) complete(delta int) {
	if m.comp.cands == nil {
		in := m.in.Value()
		start, cands := m.c.Complete(m.cur, in)
		if len(cands) == 0 {
			return
		}
		m.comp = completion{base: in[:start], cands: cands, idx: -1}
		if delta < 0 {
			m.comp.idx = 0
		}
	}
	n := len(m.comp.cands)
	m.comp.idx = (m.comp.idx + delta + n) % n
	m.in.SetValue(m.comp.base + m.comp.cands[m.comp.idx])
	m.in.CursorEnd()
}

// Run starts the TUI and blocks until the user quits. The core must already be started.
func Run(ctx context.Context, c *core.Core) error {
	events, cancel := c.Subscribe()
	defer cancel()
	_, err := tea.NewProgram(New(ctx, c, events), tea.WithAltScreen(), tea.WithContext(ctx)).Run()
	if errors.Is(err, context.Canceled) || errors.Is(err, tea.ErrProgramKilled) {
		return nil
	}
	return err
}

func New(ctx context.Context, c *core.Core, events <-chan core.Event) Model {
	t, themeErr := findTheme(c.Theme())
	if themeErr != nil {
		t = themes[0]
	}
	applyTheme(t)
	in := textinput.New()
	in.Prompt = "> "
	in.Focus()
	in.CharLimit = 500 // Twitch message limit
	styleInput(&in)
	m := Model{c: c, ctx: ctx, events: events, in: in, vp: viewport.New(80, 20)}
	m.wins = c.Windows()
	m.cur = m.initialWindow()
	if themeErr != nil && m.cur != (core.WindowID{}) {
		c.Report(m.cur, core.LineError, themeErr.Error())
	}
	c.MarkRead(m.cur)
	return m
}

// styleInput paints the input line with the theme; every segment carries the background so no gaps show.
func styleInput(in *textinput.Model) {
	base := lipgloss.NewStyle().Background(lipgloss.Color(theme.InputBG))
	in.TextStyle = base.Foreground(lipgloss.Color(theme.InputFG))
	in.PromptStyle = base.Foreground(lipgloss.Color(theme.Highlite))
	in.PlaceholderStyle = base.Foreground(lipgloss.Color(theme.Dim))
	in.Cursor.Style = base.Foreground(lipgloss.Color(theme.InputFG)).Reverse(true)
	in.Cursor.TextStyle = in.TextStyle
}

func (m Model) initialWindow() core.WindowID {
	for _, w := range m.wins {
		if w.ID.IsChannel() {
			return w.ID
		}
	}
	if len(m.wins) > 0 {
		return m.wins[0].ID
	}
	return core.WindowID{}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, m.waitEvent())
}

func (m Model) waitEvent() tea.Cmd {
	return func() tea.Msg {
		select {
		case ev, ok := <-m.events:
			if !ok {
				return nil
			}
			return coreEventMsg(ev)
		case <-m.ctx.Done():
			return tea.Quit()
		}
	}
}

func (m Model) exec(id core.WindowID, text string) tea.Cmd {
	return func() tea.Msg {
		err := m.c.Exec(m.ctx, id, text)
		done := execDoneMsg{err: err}
		if target, ok := core.JoinTarget(id, text); ok && err == nil {
			done.focus = target
		}
		return done
	}
}

func (m *Model) nickPanel() bool { return m.showNicks && m.cur.IsChannel() && m.w > nickPanelWidth*2 }

// layout sizes the viewport and input for the terminal and the optional member list.
func (m *Model) layout() {
	w := m.w
	if m.nickPanel() {
		w -= nickPanelWidth
	}
	m.vp.Width, m.vp.Height = w, max(m.h-3, 1)
	m.in.Width = max(m.w-3, 1)
}

func (m *Model) refresh() {
	atBottom := m.vp.AtBottom()
	lines := m.c.Lines(m.cur)
	var sb strings.Builder
	for i, l := range lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(renderLine(l, m.vp.Width))
	}
	m.vp.SetContent(sb.String())
	if atBottom {
		m.vp.GotoBottom()
	}
}

func (m *Model) switchTo(id core.WindowID) {
	if id == m.cur || id == (core.WindowID{}) {
		return
	}
	m.cur = id
	m.c.MarkRead(id)
	m.wins = m.c.Windows()
	m.layout()
	m.vp.GotoBottom()
	m.refresh()
	m.vp.GotoBottom()
}

func (m *Model) cycle(delta int) {
	m.wins = m.c.Windows()
	for i, w := range m.wins {
		if w.ID == m.cur {
			m.switchTo(m.wins[(i+delta+len(m.wins))%len(m.wins)].ID)
			return
		}
	}
	if len(m.wins) > 0 {
		m.switchTo(m.wins[0].ID)
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.layout()
		m.refresh()
		m.vp.GotoBottom()
		return m, nil

	case coreEventMsg:
		m.wins = m.c.Windows()
		ev := core.Event(msg)
		switch {
		case ev.Kind == core.EvWindowClosed && ev.Window == m.cur:
			m.cur = core.WindowID{}
			m.switchTo(core.WindowID{Net: ev.Window.Net, Name: core.StatusWindow})
		case ev.Kind == core.EvLine && ev.Window == m.cur:
			m.c.MarkRead(m.cur)
			m.wins = m.c.Windows()
			m.refresh()
		}
		if ev.Kind == core.EvLine && ev.Line.Highlight {
			return m, tea.Batch(m.waitEvent(), bell)
		}
		return m, m.waitEvent()

	case execDoneMsg:
		if errors.Is(msg.err, core.ErrQuit) {
			return m, tea.Quit
		}
		if msg.focus != (core.WindowID{}) {
			m.wins = m.c.Windows()
			m.switchTo(msg.focus)
		}
		return m, nil

	case tea.KeyMsg:
		k := msg.String()
		if k == "tab" || k == "shift+tab" {
			if k == "tab" {
				m.complete(1)
			} else {
				m.complete(-1)
			}
			return m, nil
		}
		m.comp = completion{}
		switch k {
		case "ctrl+c":
			return m, tea.Quit
		case "alt+n":
			m.showNicks = !m.showNicks
			m.layout()
			m.refresh()
			return m, nil
		case "alt+w":
			if m.cur.IsChannel() {
				return m, m.exec(m.cur, "/part")
			}
			return m, nil
		case "ctrl+n", "alt+right":
			m.cycle(1)
			return m, nil
		case "ctrl+p", "alt+left":
			m.cycle(-1)
			return m, nil
		case "pgup", "ctrl+u":
			var cmd tea.Cmd
			m.vp, cmd = m.vp.Update(tea.KeyMsg{Type: tea.KeyPgUp})
			return m, cmd
		case "pgdown", "ctrl+d":
			var cmd tea.Cmd
			m.vp, cmd = m.vp.Update(tea.KeyMsg{Type: tea.KeyPgDown})
			return m, cmd
		case "up":
			m.history(-1)
			return m, nil
		case "down":
			m.history(1)
			return m, nil
		case "enter":
			return m.submit()
		}
		if msg.Alt && len(msg.Runes) == 1 && msg.Runes[0] >= '1' && msg.Runes[0] <= '9' {
			if n := int(msg.Runes[0] - '1'); n < len(m.wins) {
				m.switchTo(m.wins[n].ID)
			}
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.in, cmd = m.in.Update(msg)
	return m, cmd
}

func (m Model) submit() (tea.Model, tea.Cmd) {
	text := strings.TrimSpace(m.in.Value())
	m.in.Reset()
	if text == "" {
		return m, nil
	}
	if len(m.hist) == 0 || m.hist[len(m.hist)-1] != text {
		m.hist = append(m.hist, text)
		if len(m.hist) > maxHistory {
			m.hist = m.hist[1:]
		}
	}
	m.histPos = len(m.hist)

	if cmd, arg, _ := strings.Cut(text, " "); cmd == "/theme" {
		m.setTheme(strings.TrimSpace(arg))
		return m, nil
	}
	if cmd, arg, _ := strings.Cut(text, " "); cmd == "/win" || cmd == "/window" {
		m.wins = m.c.Windows()
		if id, ok := resolveWindow(m.wins, arg); ok {
			m.switchTo(id)
		} else {
			m.c.Report(m.cur, core.LineError, "no such window: "+strings.TrimSpace(arg)+" (/win lists numbers in the bar)")
		}
		return m, nil
	}
	return m, m.exec(m.cur, text)
}

// setTheme switches the theme (or lists them without an argument) and saves the choice.
func (m *Model) setTheme(name string) {
	if name == "" {
		m.c.Report(m.cur, core.LineStatus, "theme: "+theme.Name+" (available: "+strings.Join(themeNames(), ", ")+"; /theme <name> switches)")
		return
	}
	t, err := findTheme(name)
	if err != nil {
		m.c.Report(m.cur, core.LineError, err.Error())
		return
	}
	applyTheme(t)
	styleInput(&m.in)
	m.refresh()
	if msg, err := m.c.SetConfig("theme", t.Name); err != nil {
		m.c.Report(m.cur, core.LineError, err.Error())
	} else {
		m.c.Report(m.cur, core.LineStatus, "theme "+t.Name+": "+msg)
	}
}

func (m *Model) history(delta int) {
	if len(m.hist) == 0 {
		return
	}
	m.histPos = min(max(m.histPos+delta, 0), len(m.hist))
	if m.histPos == len(m.hist) {
		m.in.SetValue("")
	} else {
		m.in.SetValue(m.hist[m.histPos])
	}
	m.in.CursorEnd()
}

func (m Model) View() string {
	if m.w == 0 {
		return "starting..."
	}
	state := "offline"
	if m.c.Connected(m.cur.Net) {
		state = "connected"
	}
	status := lipgloss.NewStyle().Width(m.w).MaxWidth(m.w).Background(lipgloss.Color(theme.StatusBG)).Foreground(lipgloss.Color(theme.StatusFG)).
		Render(fmt.Sprintf(" [%s] %s (%s)", sanitize(m.cur.Net), sanitize(m.cur.Name), state))
	input := lipgloss.NewStyle().Width(m.w).MaxWidth(m.w).Background(lipgloss.Color(theme.InputBG)).Render(m.in.View())
	body := m.vp.View()
	if m.nickPanel() {
		body = lipgloss.JoinHorizontal(lipgloss.Top, body, renderNicks(m.c.Members(m.cur), nickPanelWidth, m.vp.Height))
	}
	return lipgloss.JoinVertical(lipgloss.Left,
		renderBar(m.wins, m.cur, m.w),
		body,
		input,
		status,
	)
}

// bell rings the terminal bell to announce a mention.
func bell() tea.Msg {
	os.Stdout.WriteString("\a")
	return nil
}
