package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	sidebarMin = 18
	sidebarMax = 26
	headerH    = 2 // the room line and the rule under it
	footerH    = 3 // the rule, the message field, the key hints
	historyN   = 200
	charLimit  = 400
)

// presenceMsg carries the current online roster to every session.
type presenceMsg []onlineUser

type model struct {
	store *Store
	hub   *Hub
	cl    *client
	st    styles

	out         io.Writer
	inTmux      bool
	pubkey      string
	keyType     string
	fingerprint string
	user        *User // nil until the nick is registered

	stage   int
	nick    textinput.Model
	nickErr error

	channel  int
	msgs     map[string][]Message
	online   []onlineUser
	viewport viewport.Model
	compose  textinput.Model

	notice string // transient feedback from a slash command

	stats        Stats
	ticks        int
	typing       map[string]map[string]time.Time // channel -> who -> last seen
	unread       map[string]int                  // channel -> messages missed
	lastTypingAt time.Time                       // throttles our own typing pings

	width, height int
	ready         bool
}

func newModel(store *Store, hub *Hub, cl *client, st styles, id identity, user *User) model {
	nick := textinput.New()
	nick.Placeholder = "nick"
	nick.CharLimit = 16
	nick.Width = 24
	nick.Prompt = "› "
	// `ssh lazar@host` means they already typed a name; offer it rather than
	// asking again. Only when it is usable — nobody meant to be called "root",
	// and a name someone else already has would just bounce.
	if sug := suggestNick(id.login); sug != "" && sug != "root" && store.NickAvailable(sug) {
		nick.SetValue(sug)
		nick.CursorEnd()
	}

	compose := textinput.New()
	compose.CharLimit = charLimit
	compose.Prompt = "" // View draws the prompt, so the field does not
	// The field's default styles come from the server's own renderer, which
	// has no colour, so an empty field looked like a half-typed message.
	compose.PlaceholderStyle = st.dim
	compose.Cursor.Style = st.r.NewStyle()
	compose.Placeholder = "message #" + channels[0]

	m := model{
		store: store, hub: hub, cl: cl, st: st,
		out:    id.out,
		inTmux: id.inTmux,
		pubkey: id.pubkey, keyType: id.keyType, fingerprint: id.fingerprint,
		user: user,
		nick: nick, compose: compose,
		msgs:   map[string][]Message{},
		typing: map[string]map[string]time.Time{},
		unread: map[string]int{},
	}

	// A key we already know never sees the wizard again.
	if user != nil {
		m.stage = stageChat
		m.compose.Focus()
	} else {
		m.stage = stageWelcome
	}
	return m
}

func (m model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, tick(), altScroll(m.out, true))
}

// altScroll toggles the terminal's alternate-scroll mode, which makes the
// wheel emit arrow keys while the alternate screen is active. That gives us
// wheel scrolling without mouse capture — capture would scroll too, but it
// also steals selection, and you want to be able to copy what someone said.
func altScroll(out io.Writer, on bool) tea.Cmd {
	if out == nil {
		return nil
	}
	seq := "\x1b[?1007l"
	if on {
		seq = "\x1b[?1007h"
	}
	return func() tea.Msg {
		fmt.Fprint(out, seq)
		return nil
	}
}

// tickMsg drives expiry of the "x is typing" line.
type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// sideW widens the sidebar on a roomy window. A fixed 18 columns looks like a
// sliver next to a 200-column transcript.
func (m model) sideW() int {
	if m.width >= 150 {
		return 22
	}
	return sidebarMin
}

// rosterW is the right-hand panel: who is here and the server numbers. It
// only appears when there is room for it, the way a chat app drops its member
// list on a narrow window.
const rosterW = 24

func (m model) showRoster() bool { return m.width >= 110 }

// gutter keeps the transcript off the divider, so text is not glued to the
// edge of the pane.
const gutter = "  "

// narrowW is the point below which the sidebar costs more than it gives. A
// phone in portrait is around 46 columns; the sidebar alone is 18 of them.
const narrowW = 62

