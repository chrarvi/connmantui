package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type tickMsg time.Time

type loadedMsg struct {
	snap Snapshot
	err  error
}

type actionMsg struct {
	okText string
	err    error
}

type model struct {
	snap      Snapshot
	loaded    bool
	loadErr   error
	cursor    int
	offset    int
	selected  string
	width     int
	height    int
	status    string
	statusErr bool
	busy      bool

	prompting bool
	promptFor Service
	input     []rune
	promptErr string
}

var (
	colGreen  = lipgloss.Color("2")
	colRed    = lipgloss.Color("1")
	colYellow = lipgloss.Color("3")
	colCyan   = lipgloss.Color("6")
	colGray   = lipgloss.Color("8")

	styleTitle    = lipgloss.NewStyle().Bold(true)
	styleDim      = lipgloss.NewStyle().Foreground(colGray)
	styleGood     = lipgloss.NewStyle().Foreground(colGreen)
	styleBad      = lipgloss.NewStyle().Foreground(colRed)
	styleWarn     = lipgloss.NewStyle().Foreground(colYellow)
	styleType     = lipgloss.NewStyle().Foreground(colCyan)
	styleSelected = lipgloss.NewStyle().Bold(true).Reverse(true)
)

func (m model) Init() tea.Cmd {
	return tea.Batch(refreshCmd(), tickCmd())
}

