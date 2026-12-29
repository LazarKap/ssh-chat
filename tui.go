package main

import (
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	sidebarW  = 18
	headerH   = 1
	footerH   = 2
	historyN  = 200
	charLimit = 400
)

// presenceMsg carries the current online roster to every session.
type presenceMsg []string

// Usernames get a stable colour so people stay recognisable at a glance.
var nameColors = []lipgloss.Color{"81", "212", "78", "215", "141", "209", "117", "180"}

// styles is built per session. The package-level lipgloss renderer probes the
// server process's own stdout, which is not a terminal under Docker or
// systemd, so it would strip every colour. A renderer made from the SSH
// session detects the *client's* terminal instead.
type styles struct {
	title    lipgloss.Style
	heading  lipgloss.Style
	item     lipgloss.Style
	active   lipgloss.Style
	dim      lipgloss.Style
	divider  lipgloss.Style
	errored  lipgloss.Style
	box      lipgloss.Style
	dot      string
	nameBase lipgloss.Style
}

func newStyles(r *lipgloss.Renderer) styles {
	var (
		accent  = lipgloss.Color("212")
		subtle  = lipgloss.Color("240")
		bright  = lipgloss.Color("252")
		bgPanel = lipgloss.Color("236")
		white   = lipgloss.Color("231")
	)
	return styles{
		title: r.NewStyle().Bold(true).Foreground(white).
			Background(accent).Padding(0, 1),
		heading: r.NewStyle().Bold(true).Foreground(subtle),
		item:    r.NewStyle().Foreground(bright).PaddingLeft(1),
		active: r.NewStyle().Bold(true).Foreground(white).
			Background(bgPanel).PaddingLeft(1),
		dim:     r.NewStyle().Foreground(subtle),
		divider: r.NewStyle().Foreground(lipgloss.Color("238")),
		errored: r.NewStyle().Foreground(lipgloss.Color("203")),
		box: r.NewStyle().Border(lipgloss.RoundedBorder()).
			BorderForeground(accent).Padding(1, 3),
		dot:      r.NewStyle().Foreground(lipgloss.Color("78")).Render("●"),
		nameBase: r.NewStyle().Bold(true),
	}
}

func (st styles) name(n string) lipgloss.Style {
	h := fnv.New32a()
	_, _ = h.Write([]byte(n))
	return st.nameBase.Foreground(nameColors[int(h.Sum32())%len(nameColors)])
}

type model struct {
	store  *Store
	hub    *Hub
	cl     *client
	st     styles
	pubkey string
	user   *User // nil until signup completes

	name      textinput.Model // signup field
	signupErr string

	channel  int
	msgs     map[string][]Message
	online   []string
	viewport viewport.Model
	compose  textinput.Model

	width, height int
	ready         bool
}

func newModel(store *Store, hub *Hub, cl *client, st styles, pubkey string, user *User) model {
	name := textinput.New()
	name.Placeholder = "pick a username"
	name.CharLimit = 16
	name.Width = 24
	name.Prompt = "› "

	compose := textinput.New()
	compose.CharLimit = charLimit
	compose.Prompt = "› "

	m := model{
		store: store, hub: hub, cl: cl, st: st, pubkey: pubkey, user: user,
		name: name, compose: compose,
		msgs: map[string][]Message{},
	}
	if user == nil {
		m.name.Focus()
	} else {
		m.compose.Focus()
	}
	return m
}

func (m model) Init() tea.Cmd { return textinput.Blink }

// signedUp reports whether this session has an account yet.
func (m model) signedUp() bool { return m.user != nil }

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
	w = m.width - sidebarW - 1
	if w < 1 {
		w = 1
	}
	return w, m.bodyH()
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
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		chatW, chatH := m.chatSize()
		if m.ready {
			m.viewport.Width, m.viewport.Height = chatW, chatH
		} else {
			m.viewport = viewport.New(chatW, chatH)
			m.ready = true
			m.loadChannel()
		}
		if w := chatW - 4; w > 0 {
			m.compose.Width = w
		}
		m.renderMessages()
		m.viewport.GotoBottom()
		return m, nil

	case presenceMsg:
		m.online = msg
		return m, nil

	case Message:
		m.msgs[msg.Channel] = append(m.msgs[msg.Channel], msg)
		if msg.Channel == channels[m.channel] {
			atBottom := m.viewport.AtBottom()
			m.renderMessages()
			if atBottom {
				m.viewport.GotoBottom()
			}
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "ctrl+d":
			return m, tea.Quit
		}
		if !m.signedUp() {
			return m.updateSignup(msg)
		}
		switch msg.String() {
		case "tab":
			return m.switchChannel(m.channel + 1), nil
		case "shift+tab":
			return m.switchChannel(m.channel - 1), nil
		case "enter":
			return m, m.send()
		}

	case tea.MouseMsg:
		if !m.signedUp() {
			return m, nil
		}
		// A click on the sidebar's channel rows jumps straight to that channel.
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft &&
			msg.X < sidebarW {
			if row := msg.Y - headerH - 1; row >= 0 && row < len(channels) {
				return m.switchChannel(row), nil
			}
		}
		// Anything else (notably the wheel) scrolls the transcript.
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}

	if !m.signedUp() {
		var cmd tea.Cmd
		m.name, cmd = m.name.Update(msg)
		return m, cmd
	}

	var cmds []tea.Cmd
	var cmd tea.Cmd
	m.compose, cmd = m.compose.Update(msg)
	cmds = append(cmds, cmd)
	m.viewport, cmd = m.viewport.Update(msg)
	cmds = append(cmds, cmd)
	return m, tea.Batch(cmds...)
}