// narrow reports whether to drop the sidebar and give the transcript the
// whole width.
func (m model) narrow() bool { return m.width > 0 && m.width < narrowW }

// bodyH is the height shared by the sidebar and the transcript.
func (m model) bodyH() int {
	if h := m.height - headerH - footerH; h > 0 {
		return h
	}
	return 1
}

// chatSize clamps the transcript pane to at least 1x1, so a tiny or size-less
// terminal cannot hand the viewport negative dimensions.
func (m model) chatSize() (w, h int) {
	w = m.width - m.sideW() - 1
	if m.showRoster() {
		w -= rosterW + 1
	}
	if m.narrow() {
		w = m.width
	}
	if w < 1 {
		w = 1
	}
	h = m.bodyH()
	if h < 1 {
		h = 1
	}
	return w, h
}

func (m *model) loadChannel() {
	ch := channels[m.channel]
	if _, ok := m.msgs[ch]; ok {
		return
	}
	msgs, err := m.store.Recent(ch, historyN)
	if err != nil {
		msgs = nil
	}
	m.msgs[ch] = msgs
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var joined bool
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		chatW, chatH := m.chatSize()
		if m.ready {
			m.viewport.Width, m.viewport.Height = chatW, chatH
		} else {
			m.viewport = viewport.New(chatW, chatH)
			m.ready = true
			if m.stage == stageChat {
				m.loadChannel()
				joined = true
			}
		}
		if w := m.fieldW(); w > 0 {
			m.compose.Width = w
		}
		m.renderMessages()
		m.viewport.GotoBottom()
		if joined {
			return m, tea.Batch(m.announce(m.user.Username+" joined"), m.title())
		}
		return m, nil

	case presenceMsg:
		m.online = msg
		return m, nil

	case tickMsg:
		// Stats come from the database, so re-read them occasionally rather
		// than on every frame.
		m.ticks++
		if m.ticks%10 == 1 {
			m.stats = m.store.Stats()
		}
		return m, tick()

	case typingMsg:
		if m.typing[msg.Channel] == nil {
			m.typing[msg.Channel] = map[string]time.Time{}
		}
		m.typing[msg.Channel][msg.User] = time.Now()
		return m, nil

	case recolorMsg:
		// Somebody changed their colour; re-read so it shows everywhere.
		if m.stage == stageChat {
			m.msgs = map[string][]Message{}
			m.loadChannel()
			m.renderMessages()
		}
		return m, nil

	case Message:
		// System notices carry no channel; they belong wherever you are.
		if msg.Kind == KindSystem && msg.Channel == "" {
			msg.Channel = channels[m.channel]
		}
		// Someone who just sent a message is no longer typing.
		if t := m.typing[msg.Channel]; t != nil {
			delete(t, msg.Username)
		}
		// Arrives even mid-onboarding, so the room is already populated by the
		// time the wizard hands over.
		m.msgs[msg.Channel] = append(m.msgs[msg.Channel], msg)
		if msg.Channel != channels[m.channel] && msg.Kind != KindSystem {
			m.unread[msg.Channel]++
		}

		var cmds []tea.Cmd
		if m.stage == stageChat && msg.Kind != KindSystem {
			mentioned := strings.Contains(strings.ToLower(msg.Body),
				"@"+strings.ToLower(m.user.Username))
			if m.wants(msg, mentioned) {
				where := "#" + msg.Channel
				if mentioned {
					where += " · mentioned you"
				}
				cmds = append(cmds, alert(m.out, m.inTmux,
					fmt.Sprintf("%s in %s: %s", msg.Username, where, msg.Body)))
			}
			cmds = append(cmds, m.title())
		}
		if m.stage == stageChat && msg.Channel == channels[m.channel] {
			atBottom := m.viewport.AtBottom()
			m.renderMessages()
			if atBottom {
				m.viewport.GotoBottom()
			}
		}
		return m, tea.Batch(cmds...)

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" || msg.String() == "ctrl+d" {
			return m, tea.Sequence(altScroll(m.out, false), tea.Quit)
		}
		if m.stage != stageChat {
			return m.updateOnboard(msg)
		}
		m.notice = "" // any keypress dismisses the last command's feedback
		switch msg.String() {
		case "tab":
			sw := m.switchChannel(m.channel + 1)
			return sw, sw.title()
		case "shift+tab":
			sw := m.switchChannel(m.channel - 1)
			return sw, sw.title()
		case "enter":
			return m, m.send()
		case "end":
			m.viewport.GotoBottom()
			return m, nil
		case "up", "down", "pgup", "pgdown", "home":
			// Scrolling is keyboard-only now, so these go to the transcript
			// rather than the composer.
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}

	}

	if m.stage != stageChat {
		var cmd tea.Cmd
		m.nick, cmd = m.nick.Update(msg)
		return m, cmd
	}

	var cmds []tea.Cmd
	var cmd tea.Cmd
	if _, isKey := msg.(tea.KeyMsg); isKey {
		// Everything typeable belongs to the composer. Scrolling is handled
		// explicitly above, by name, so the viewport's own keymap — which
		// binds j, k, u and d — never gets to eat a letter.
		m.compose, cmd = m.compose.Update(msg)
		return m, tea.Batch(cmd, m.maybeTyping())
	}
	m.compose, cmd = m.compose.Update(msg)
	cmds = append(cmds, cmd)
	m.viewport, cmd = m.viewport.Update(msg)
	cmds = append(cmds, cmd)
	return m, tea.Batch(cmds...)
}