func tickCmd() tea.Cmd {
	return tea.Tick(3*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func refreshCmd() tea.Cmd {
	return func() tea.Msg {
		snap, err := loadSnapshot()
		return loadedMsg{snap: snap, err: err}
	}
}

func actionCmd(okText string, fn func() error) tea.Cmd {
	return func() tea.Msg {
		return actionMsg{okText: okText, err: fn()}
	}
}

func passphraseCmd(id, name, passphrase string) tea.Cmd {
	return func() tea.Msg {
		if err := connectWithPassphrase(id, passphrase); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{okText: "Connected to " + name}
	}
}

func (m model) current() (Service, bool) {
	if m.cursor < 0 || m.cursor >= len(m.snap.Services) {
		return Service{}, false
	}
	return m.snap.Services[m.cursor], true
}

func (m model) technology(typ string) (Technology, bool) {
	for _, t := range m.snap.Technologies {
		if t.Type == typ {
			return t, true
		}
	}
	return Technology{}, false
}

func (m model) helpLines() []string {
	if m.prompting {
		return []string{"type passphrase · enter connect · esc cancel"}
	}
	full := "↑↓/jk move · enter connect · d disconnect · s scan · w/e power · o offline · r refresh · q quit"
	w := m.width
	if w <= 0 {
		w = 80
	}
	if ansi.StringWidth(full) <= w {
		return []string{full}
	}
	return []string{
		"↑↓/jk move · enter connect · d disconnect · s scan",
		"w/e power · o offline · r refresh · q quit",
	}
}

func (m model) listHeight() int {
	h := m.height
	if h <= 0 {
		h = 24
	}
	// header + tech line + services title + status line + help lines
	lh := h - 4 - len(m.helpLines())
	if lh < 1 {
		lh = 1
	}
	return lh
}

func (m *model) adjustOffset() {
	lh := m.listHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+lh {
		m.offset = m.cursor - lh + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
	maxOff := len(m.snap.Services) - lh
	if maxOff < 0 {
		maxOff = 0
	}
	if m.offset > maxOff {
		m.offset = maxOff
	}
}

func (m *model) applySnapshot(snap Snapshot) {
	m.snap = snap
	m.loaded = true

	if len(snap.Services) == 0 {
		m.cursor = 0
		m.offset = 0
		m.selected = ""
		return
	}

	found := false
	if m.selected != "" {
		for i, s := range snap.Services {
			if s.ID == m.selected {
				m.cursor = i
				found = true
				break
			}
		}
	}
	if !found {
		if m.cursor >= len(snap.Services) {
			m.cursor = len(snap.Services) - 1
		}
		if m.cursor < 0 {
			m.cursor = 0
		}
		m.selected = snap.Services[m.cursor].ID
	}
	m.adjustOffset()
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.adjustOffset()
		return m, nil

	case tickMsg:
		return m, tea.Batch(refreshCmd(), tickCmd())

	case loadedMsg:
		if msg.err != nil {
			m.loadErr = msg.err
			return m, nil
		}
		m.loadErr = nil
		m.applySnapshot(msg.snap)
		return m, nil

	case actionMsg:
		m.busy = false
		if msg.err != nil {
			m.status = msg.err.Error()
			m.statusErr = true
		} else {
			m.status = msg.okText
			m.statusErr = false
		}
		return m, refreshCmd()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyCtrlC {
		return m, tea.Quit
	}

	if m.prompting {
		return m.handlePromptKey(msg)
	}

	// Fast input can arrive as several runes in one key message; handle
	// each one so navigation and shortcuts don't get dropped.
	if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 {
		var cmds []tea.Cmd
		for _, r := range msg.Runes {
			if r == 'q' {
				return m, tea.Quit
			}
			next, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			m = next.(model)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
			if m.prompting || m.busy {
				break
			}
		}
		return m, tea.Batch(cmds...)
	}

	switch msg.String() {
	case "q":
		return m, tea.Quit

	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
			m.selected = m.snap.Services[m.cursor].ID
			m.adjustOffset()
		}
		return m, nil

	case "down", "j":
		if m.cursor < len(m.snap.Services)-1 {
			m.cursor++
			m.selected = m.snap.Services[m.cursor].ID
			m.adjustOffset()
		}
		return m, nil

	case "r":
		m.status = "Refreshing..."
		m.statusErr = false
		return m, refreshCmd()

	case "enter":
		if m.busy {
			return m, nil
		}
		svc, ok := m.current()
		if !ok {
			return m, nil
		}
		name := svc.DisplayName()
		if svc.Online {
			m.status = fmt.Sprintf("%s is already connected (d to disconnect)", name)
			m.statusErr = false
			return m, nil
		}
		if svc.NeedsPassphrase() && !svc.Favorite {
			m.prompting = true
			m.promptFor = svc
			m.input = nil
			m.promptErr = ""
			m.status = ""
			return m, nil
		}
		m.busy = true
		m.status = "Connecting to " + name + "..."
		m.statusErr = false
		return m, actionCmd("Connected to "+name, func() error { return connectService(svc.ID) })

	case "d":
		if m.busy {
			return m, nil
		}
		svc, ok := m.current()
		if !ok {
			return m, nil
		}
		name := svc.DisplayName()
		if !svc.Online {
			m.status = fmt.Sprintf("%s is not connected", name)
			m.statusErr = false
			return m, nil
		}
		m.busy = true
		m.status = "Disconnecting from " + name + "..."
		m.statusErr = false
		return m, actionCmd("Disconnected from "+name, func() error { return disconnectService(svc.ID) })

	case "s":
		if m.busy {
			return m, nil
		}
		if _, ok := m.technology("wifi"); !ok {
			m.status = "No wifi technology found"
			m.statusErr = true
			return m, nil
		}
		m.busy = true
		m.status = "Scanning for WiFi networks..."
		m.statusErr = false
		return m, actionCmd("WiFi scan started", scanWifi)

	case "w":
		return m.toggleTech("wifi", "WiFi")

	case "e":
		return m.toggleTech("ethernet", "Ethernet")

	case "o":
		if m.busy {
			return m, nil
		}
		if m.snap.OfflineMode {
			m.busy = true
			m.status = "Leaving offline mode..."
			m.statusErr = false
			return m, actionCmd("Offline mode disabled", func() error { return setOffline(false) })
		}
		m.busy = true
		m.status = "Entering offline mode..."
		m.statusErr = false
		return m, actionCmd("Offline mode enabled", func() error { return setOffline(true) })
	}

	return m, nil
}

func (m model) toggleTech(typ, label string) (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	tech, ok := m.technology(typ)
	if !ok {
		m.status = "No " + strings.ToLower(label) + " technology found"
		m.statusErr = true
		return m, nil
	}
	enable := !tech.Powered
	word := "Enabling "
	done := label + " enabled"
	if !enable {
		word = "Disabling "
		done = label + " disabled"
	}
	m.busy = true
	m.status = word + label + "..."
	m.statusErr = false
	return m, actionCmd(done, func() error { return setTechnology(typ, enable) })
}

func (m model) handlePromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.prompting = false
		m.input = nil
		m.promptErr = ""
		m.status = "Cancelled"
		m.statusErr = false
		return m, nil

	case tea.KeyEnter:
		if len(m.input) == 0 {
			m.promptErr = "passphrase cannot be empty"
			return m, nil
		}
		svc := m.promptFor
		pass := string(m.input)
		m.prompting = false
		m.input = nil
		m.promptErr = ""
		m.busy = true
		m.status = "Connecting to " + svc.DisplayName() + "..."
		m.statusErr = false
		return m, passphraseCmd(svc.ID, svc.DisplayName(), pass)

	case tea.KeyBackspace:
		if len(m.input) > 0 {
			m.input = m.input[:len(m.input)-1]
		}
		m.promptErr = ""
		return m, nil

	case tea.KeyCtrlU:
		m.input = nil
		m.promptErr = ""
		return m, nil

	case tea.KeyRunes:
		m.input = append(m.input, msg.Runes...)
		m.promptErr = ""
		return m, nil

	case tea.KeySpace:
		m.input = append(m.input, ' ')
		m.promptErr = ""
		return m, nil
	}
	return m, nil
}

