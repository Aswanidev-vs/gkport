package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func newModel(ports []PortInfo, sortKey string) model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "port, process, command or user"
	ti.CharLimit = 64
	ti.PlaceholderStyle = faintStyle
	ti.TextStyle = textStyle
	ti.Cursor.Style = accentStyle
	ti.Cursor.TextStyle = accentStyle

	if strings.TrimSpace(sortKey) == "" {
		sortKey = "port"
	}

	return model{
		ports:     ports,
		marked:    make(map[int]int32),
		textInput: ti,
		spinner:   spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		sortKey:   sortKey,
		lastScan:  time.Now(),
	}
}

// chromeLines counts the fixed lines View draws around the list: title, rule,
// column header, protection notice, rule, status and hints. Keeping this constant
// is what stops the footer from shifting the list around as you change modes.
const chromeLines = 7

func (m model) visibleRows() int {
	if m.height <= 0 {
		return 15
	}
	return max(m.height-chromeLines, 3)
}

// Column widths shared by the column header and every row so they cannot drift.
const (
	markerW = 2
	portW   = 5
	pidW    = 6
	nameW   = 20
)

func (m model) columnHeader() string {
	label := func(name, key string) string {
		if m.sortKey == key {
			return textStyle.Render(name)
		}
		return faintStyle.Render(name)
	}
	return "   " +
		padLeft(label("PORT", "port"), portW) + " " +
		padLeft(label("PID", "pid"), pidW) + "  " +
		padRight(label("PROCESS", "name"), nameW) + "  " +
		label("USER", "")
}

func (m model) renderRow(p PortInfo, selected bool) string {
	port := fmt.Sprintf("%*d", portW, p.Port)
	pid := fmt.Sprintf("%*d", pidW, p.PID)
	displayName := shortName(p)
	if p.Container != "" {
		displayName += " [" + p.Container + "]"
	}
	name := padRight(displayName, nameW)

	extra := ""
	if m.showPath {
		extra += "  " + shortCmdline(p)
	}
	if m.showCWD && strings.TrimSpace(p.CWD) != "" {
		extra += "  " + p.CWD
	}
	if m.showBind && strings.TrimSpace(p.BindAddr) != "" {
		extra += "  " + p.BindAddr
	}
	if suffix := detailsSuffix(p); m.showInfo && suffix != "" {
		extra += "  " + suffix
	}

	// A selected row is one unbroken run. lipgloss closes every styled span with a
	// reset, so a background wrapped around per-column styles would not survive
	// them — the bar only holds if the whole row is a single style.
	if selected {
		line := "> " + port + " " + pid + "  " + name + "  " + p.User + extra
		if m.width > 0 {
			line = padRight(ansi.Truncate(line, m.width, "…"), m.width)
		}
		return selRowStyle.Render(line)
	}

	marker, base, portColumn := "  ", textStyle, accentStyle
	if _, ok := m.marked[p.Port]; ok {
		marker = markerCell("●", accentStyle)
	}
	if p.Protected {
		marker, base, portColumn = markerCell("⚠", noticeStyle), dimStyle, dimStyle
	}

	line := marker + " " +
		portColumn.Render(port) + " " +
		dimStyle.Render(pid) + "  " +
		base.Render(name) + "  " +
		base.Render(p.User)
	if extra != "" {
		line += dimStyle.Render(extra)
	}
	if m.width > 0 {
		line = ansi.Truncate(line, m.width, "…")
	}
	return line
}

func (m model) emptyText() string {
	if m.filter != "" {
		return fmt.Sprintf("nothing matches %q", m.filter)
	}
	return "nothing is listening on TCP"
}

func (m model) statusLine() string {
	switch m.mode {
	case modeCustomInput:
		return accentStyle.Render("port") + "  " + m.textInput.View()
	case modeFilter:
		return accentStyle.Render("filter") + "  " + m.textInput.View()
	case modeConfirm:
		if m.killing {
			return m.spinner.View() + "  " + dimStyle.Render(fmt.Sprintf("killing port %d (pid %d)…", m.selected.Port, m.selected.PID))
		}
		if m.selected == nil {
			return dimStyle.Render("nothing selected")
		}
		label := fmt.Sprintf("kill port %d", m.selected.Port)
		if len(m.pendingBatch) > 1 {
			label = fmt.Sprintf("kill %d marked ports", len(m.pendingBatch))
		}
		return dangerStyle.Render(label) +
			dimStyle.Render(fmt.Sprintf("   pid %d   %s   %s", m.selected.PID, shortName(*m.selected), m.selected.User))
	}
	if m.status != "" {
		return dimStyle.Render(m.status)
	}
	visible := m.visiblePorts()
	if len(visible) == 0 {
		return m.refreshBadge()
	}
	return faintStyle.Render(fmt.Sprintf("%d / %d", m.cursor+1, len(visible))) + "   " + m.refreshBadge()
}