func (m model) switchChannel(i int) model {
	m.channel = (i + len(channels)) % len(channels)
	delete(m.unread, channels[m.channel])
	m.compose.Placeholder = "message #" + channels[m.channel]
	m.loadChannel()
	m.renderMessages()
	m.viewport.GotoBottom()
	return m
}

// send posts the composer's contents and broadcasts it to every session, this
// one included, so the local echo and everyone else's view agree.
func (m *model) send() tea.Cmd {
	body := strings.TrimSpace(m.compose.Value())
	if body == "" {
		return nil
	}
	m.compose.SetValue("")

	if strings.HasPrefix(body, "/") {
		return m.command(body)
	}

	return m.post(KindMsg, body)
}

// post writes a message and fans it out, this session included, so the local
// echo and everyone else's view agree.
func (m *model) post(kind, body string) tea.Cmd {
	posted, err := m.store.Post(channels[m.channel], m.user, kind, body)
	if err != nil {
		return nil
	}
	hub := m.hub
	return func() tea.Msg {
		hub.broadcast(posted)
		return nil
	}
}

// announce sends an ephemeral system line to everyone. It is never stored, so
// it disappears when people reconnect — which is right for join/leave noise.
func (m *model) announce(text string) tea.Cmd {
	hub := m.hub
	msg := Message{Kind: KindSystem, Body: text, At: time.Now().UTC()}
	return func() tea.Msg {
		hub.broadcast(msg)
		return nil
	}
}

// maybeTyping tells the room we are composing, at most once every 1.5s so a
// fast typist does not flood everyone.
func (m *model) maybeTyping() tea.Cmd {
	if m.compose.Value() == "" || time.Since(m.lastTypingAt) < 1500*time.Millisecond {
		return nil
	}
	m.lastTypingAt = time.Now()
	hub, cl := m.hub, m.cl
	msg := typingMsg{User: m.user.Username, Channel: channels[m.channel]}
	return func() tea.Msg {
		hub.except(cl, msg)
		return nil
	}
}

// typingLine names who is composing right now, expiring silently after 4s.
func (m model) typingLine() string {
	var who []string
	for u, at := range m.typing[channels[m.channel]] {
		if u != m.user.Username && time.Since(at) < 4*time.Second {
			who = append(who, u)
		}
	}
	sort.Strings(who)
	switch len(who) {
	case 0:
		return ""
	case 1:
		return who[0] + " is typing…"
	case 2:
		return who[0] + " and " + who[1] + " are typing…"
	default:
		return "several people are typing…"
	}
}

