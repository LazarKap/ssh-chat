package main

import (
	"fmt"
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

type model struct {
	store *Store
	hub   *Hub
	cl    *client
	st    styles

	pubkey      string
	keyType     string
	fingerprint string
	user        *User // nil until the nick is registered

	stage   int
	nick    textinput.Model
	nickErr error

	channel  int
	msgs     map[string][]Message
	online   []string
	viewport viewport.Model
	compose  textinput.Model

	notice string // transient feedback from a slash command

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
	compose.Prompt = "› "

	m := model{
		store: store, hub: hub, cl: cl, st: st,
		pubkey: id.pubkey, keyType: id.keyType, fingerprint: id.fingerprint,
		user: user,
		nick: nick, compose: compose,
		msgs: map[string][]Message{},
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

func (m model) Init() tea.Cmd { return textinput.Blink }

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
			if m.stage == stageChat {
				m.loadChannel()
			}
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
		// Arrives even mid-onboarding, so the room is already populated by the
		// time the wizard hands over.
		m.msgs[msg.Channel] = append(m.msgs[msg.Channel], msg)
		if m.stage == stageChat && msg.Channel == channels[m.channel] {
			atBottom := m.viewport.AtBottom()
			m.renderMessages()
			if atBottom {
				m.viewport.GotoBottom()
			}
		}
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" || msg.String() == "ctrl+d" {
			return m, tea.Quit
		}
		if m.stage != stageChat {
			return m.updateOnboard(msg)
		}
		m.notice = "" // any keypress dismisses the last command's feedback
		switch msg.String() {
		case "tab":
			return m.switchChannel(m.channel + 1), nil
		case "shift+tab":
			return m.switchChannel(m.channel - 1), nil
		case "enter":
			return m, m.send()
		}

	case tea.MouseMsg:
		if m.stage != stageChat {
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

	if m.stage != stageChat {
		var cmd tea.Cmd
		m.nick, cmd = m.nick.Update(msg)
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

func (m model) switchChannel(i int) model {
	m.channel = (i + len(channels)) % len(channels)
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

// command runs a slash command. Feedback goes to the notice line rather than
// into the channel, so nobody else sees a failed rename.
func (m *model) command(line string) tea.Cmd {
	name, arg, _ := strings.Cut(strings.TrimPrefix(line, "/"), " ")
	arg = strings.TrimSpace(arg)

	switch name {
	case "nick":
		if arg == "" {
			m.notice = "usage: /nick <new-name>"
			return nil
		}
		was := m.user.Username
		if err := m.store.Rename(m.user, arg); err != nil {
			m.notice = "✗ " + err.Error()
			return nil
		}
		m.hub.setName(m.cl, m.user.Username)
		// Cached messages carry the old name, so drop them and read back.
		m.msgs = map[string][]Message{}
		m.loadChannel()
		m.renderMessages()
		m.viewport.GotoBottom()
		m.notice = was + " is now " + m.user.Username
		return nil

	case "help":
		m.notice = "/nick <name> rename · /help this · ctrl+c quit"
		return nil

	case "quit":
		return tea.Quit
	}

	m.notice = "unknown command: /" + name + "  (try /help)"
	return nil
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
	if m.stage != stageChat {
		return m.onboardView()
	}

	body := lipgloss.JoinHorizontal(lipgloss.Top,
		m.sidebar(),
		m.st.divider.Render(strings.Repeat("│\n", m.bodyH())),
		m.viewport.View(),
	)

	footer := m.st.dim.Render("tab switch · /nick rename · /help · ctrl+c quit")
	if m.notice != "" {
		footer = m.st.fg("warn").Render(m.notice)
	}
	return strings.Join([]string{m.header(), body, m.compose.View(), footer}, "\n")
}

func (m model) header() string {
	left := m.st.pill("shh", "shh")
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
		b.WriteString(" " + m.st.dot("ok") + " " + m.st.name(name).Render(name) + "\n")
	}
	return lipgloss.NewStyle().
		Width(sidebarW).
		Height(m.bodyH()).
		Render(b.String())
}
