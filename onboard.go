package main

import (
	"fmt"
	"hash/fnv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Onboarding stages. A key we already know skips straight to stageChat; a new
// one walks welcome → nick → ready, the same shape as dayline's first-run
// wizard.
const (
	stageWelcome = iota
	stageNick
	stageReady
	stageChat
)

// boxW matches dayline's wizard width; narrower terminals clamp to fit.
const boxW = 72

func colorIndex(s string, n int) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int(h.Sum32()) % n
}

// updateOnboard handles keys for every stage before the chat itself.
func (m model) updateOnboard(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return m, tea.Quit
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
			return m, m.compose.Focus()
		}
		return m, nil
	}

	if m.stage == stageNick {
		var cmd tea.Cmd
		m.nick, cmd = m.nick.Update(msg)
		// Clear a stale complaint as soon as they start fixing it.
		if m.nickErr != nil {
			m.nickErr = nil
		}
		return m, cmd
	}
	return m, nil
}

func (m model) onboardView() string {
	var b []string

	switch m.stage {
	case stageWelcome:
		b = []string{
			m.st.logo("chat that lives in your terminal"), "",
			"Group chat you reach with one command. No app, no signup form,",
			"no password — the SSH key you just connected with is your account.", "",
			m.st.bar("chan", "Channels    ") + "  " + m.st.soft.Render("rooms with history, kept between visits"),
			m.st.bar("ok", "Presence    ") + "  " + m.st.soft.Render("see who is connected right now"),
			m.st.bar("key", "Your key    ") + "  " + m.st.soft.Render("signs you in automatically from now on"),
			m.st.bar("you", "Mouse       ") + "  " + m.st.soft.Render("click a channel, scroll to read back"), "",
			"Nothing is installed on your machine and nothing is stored there.",
			"Close the laptop, reconnect from your phone, same conversation.", "",
			m.st.dim.Render("One question, then you are in.   enter continue · esc quit"),
		}

	case stageNick:
		b = []string{
			m.st.logo("pick a nick"), "",
			m.st.h("key", "Your nick") + m.st.dim.Render("  (how everyone sees you)"), "",
			"This is the name on every message you send. It is bound to the",
			"key below, so you keep it on every future connection.", "",
			m.nick.View(), "",
			m.st.dim.Render("2–16 characters · lowercase letters, numbers, _ or -"),
		}
		if m.nickErr != nil {
			b = append(b, "", m.st.h("err", "✗ "+m.nickErr.Error()))
		}
		b = append(b, "",
			m.st.soft.Render("signing in with  ")+m.st.fg("key").Render(m.keyKind()),
			m.st.dim.Render("  "+m.fingerprint), "",
			m.st.dim.Render("enter continue · esc quit"),
		)

	default: // stageReady
		var chans []string
		for _, ch := range channels {
			chans = append(chans, m.st.fg("chan").Render("#"+ch))
		}
		b = []string{
			m.st.logo("") + "  " + m.st.pill("ok", "ready"), "",
			m.st.soft.Render("you are  ") + m.st.name(m.user.Username).Render(m.user.Username), "",
			m.st.soft.Render("channels ") + strings.Join(chans, m.st.dim.Render(" · ")), "",
			"Controls:",
			m.st.dim.Render("  tab / shift+tab   switch channel"),
			m.st.dim.Render("  click a channel   jump straight to it"),
			m.st.dim.Render("  scroll            read back through history"),
			m.st.dim.Render("  enter             send · ctrl+c quit"), "",
			"Next time, " + m.st.bold.Render("ssh") + " in and your key signs you straight in —",
			"you will not see this screen again.", "",
			m.st.dim.Render("enter open shh"),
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

// keyKind describes the key type in words, e.g. "ed25519 key".
func (m model) keyKind() string {
	kind := strings.TrimPrefix(m.keyType, "ssh-")
	kind = strings.TrimSuffix(kind, "@openssh.com")
	if kind == "" {
		return "ssh key"
	}
	return fmt.Sprintf("%s key", kind)
}