func (m *model) renderMessages() {
	if !m.ready {
		return
	}
	msgs := m.msgs[channels[m.channel]]
	if len(msgs) == 0 {
		ch := channels[m.channel]
		m.viewport.SetContent(strings.Join([]string{"",
			gutter + m.st.fg("chan").Bold(true).Render("#"+ch),
			gutter + m.st.soft.Render(topics[ch]),
			"",
			gutter + m.st.dim.Render("No messages yet — be the first."),
		}, "\n"))
		return
	}

	// One grid for every row: time, then a right-aligned name column, then the
	// body. Right-aligning the names makes the body's left edge a straight
	// line no matter how long anyone's nick is, and gives emotes and system
	// notices somewhere to put their marker that lines up with the names.
	nickW := 6
	for _, msg := range msgs {
		if msg.Kind == KindMsg && len(msg.Username) > nickW {
			nickW = len(msg.Username)
		}
	}
	if nickW > 12 {
		nickW = 12
	}
	bodyAt := len(gutter) + 5 + 2 + nickW + 2
	indent := strings.Repeat(" ", bodyAt)

	// Cap the measure. A terminal can be 300 columns wide; a line of prose
	// stops being readable long before that.
	wrapW := m.viewport.Width - bodyAt - len(gutter)
	if wrapW > 120 {
		wrapW = 120
	}
	if wrapW < 16 {
		wrapW = 16
	}
	wrap := lipgloss.NewStyle().Width(wrapW)

	// col lays one row on the grid: body wrapped, and hanging to its own
	// column rather than running back under the timestamps.
	col := func(stamp, name, body string) string {
		var out []string
		for i, l := range strings.Split(wrap.Render(body), "\n") {
			if i == 0 {
				out = append(out, gutter+stamp+"  "+name+"  "+l)
			} else {
				out = append(out, indent+l)
			}
		}
		return strings.Join(out, "\n")
	}
	// rightIn pads a value to sit flush against the body column.
	rightIn := func(plain, styled string) string {
		if n := nickW - lipgloss.Width(plain); n > 0 {
			return strings.Repeat(" ", n) + styled
		}
		return styled
	}

	var (
		lines   []string
		prev    Message
		prevDay string
		mention = "@" + strings.ToLower(m.user.Username)
	)
	for _, msg := range msgs {
		if day := msg.At.Local().Format("Mon 2 Jan"); day != prevDay {
			rule := dayRule(day, m.viewport.Width-len(gutter)*2)
			lines = append(lines, "", m.st.divider.Render(gutter+rule), "")
			prevDay = day
			prev = Message{}
		}

		stamp := m.st.dim.Render(msg.At.Local().Format("15:04"))

		switch msg.Kind {
		case KindSystem:
			lines = append(lines, col(stamp,
				rightIn("→", m.st.fg("ok").Render("→")),
				m.st.fg("ok").Render(msg.Body)))
			prev = Message{}
			continue
		case KindEmote:
			lines = append(lines, col(stamp,
				rightIn("✦", m.st.fg("warn").Render("✦")),
				m.st.fg("warn").Render(msg.Username+" "+msg.Body)))
			prev = Message{}
			continue
		}

		name := msg.Username
		if len(name) > nickW {
			name = name[:nickW-1] + "…"
		}
		styled := rightIn(name, m.st.nameOf(msg.Username, msg.Color).Render(name))

		// Consecutive lines from one person within five minutes keep the grid
		// but drop the repetition, so a back-and-forth reads as conversation.
		if prev.Username == msg.Username && prev.Kind == KindMsg &&
			msg.At.Sub(prev.At) < 5*time.Minute {
			stamp = m.st.dim.Render("     ")
			styled = strings.Repeat(" ", nickW)
		}

		line := col(stamp, styled, msg.Body)
		if strings.Contains(strings.ToLower(msg.Body), mention) &&
			msg.Username != m.user.Username {
			line = m.st.fg("you").Render("▌") + strings.TrimPrefix(line, " ")
		}
		lines = append(lines, line)
		prev = msg
	}
	m.viewport.SetContent(strings.Join(lines, "\n"))
}