// refreshBadge reports the rescan state on the existing status line. Without it a
// stale list looks exactly like a live one, and the whole point of the tick loop
// is that the user can trust what the row says before pressing Enter.
func (m model) refreshBadge() string {
	switch {
	case m.stale:
		return noticeStyle.Render("stale list")
	case m.scanFailed:
		return noticeStyle.Render("rescan failed")
	case m.lastScan.IsZero():
		return faintStyle.Render("scanning…")
	default:
		return faintStyle.Render("refreshed " + refreshAge(time.Since(m.lastScan)) + " ago")
	}
}

// refreshAge renders the gap since the last adopted scan; sub-second reads "<1s"
// so a healthy loop never looks frozen.
func refreshAge(d time.Duration) string {
	if d < time.Second {
		return "<1s"
	}
	return humanDur(d)
}

func (m model) protectionLine() string {
	if m.mode != modeBrowse {
		return ""
	}
	visible := m.visiblePorts()
	if m.cursor >= len(visible) {
		return ""
	}
	p := visible[m.cursor]
	if p.Protected {
		return noticeStyle.Render(protectedNotice(p))
	}
	if note := exposureNote(p); note != "" {
		return noticeStyle.Render(note)
	}
	return ""
}

func hintLine(mode appMode, filtering bool) string {
	type hint struct{ key, label string }
	var hints []hint
	switch mode {
	case modeCustomInput:
		hints = []hint{{"enter", "lookup"}, {"esc", "back"}}
	case modeFilter:
		hints = []hint{{"enter", "apply"}, {"esc", "clear"}}
	case modeConfirm:
		hints = []hint{{"y", "confirm"}, {"any other", "cancel"}}
	default:
		hints = []hint{
			{"↑↓", "move"}, {"space", "mark"}, {"↵", "kill"}, {"/", "filter"}, {"a", "port"},
			{"r", "refresh"}, {"p", "path"}, {"c", "cwd"}, {"b", "bind"}, {"i", "info"}, {"s", "sort"}, {"q", "quit"},
		}
		if filtering {
			hints = append(hints, hint{"esc", "clear filter"})
		}
	}
	parts := make([]string, 0, len(hints))
	for _, h := range hints {
		parts = append(parts, dimStyle.Render(h.key)+" "+faintStyle.Render(h.label))
	}
	return strings.Join(parts, "   ")
}

// visiblePorts applies the live filter over the scanned ports; navigation and
// rendering both operate on this slice.
func (m model) visiblePorts() []PortInfo {
	if m.filter == "" {
		return m.ports
	}
	f := strings.ToLower(m.filter)
	out := make([]PortInfo, 0, len(m.ports))
	for _, p := range m.ports {
		if strings.Contains(strings.ToLower(shortName(p)), f) ||
			strings.Contains(strings.ToLower(shortCmdline(p)), f) ||
			strings.Contains(strings.ToLower(p.User), f) ||
			strings.Contains(strconv.Itoa(int(p.PID)), f) ||
			strings.Contains(strconv.Itoa(p.Port), f) {
			out = append(out, p)
		}
	}
	return out
}

func (m *model) clampCursor() {
	n := len(m.visiblePorts())
	switch {
	case n == 0:
		m.cursor = 0
	case m.cursor >= n:
		m.cursor = n - 1
	case m.cursor < 0:
		m.cursor = 0
	}
}

// reselectIndex re-anchors the cursor after the rows moved underneath it. The
// cursor is an index, so a rescan that inserts or drops a row silently shifts the
// highlight onto a different socket — and Enter would then kill the wrong
// process. want is the row that was selected before the refresh.
func reselectIndex(ports []PortInfo, cursor int, want PortInfo) int {
	if want.Port > 0 {
		for i, p := range ports {
			if p.Port != want.Port {
				continue
			}
			// A port can be rebound to another process between scans; matching the
			// PID keeps the highlight from following it to an unrelated owner.
			if want.PID <= 0 || p.PID == want.PID {
				return i
			}
		}
	}
	// That port is gone: stay where we were and let the bounds clamp win.
	return max(0, min(cursor, len(ports)-1))
}