func (m model) View() string {
	w := m.width
	if w <= 0 {
		w = 80
	}

	var lines []string
	lines = append(lines, m.renderHeader())
	lines = append(lines, m.renderTechs())

	svcCount := len(m.snap.Services)
	title := "services"
	if svcCount > 0 {
		title = fmt.Sprintf("services (%d)", svcCount)
	}
	lines = append(lines, styleDim.Render(title))

	lh := m.listHeight()
	if len(m.snap.Services) == 0 {
		switch {
		case !m.loaded && m.loadErr == nil:
			lines = append(lines, "  "+styleDim.Render("Loading..."))
		case m.loadErr != nil:
			lines = append(lines, "  "+styleBad.Render("Unable to read connman state: "+m.loadErr.Error()))
		default:
			lines = append(lines, "  "+styleDim.Render("No services. Press s to scan or w to turn on WiFi."))
		}
	} else {
		end := m.offset + lh
		if end > len(m.snap.Services) {
			end = len(m.snap.Services)
		}
		for i := m.offset; i < end; i++ {
			lines = append(lines, m.renderService(m.snap.Services[i], i == m.cursor))
		}
	}

	lines = append(lines, m.renderStatus())
	lines = append(lines, m.helpLines()...)

	for i := range lines {
		if w > 0 {
			lines[i] = ansi.Truncate(lines[i], w, "…")
		}
	}
	return strings.Join(lines, "\n")
}

func (m model) renderHeader() string {
	state := "loading..."
	stateStyled := styleDim.Render(state)
	if m.loaded {
		state = m.snap.State
		if state == "" {
			state = "unknown"
		}
		switch state {
		case "online":
			stateStyled = styleGood.Render("● " + state)
		case "offline":
			stateStyled = styleBad.Render("● " + state)
		default:
			stateStyled = styleWarn.Render("● " + state)
		}
	}
	header := styleTitle.Render("connman") + "  " + stateStyled
	if m.snap.OfflineMode {
		header += "  " + styleWarn.Render("offline mode")
	}
	return header
}

func (m model) renderTechs() string {
	if len(m.snap.Technologies) == 0 {
		return styleDim.Render("tech") + "  " + styleDim.Render("(none)")
	}
	parts := []string{styleDim.Render("tech")}
	for _, t := range m.snap.Technologies {
		name := t.Type
		if name == "" {
			name = strings.ToLower(t.Name)
		}
		if t.Powered {
			parts = append(parts, styleGood.Render("● "+name+" on"))
		} else {
			parts = append(parts, styleDim.Render("○ "+name+" off"))
		}
	}
	return strings.Join(parts, "  ")
}

func (m model) renderService(s Service, selected bool) string {
	info := m.renderServiceInfo(s)
	if selected {
		return styleSelected.Render("› " + info.plain)
	}
	return "  " + info.styled
}

type serviceInfo struct {
	plain  string
	styled string
}

func (m model) renderServiceInfo(s Service) serviceInfo {
	iconPlain := "○"
	iconStyled := styleDim.Render(iconPlain)
	if s.Online {
		iconPlain = "●"
		iconStyled = styleGood.Render(iconPlain)
	}

	name := ansi.Truncate(s.DisplayName(), 24, "…")
	namePadded := name + strings.Repeat(" ", max(0, 24-ansi.StringWidth(name)))

	typ := ansi.Truncate(s.Type, 10, "…")
	typPadded := typ + strings.Repeat(" ", max(0, 10-ansi.StringWidth(typ)))

	var badgePlain, badgeStyled []string
	if s.Online {
		badgePlain = append(badgePlain, "online")
		badgeStyled = append(badgeStyled, styleGood.Render("online"))
	}
	if s.Favorite {
		badgePlain = append(badgePlain, "saved")
		badgeStyled = append(badgeStyled, styleDim.Render("saved"))
	}
	if s.AutoConnect {
		badgePlain = append(badgePlain, "auto")
		badgeStyled = append(badgeStyled, styleDim.Render("auto"))
	}

	prefixPlain := iconPlain + " "
	prefixStyled := iconStyled + " "

	plain := prefixPlain + namePadded + " " + typPadded + " " + strings.Join(badgePlain, " ")
	styled := prefixStyled + namePadded + " " + styleType.Render(typPadded) + " " + strings.Join(badgeStyled, " ")
	return serviceInfo{plain: plain, styled: styled}
}

func (m model) renderStatus() string {
	if m.prompting {
		line := styleTitle.Render("Passphrase for "+m.promptFor.DisplayName()+": ") +
			strings.Repeat("•", len(m.input)) + "█"
		if m.promptErr != "" {
			line += "  " + styleBad.Render(m.promptErr)
		}
		return line
	}
	if m.busy && m.status != "" {
		return styleWarn.Render(m.status)
	}
	if m.status != "" {
		if m.statusErr {
			return styleBad.Render(m.status)
		}
		return styleGood.Render(m.status)
	}
	if m.loadErr != nil {
		return styleBad.Render("Error: " + m.loadErr.Error())
	}
	return ""
}
