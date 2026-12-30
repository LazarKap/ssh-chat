package main

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Onboarding stages. A key we already know skips straight to stageChat; a new
// one walks welcome → nick → ready.
const (
	stageWelcome = iota
	stageNick
	stageReady
	stageChat
)

const boxW = 64

func colorIndex(s string, n int) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int(h.Sum32()) % n
}

var notNickChar = regexp.MustCompile(`[^a-z0-9_-]`)

// suggestNick turns an SSH login name into a usable nick. People type
// `ssh lazar@host` without meaning to pick a name, so this is only ever a
// prefilled suggestion they can overwrite before pressing enter.
func suggestNick(login string) string {
	n := notNickChar.ReplaceAllString(strings.ToLower(login), "")
	if len(n) > 16 {
		n = n[:16]
	}
	return n
}

// updateOnboard handles keys for every stage before the chat itself.
func (m model) updateOnboard(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return m, tea.Sequence(altScroll(m.out, false), tea.Quit)
	case "enter":
		switch m.stage {
		case stageWelcome:
			m.stage = stageNick
			return m, m.nick.Focus()

		case stageNick:
			user, err := m.store.CreateUser(m.pubkey, m.nick.Value())
			if err != nil {
				m.nickErr = err
				return m, nil
			}
			m.user, m.nickErr = user, nil
			m.nick.Blur()
			m.stage = stageReady
			m.hub.setName(m.cl, user.Username)
			return m, nil

		case stageReady:
			m.stage = stageChat
			m.loadChannel()
			m.renderMessages()
			m.viewport.GotoBottom()
			return m, tea.Batch(m.compose.Focus(),
				m.announce(m.user.Username+" joined"))
		}
		return m, nil
	}

	if m.stage == stageNick {
		var cmd tea.Cmd
		m.nick, cmd = m.nick.Update(msg)
		if m.nickErr != nil {
			m.nickErr = nil // clear the complaint as soon as they start fixing it
		}
		return m, cmd
	}
	return m, nil
}

// cta is the primary action: a filled key cap, not dim grey, so it reads as
// the thing to press.
func (m model) cta(key, action, quit string) string {
	return m.st.pill("ssh", " "+key+" ") + "  " + m.st.bold.Render(action) +
		m.st.dim.Render("        "+quit)
}

func (m model) onboardView() string {
	var b []string

	switch m.stage {
	case stageWelcome:
		b = []string{
			m.st.logo("chat over ssh"), "",
			"Your SSH key is your account. No app, no password,",
			"nothing installed on your machine.", "",
			m.st.bar("chan", "Channels") + m.st.soft.Render("   rooms with history"),
			m.st.bar("ok", "Presence") + m.st.soft.Render("   who is online now"),
			m.st.bar("key", "Your key") + m.st.soft.Render("   signs you in from now on"), "",
			m.cta("enter", "continue", "esc quit"),
		}

	case stageNick:
		b = []string{
			m.st.logo("pick a nick"), "",
			"Your name on every message.",
			m.st.soft.Render("Change it any time with ") + m.st.fg("key").Render("/nick") + m.st.soft.Render(" once you are in."), "",
			m.nick.View(), "",
			m.st.dim.Render("2–16 chars · a–z 0–9 _ -"),
		}
		if m.nickErr != nil {
			b = append(b, m.st.h("err", "✗ "+m.nickErr.Error()))
		}
		b = append(b, "",
			m.st.dim.Render(m.keyKind()+"  "+m.fingerprint), "",
			m.cta("enter", "continue", "esc quit"),
		)

	default: // stageReady
		var chans []string
		for _, ch := range channels {
			chans = append(chans, m.st.fg("chan").Render("#"+ch))
		}
		b = []string{
			m.st.logo("") + "  " + m.st.pill("ok", "ready"), "",
			m.st.soft.Render("you are  ") + m.st.name(m.user.Username).Render(m.user.Username),
			m.st.soft.Render("rooms    ") + strings.Join(chans, " "), "",
			m.st.dim.Render("tab") + "  switch channel     " +
				m.st.dim.Render("/nick") + "  rename yourself",
			m.st.dim.Render("↑↓") + "   scroll history     " +
				m.st.dim.Render("ctrl+c") + " quit", "",
			m.cta("enter", "open ssh", ""),
		}
	}

	w := boxW
	if m.width > 0 && m.width-6 < w {
		w = m.width - 6
	}
	if w < 20 {
		w = 20
	}
	box := m.st.box.Width(w).Render(strings.Join(b, "\n"))

	if m.width == 0 {
		return box
	}
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

// keyKind describes the key in words, e.g. "ed25519 key".
func (m model) keyKind() string {
	kind := strings.TrimSuffix(strings.TrimPrefix(m.keyType, "ssh-"), "@openssh.com")
	if kind == "" {
		return "ssh key"
	}
	return fmt.Sprintf("%s key", kind)
}