// shortDur renders a duration the way a status line should: one or two units,
// no decimals, no "0s".
func shortDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

// fieldW is the typing room on the message line: everything right of the rail,
// less the gutters, the prompt and the cursor's own cell.
func (m model) fieldW() int {
	w := m.width - len(gutter)*2 - 3
	if !m.narrow() {
		w -= m.sideW() + 1
	}
	return w
}

// dayRule centres a date inside a horizontal rule.
func dayRule(day string, width int) string {
	label := " " + day + " "
	if width < len(label)+4 {
		return label
	}
	side := (width - len(label)) / 2
	return strings.Repeat("─", side) + label + strings.Repeat("─", width-side-len(label))
}

func (m model) View() string {
	if !m.ready {
		return "\n  connecting…"
	}
	if m.stage != stageChat {
		return m.onboardView()
	}

	key := func(k, what string) string {
		return m.st.fg("key").Render(k) + m.st.dim.Render(" "+what)
	}
	hint := strings.Join([]string{
		key("tab", "room"), key("↑↓", "scroll"),
		key("/help", "commands"), key("ctrl+c", "quit"),
	}, m.st.divider.Render("  ·  "))
	if m.narrow() {
		hint = strings.Join([]string{
			key("tab", "room"), key("↑↓", "scroll"), key("/help", "")}, "  ")
	}
	if t := m.typingLine(); t != "" {
		hint = m.st.fg("key").Render("✎ " + t)
	}
	if m.notice != "" {
		hint = m.st.fg("warn").Render(m.notice)
	}
	field := gutter + m.st.fg("ssh").Render("›") + " " + m.compose.View()
	hint = gutter + "  " + hint // starts where the typed text starts

	line := m.st.divider.Render
	dash := func(n int) string { return strings.Repeat("─", max(n, 0)) }
	chatW, h := m.chatSize()
	chat := strings.Split(m.viewport.View(), "\n")

	var rows []string
	if m.narrow() {
		rows = append(rows, m.header(), line(dash(m.width)))
		for i := 0; i < h; i++ {
			rows = append(rows, cell(chat, i, chatW))
		}
		rows = append(rows, line(dash(m.width)), field, hint)
	} else {
		// One grid: every rule runs edge to edge and meets the column
		// dividers in a proper junction, so nothing floats in its own box.
		sw := m.sideW()
		rail, roster := m.rail(), []string(nil)
		top, mid := dash(sw)+"┬"+dash(chatW), dash(sw)+"┼"+dash(chatW)
		if m.showRoster() {
			roster = m.roster()
			top += "┬" + dash(rosterW)
			mid += "┴" + dash(rosterW)
		}
		rows = append(rows, m.header(), line(top))
		for i := 0; i < h; i++ {
			row := cell(rail, i, sw) + line("│")
			if isRule(rail, i) {
				row = line(dash(sw) + "┤")
			}
			row += cell(chat, i, chatW)
			if isRule(roster, i) {
				row += line("├" + dash(rosterW))
			} else if roster != nil {
				row += line("│") + cell(roster, i, rosterW)
			}
			rows = append(rows, row)
		}
		me := []string{" " + m.st.dot("ok") + " " +
			m.st.nameOf(m.user.Username, m.user.Color).Render(m.user.Username)}
		rows = append(rows, line(mid),
			cell(me, 0, sw)+line("│")+field,
			cell(nil, 0, sw)+line("│")+hint)
	}

	// Never taller or wider than the window: a row of overflow scrolls the
	// header away. Too short a window gives up rows from the top instead.
	if m.height > 0 && len(rows) > m.height {
		rows = rows[len(rows)-m.height:]
	}
	clip := lipgloss.NewStyle().MaxWidth(m.width)
	for i, r := range rows {
		rows[i] = clip.Render(r)
	}
	return strings.Join(rows, "\n")
}

// ruleRow marks a row in a side column where View draws a horizontal rule.
const ruleRow = "\x00"

func isRule(lines []string, i int) bool { return i < len(lines) && lines[i] == ruleRow }