func (m model) updateSignup(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "enter" {
		user, err := m.store.CreateUser(m.pubkey, m.name.Value())
		if err != nil {
			m.signupErr = err.Error()
			return m, nil
		}
		m.user = user
		m.signupErr = ""
		m.name.Blur()
		m.compose.Focus()
		m.hub.setName(m.cl, user.Username)
		m.loadChannel()
		m.renderMessages()
		m.viewport.GotoBottom()
		return m, textinput.Blink
	}
	var cmd tea.Cmd
	m.name, cmd = m.name.Update(msg)
	return m, cmd
}

func (m model) switchChannel(i int) model {
	m.channel = (i + len(channels)) % len(channels)
	m.loadChannel()
	m.renderMessages()
	m.viewport.GotoBottom()
	return m
}

// send posts the composer's contents and broadcasts it to every session,
// this one included, so the local echo and everyone else's view agree.
func (m *model) send() tea.Cmd {
	body := strings.TrimSpace(m.compose.Value())
	if body == "" {
		return nil
	}
	m.compose.SetValue("")

	posted, err := m.store.Post(channels[m.channel], m.user, body)
	if err != nil {
		return nil
	}
	hub := m.hub
	return func() tea.Msg {
		hub.broadcast(posted)
		return nil
	}
}

func (m *model) renderMessages() {
	if !m.ready {
		return
	}
	msgs := m.msgs[channels[m.channel]]
	if len(msgs) == 0 {
		m.viewport.SetContent(m.st.dim.Render("\n  Nothing here yet. Say something."))
		return
	}
	wrapW := m.viewport.Width - 2
	if wrapW < 1 {
		wrapW = 1
	}
	wrap := lipgloss.NewStyle().Width(wrapW)

	lines := make([]string, 0, len(msgs))
	for _, msg := range msgs {
		head := m.st.dim.Render(msg.At.Local().Format("15:04")) + " " +
			m.st.name(msg.Username).Render(msg.Username)
		lines = append(lines, wrap.Render(head+" "+msg.Body))
	}
	m.viewport.SetContent(strings.Join(lines, "\n"))
}

func (m model) View() string {
	if !m.ready {
		return "\n  connecting…"
	}
	if !m.signedUp() {
		return m.signupView()
	}

	body := lipgloss.JoinHorizontal(lipgloss.Top,
		m.sidebar(),
		m.st.divider.Render(strings.Repeat("│\n", m.bodyH())),
		m.viewport.View(),
	)

	help := m.st.dim.Render("tab switch · click a channel · scroll to read · ctrl+c quit")
	return strings.Join([]string{m.header(), body, m.compose.View(), help}, "\n")
}

func (m model) header() string {
	left := m.st.title.Render("shh")
	right := m.st.dim.Render(
		fmt.Sprintf("#%s · %d online", channels[m.channel], len(m.online)))
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right) - 1
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m model) sidebar() string {
	var b strings.Builder
	b.WriteString(m.st.heading.Render(" CHANNELS") + "\n")
	for i, ch := range channels {
		style := m.st.item
		if i == m.channel {
			style = m.st.active
		}
		b.WriteString(style.Width(sidebarW).Render("#"+ch) + "\n")
	}
	b.WriteString("\n" + m.st.heading.Render(" ONLINE") + "\n")
	for _, name := range m.online {
		b.WriteString(" " + m.st.dot + " " + m.st.name(name).Render(name) + "\n")
	}
	return lipgloss.NewStyle().
		Width(sidebarW).
		Height(m.bodyH()).
		Render(b.String())
}

func (m model) signupView() string {
	lines := []string{
		m.st.title.Render(" welcome to shh "),
		"",
		"Your SSH key isn't registered yet, so this is your signup.",
		m.st.dim.Render("No email, no password — the key you connected with is your account."),
		"",
		m.name.View(),
	}
	if m.signupErr != "" {
		lines = append(lines, "", m.st.errored.Render("✗ "+m.signupErr))
	}
	lines = append(lines, "", m.st.dim.Render("enter to continue · ctrl+c to quit"))

	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
		m.st.box.Render(strings.Join(lines, "\n")))
}