// applyScan installs a fresh scan while keeping the highlight on the port the
// user was looking at.
func (m *model) applyScan(ports []PortInfo) {
	visible := m.visiblePorts()
	want := PortInfo{}
	if m.cursor >= 0 && m.cursor < len(visible) {
		want = visible[m.cursor]
	}
	m.ports = ports
	m.cursor = reselectIndex(m.visiblePorts(), m.cursor, want)
}
func (m *model) cycleSort() {
	switch m.sortKey {
	case "port":
		m.sortKey = "pid"
	case "pid":
		m.sortKey = "name"
	default:
		m.sortKey = "port"
	}
	sortPorts(m.ports, m.sortKey)
	m.status = "sorted by " + m.sortKey
	m.clampCursor()
}

func cpuTickCmd() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return cpuTickMsg{} })
}

func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{refreshTickCmd()}
	if m.cache != nil {
		cmds = append(cmds, cpuTickCmd())
	}
	return tea.Batch(cmds...)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		// Ctrl+C must quit from every mode; a bare "q" stays mode-local so it
		// remains typeable in the text inputs.
		if msg.String() == "ctrl+c" {
			m.quitting = true
			return m, tea.Quit
		}
		switch m.mode {
		case modeBrowse:
			return m.updateBrowse(msg)
		case modeCustomInput:
			return m.updateCustomInput(msg)
		case modeConfirm:
			return m.updateConfirm(msg)
		case modeFilter:
			return m.updateFilter(msg)
		}
	case tea.MouseMsg:
		// Only the wheel is bound; without it a mouse-driven terminal gives no
		// way to scroll the list at all.
		if msg.Action != tea.MouseActionPress {
			return m, nil
		}
		if m.mode == modeConfirm || m.mode == modeFilter || m.mode == modeCustomInput {
			return m, nil
		}
		visible := m.visiblePorts()
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.cursor = max(0, m.cursor-1)
		case tea.MouseButtonWheelDown:
			m.cursor = max(0, min(len(visible)-1, m.cursor+1))
		default:
			return m, nil
		}
		m.status = ""
		return m, nil
	case tea.WindowSizeMsg:
		m.height = msg.Height
		m.width = msg.Width
		m.textInput.Width = max(20, m.width-4)
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case killResultMsg:
		m.killing = false
		m.mode = modeBrowse
		m.selected = nil
		m.marked = make(map[int]int32)
		m.pendingBatch = nil
		if msg.err != nil {
			m.status = "Error: " + errText(msg.err)
			return m, nil
		}
		m.status = msg.message
		m.scanning = true
		return m, scanPortsCmd(m.sortKey)
	case refreshTickMsg:
		// Re-arm before anything can bail out: the heartbeat has to survive a
		// skipped beat.
		cmd := refreshTickCmd()
		if m.killing || m.mode == modeConfirm {
			return m, cmd
		}
		if len(m.marked) > 0 {
			// Freeze row order while the user is selecting a batch, but keep CPU ticking.
			return m, cmd
		}
		if m.scanning {
			return m, cmd
		}
		m.scanning = true
		return m, tea.Batch(cmd, scanPortsCmd(m.sortKey))
	case cpuTickMsg:
		cmd := cpuTickCmd()
		if m.cache == nil {
			return m, cmd
		}
		return m, tea.Batch(cmd, cpuSampleCmd(m.cache))
	case cpuMsg:
		if msg.values == nil {
			return m, nil
		}
		for i := range m.ports {
			if v, ok := msg.values[m.ports[i].PID]; ok {
				m.ports[i].CPUPercent = v
				m.ports[i].CPUValid = true
			}
		}
		return m, nil
	case portsMsg:
		m.scanning = false
		if msg.err != nil {
			m.scanFailed = true
			m.refreshFail++
			if m.refreshFail >= 3 {
				m.stale = true
			}
			return m, nil
		}
		if m.killing || m.mode == modeConfirm {
			return m, nil
		}
		m.applyScan(msg.ports)
		m.scanFailed = false
		m.stale = false
		m.refreshFail = 0
		m.lastScan = time.Now()
		// Drop marks for ports that vanished.
		visible := m.visiblePorts()
		alive := make(map[int]bool)
		for _, p := range visible {
			alive[p.Port] = true
		}
		for port := range m.marked {
			if !alive[port] {
				delete(m.marked, port)
			}
		}
		if m.cache != nil {
			pids := make(map[int32]bool)
			for _, p := range m.ports {
				pids[p.PID] = true
			}
			m.cache.keepAlive(pids)
		}
		return m, nil
	}

	return m, nil
}
func (m model) updateBrowse(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	visible := m.visiblePorts()
	switch msg.String() {
	case "q":
		m.quitting = true
		return m, tea.Quit
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
			m.status = ""
		}
	case "down", "j":
		if m.cursor < len(visible)-1 {
			m.cursor++
			m.status = ""
		}
	case "home", "g":
		m.cursor = 0
		m.status = ""
	case "end", "G":
		m.cursor = max(0, len(visible)-1)
		m.status = ""
	case "pgup":
		m.cursor = max(0, m.cursor-m.visibleRows())
		m.status = ""
	case "pgdown":
		m.cursor = max(0, min(len(visible)-1, m.cursor+m.visibleRows()))
		m.status = ""
	case "p":
		m.showPath = !m.showPath
		m.status = "command line " + onOff(m.showPath)
		return m, nil
	case "i":
		m.showInfo = !m.showInfo
		m.status = "process details " + onOff(m.showInfo)
		return m, nil
	case "esc":
		if len(m.marked) > 0 {
			m.marked = make(map[int]int32)
			m.pendingBatch = nil
			m.status = "Marks cleared."
			return m, nil
		}
		if m.filter != "" {
			m.filter = ""
			m.clampCursor()
			m.status = "Filter cleared."
		}
		return m, nil
	case "r":
		if m.scanning {
			return m, nil
		}
		m.scanning = true
		m.status = "Rescanning…"
		return m, scanPortsCmd(m.sortKey)
	case " ":
		if len(visible) == 0 {
			return m, nil
		}
		sel := visible[m.cursor]
		if sel.Protected {
			return m, nil
		}
		if _, ok := m.marked[sel.Port]; ok {
			delete(m.marked, sel.Port)
		} else {
			m.marked[sel.Port] = sel.PID
		}
		m.status = fmt.Sprintf("%d marked", len(m.marked))
		return m, nil
	case "ctrl+a":
		for _, p := range visible {
			if p.Protected {
				continue
			}
			m.marked[p.Port] = p.PID
		}
		m.status = fmt.Sprintf("%d marked", len(m.marked))
		return m, nil
	case "c":
		m.showCWD = !m.showCWD
		m.status = "working directory " + onOff(m.showCWD)
		return m, nil
	case "b":
		m.showBind = !m.showBind
		m.status = "bind address " + onOff(m.showBind)
		return m, nil
	case "s":
		m.cycleSort()
		return m, nil
	case "/":
		m.mode = modeFilter
		m.textInput.SetValue("")
		m.textInput.Placeholder = "Filter by port, name, or command…"
		m.textInput.Focus()
		return m, textinput.Blink
	case "a":
		m.mode = modeCustomInput
		m.textInput.SetValue("")
		m.textInput.Placeholder = "Enter any listening port, e.g. 5173"
		m.textInput.Focus()
		return m, textinput.Blink
	case "enter":
		if len(visible) == 0 {
			m.status = m.emptyText()
			return m, nil
		}
		// Batch kill when rows are marked.
		if len(m.marked) > 0 {
			var targets []PortInfo
			for _, p := range visible {
				if _, ok := m.marked[p.Port]; ok {
					targets = append(targets, p)
				}
			}
			if len(targets) == 0 {
				m.status = "nothing marked"
				return m, nil
			}
			for _, t := range targets {
				if r := protectReason(t); r != "" {
					m.status = "refused: " + r
					return m, nil
				}
			}
			m.selected = &targets[0]
			m.pendingBatch = targets
			m.mode = modeConfirm
			m.status = ""
			return m, nil
		}
		selected := visible[m.cursor]
		if selected.Protected {
			return m, nil
		}
		m.selected = &selected
		m.mode = modeConfirm
		m.status = ""
	}

	return m, nil
}