// cell is row i of a column, clipped and padded to exactly w columns.
func cell(lines []string, i, w int) string {
	if i >= len(lines) {
		return strings.Repeat(" ", w)
	}
	l := lipgloss.NewStyle().MaxWidth(w).Render(lines[i])
	return l + strings.Repeat(" ", max(w-lipgloss.Width(l), 0))
}

func (m model) header() string {
	left := " " +
		m.st.fg("chan").Bold(true).Render("#"+channels[m.channel]) +
		m.st.dim.Render("   "+topics[channels[m.channel]])
	if m.narrow() {
		// The sidebar is gone, so the header carries the room, the head count
		// and a mark for any other room with something waiting.
		left = " " +
			m.st.fg("chan").Bold(true).Render("#"+channels[m.channel])
		unread := 0
		for ch, n := range m.unread {
			if ch != channels[m.channel] {
				unread += n
			}
		}
		right := m.st.dim.Render(fmt.Sprintf("%d here", len(m.online)))
		if unread > 0 {
			right = m.st.fg("you").Render(fmt.Sprintf("%d● ", unread)) + right
		}
		gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
		if gap < 1 {
			gap = 1
		}
		return left + strings.Repeat(" ", gap) + right
	}

	right := m.st.fg("ok").Render(fmt.Sprintf("● %d", len(m.online))) +
		m.st.dim.Render(" here")
	if m.ready && !m.viewport.AtBottom() {
		right = m.st.fg("warn").Render("↓ more") + m.st.dim.Render("   ") + right
	}

	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right) - 1
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

// rail is the left column: the rooms, plus the roster when it has no column
// of its own.
func (m model) rail() []string {
	sw := m.sideW()
	var rows []string
	for i, ch := range channels {
		var row string
		plain := "  #" + ch
		if i == m.channel {
			row = m.st.fg("ssh").Render("▌") + " " +
				m.st.bold.Foreground(lipgloss.Color("#f3f4f6")).Render("#"+ch)
		} else {
			row = "  " + m.st.soft.Render("#"+ch)
		}
		if n := m.unread[ch]; n > 0 && i != m.channel {
			count := fmt.Sprintf("%d", n)
			if n > 9 {
				count = "9+"
			}
			if pad := sw - len(plain) - len(count) - 1; pad > 0 {
				row += strings.Repeat(" ", pad) + m.st.fg("you").Bold(true).Render(count)
			}
		}
		rows = append(rows, row)
	}

	if !m.showRoster() {
		rows = append(rows, ruleRow)
		rows = append(rows, m.hereBlock()...)
		rows = append(rows, ruleRow)
		rows = append(rows, m.statsBlock(sw)...)
	}
	return rows
}

// roster is the right column: who is here, and the server's numbers.
func (m model) roster() []string {
	rows := append(m.hereBlock(), ruleRow)
	return append(rows, m.statsBlock(rosterW)...)
}

func (m model) hereBlock() []string {
	rows := []string{m.st.section("ok", " HERE") + m.st.dim.Render(fmt.Sprintf("  %d", len(m.online)))}
	for _, u := range m.online {
		row := " " + m.st.dot("ok") + " " + m.st.nameOf(u.Name, u.Color).Render(u.Name)
		if m.user != nil && u.Name == m.user.Username {
			row += m.st.dim.Render(" you")
		}
		rows = append(rows, row)
	}
	return rows
}

func (m model) statsBlock(w int) []string {
	stat := func(label, value string) string {
		pad := w - 2 - len(label) - len(value)
		if pad < 1 {
			pad = 1
		}
		return " " + m.st.dim.Render(label) + strings.Repeat(" ", pad) +
			m.st.soft.Render(value)
	}
	return []string{
		m.st.section("key", " SERVER"),
		stat("members", fmt.Sprintf("%d", m.stats.Members)),
		stat("messages", fmt.Sprintf("%d", m.stats.Messages)),
		stat("today", fmt.Sprintf("%d", m.stats.Today)),
		stat("uptime", shortDur(time.Since(startedAt))),
	}
}