func (m model) updateFilter(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		m.textInput.Blur()
		m.filter = ""
		m.clampCursor()
		m.status = ""
		return m, nil
	case "enter":
		m.mode = modeBrowse
		m.textInput.Blur()
		m.status = ""
		m.clampCursor()
		return m, nil
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	m.filter = strings.TrimSpace(m.textInput.Value())
	m.clampCursor()
	return m, cmd
}

func (m model) updateCustomInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		m.textInput.Blur()
		m.status = ""
		return m, nil
	case "enter":
		value := strings.TrimSpace(m.textInput.Value())
		portNum, err := strconv.Atoi(value)
		if err != nil || portNum <= 0 || portNum > 65535 {
			m.status = "enter a port between 1 and 65535"
			return m, nil
		}

		info, err := findListeningPort(portNum)
		if err != nil {
			m.status = "Error: " + err.Error()
			return m, nil
		}
		if info == nil {
			m.status = fmt.Sprintf("port %d is not listening", portNum)
			return m, nil
		}
		if info.Protected {
			m.textInput.Blur()
			m.mode = modeBrowse
			m.status = protectedNotice(*info)
			return m, nil
		}

		m.selected = info
		m.mode = modeConfirm
		m.textInput.Blur()
		m.status = ""
		return m, nil
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m model) updateConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.killing {
		return m, nil
	}
	if strings.ToLower(msg.String()) == "y" {
		m.killing = true
		if len(m.pendingBatch) > 0 {
			targets := m.pendingBatch
			return m, tea.Batch(m.spinner.Tick, func() tea.Msg {
				killed, failed, err := killBatch(targets, false, false, false)
				if err != nil {
					return killResultMsg{err: err, ports: portsOf(targets)}
				}
				msg := fmt.Sprintf("Killed %d process(es)", killed)
				if failed > 0 {
					msg += fmt.Sprintf("; %d failed", failed)
				}
				return killResultMsg{message: msg, ports: portsOf(targets)}
			})
		}
		portNum := m.selected.Port
		return m, tea.Batch(m.spinner.Tick, func() tea.Msg {
			info, err := killPortByNumber(portNum)
			if err != nil {
				return killResultMsg{err: err, port: portNum}
			}
			return killResultMsg{message: fmt.Sprintf("killed port %d (pid %d)", info.Port, info.PID), port: info.Port}
		})
	}
	// Any other key cancels; a stray keypress must never fire a kill.
	m.mode = modeBrowse
	m.selected = nil
	m.pendingBatch = nil
	m.status = "kill cancelled"
	return m, nil
}

func (m model) View() string {
	if m.quitting {
		return ""
	}

	if m.width > 0 && (m.width < 40 || m.height < 10) {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			noticeStyle.Render("Terminal too small — resize to at least 40×10"))
	}

	visible := m.visiblePorts()
	rows := m.visibleRows()

	// The list region always occupies exactly `rows` lines, so entering filter or
	// confirm mode never nudges the content under the cursor.
	list := make([]string, 0, rows)
	if len(visible) == 0 {
		list = append(list, dimStyle.Render("  "+m.emptyText()))
	} else {
		start := max(0, m.cursor-rows+1)
		end := min(len(visible), start+rows)
		for i := start; i < end; i++ {
			active := i == m.cursor
			if m.mode == modeConfirm {
				active = m.selected != nil && visible[i].Port == m.selected.Port
			}
			list = append(list, m.renderRow(visible[i], active))
		}
	}
	for len(list) < rows {
		list = append(list, "")
	}

	hints := hintLine(m.mode, m.filter != "")

	lines := make([]string, 0, chromeLines+rows)
	lines = append(lines,
		m.titleLine(visible),
		rule(m.width),
		m.columnHeader(),
	)
	lines = append(lines, list...)
	lines = append(lines, m.protectionLine(), rule(m.width), m.statusLine(), hints)

	return strings.Join(lines, "\n")
}

func (m model) titleLine(visible []PortInfo) string {
	left := titleStyle.Render("gkport") + faintStyle.Render(" "+version)

	summary := fmt.Sprintf("%d killable", len(visible)-countProtected(visible))
	if m.filter != "" {
		summary = fmt.Sprintf("%d of %d", len(visible), len(m.ports))
	}
	if len(m.marked) > 0 {
		summary += fmt.Sprintf(" · %d marked", len(m.marked))
	}
	right := dimStyle.Render(summary)
	if protected := countProtected(visible); protected > 0 {
		right += faintStyle.Render("   ") + noticeStyle.Render(fmt.Sprintf("%d protected", protected))
	}

	gap := 1
	if m.width > 0 {
		gap = max(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	}
	return left + strings.Repeat(" ", gap) + right
}

func runInteractive(ports []PortInfo, sortKey string) error {
	m := newModel(ports, sortKey)
	m.cache = &ProcCache{}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	return err
}
