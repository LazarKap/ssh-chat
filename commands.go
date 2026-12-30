package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// namedColors are the colours you can ask for by word instead of by hex.
var namedColors = map[string]string{
	"red": "#ef4444", "orange": "#f97316", "amber": "#f59e0b",
	"yellow": "#eab308", "lime": "#84cc16", "green": "#10b981",
	"teal": "#14b8a6", "cyan": "#06b6d4", "sky": "#0ea5e9",
	"blue": "#3b82f6", "indigo": "#6366f1", "violet": "#8b5cf6",
	"purple": "#a855f7", "pink": "#ec4899", "rose": "#f43f5e",
	"white": "#f9fafb", "grey": "#9ca3af", "gray": "#9ca3af",
}

var hexRE = regexp.MustCompile(`^#?([0-9a-fA-F]{6})$`)

// parseColor accepts "#rrggbb", "rrggbb", or a name from namedColors.
func parseColor(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if hex, ok := namedColors[s]; ok {
		return hex, true
	}
	if m := hexRE.FindStringSubmatch(s); m != nil {
		return "#" + strings.ToLower(m[1]), true
	}
	return "", false
}

func colorNames() string {
	names := make([]string, 0, len(namedColors))
	for n := range namedColors {
		if n != "gray" { // same colour as grey; list it once
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return strings.Join(names, " ")
}

// command runs a slash command. Feedback goes to the notice line rather than
// into the channel, so nobody else sees your typos.
func (m *model) command(line string) tea.Cmd {
	name, arg, _ := strings.Cut(strings.TrimPrefix(line, "/"), " ")
	arg = strings.TrimSpace(arg)
	name = strings.ToLower(name)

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
		m.msgs = map[string][]Message{} // cached lines carry the old name
		m.loadChannel()
		m.renderMessages()
		m.viewport.GotoBottom()
		m.notice = was + " is now " + m.user.Username
		return m.announce(was + " is now known as " + m.user.Username)

	case "color", "colour":
		if arg == "" {
			m.notice = "usage: /color <hex|name> · " + colorNames()
			return nil
		}
		if arg == "reset" || arg == "none" {
			if err := m.store.SetColor(m.user, ""); err != nil {
				m.notice = "✗ " + err.Error()
				return nil
			}
			m.refreshAfterColor()
			m.notice = "colour reset"
			return nil
		}
		hex, ok := parseColor(arg)
		if !ok {
			m.notice = "✗ not a colour: " + arg + "  (try #ff8800 or a name)"
			return nil
		}
		if err := m.store.SetColor(m.user, hex); err != nil {
			m.notice = "✗ " + err.Error()
			return nil
		}
		m.refreshAfterColor()
		m.notice = "your colour is now " + hex
		return nil

	case "me":
		if arg == "" {
			m.notice = "usage: /me <does something>"
			return nil
		}
		return m.post(KindEmote, arg)

	case "notify", "bell":
		switch arg {
		case NotifyAll, NotifyMention, NotifyOff:
			if err := m.store.SetNotify(m.user, arg); err != nil {
				m.notice = "✗ " + err.Error()
				return nil
			}
			m.notice = "notifications: " + arg
			if arg != NotifyOff {
				return alert(m.out, m.inTmux, "notifications are on")
			}
			return nil
		case "test":
			// Lets you check your terminal actually shows a popup without
			// needing a second person to message you.
			m.notice = "sent a test notification — see a banner?"
			return alert(m.out, m.inTmux, "this is what a mention looks like")
		case "":
			m.notice = "notifications are " + m.user.Notify + " · /notify all|mention|off|test"
		default:
			m.notice = "✗ /notify all|mention|off|test"
		}
		return nil

	case "invite":
		m.notice = "tell them: ssh " + m.user.Username + "@chat.lahzar.com"
		return nil

	case "who":
		online := m.hub.online()
		if len(online) == 0 {
			m.notice = "nobody else is here"
			return nil
		}
		names := make([]string, len(online))
		for i, u := range online {
			names[i] = u.Name
		}
		m.notice = fmt.Sprintf("%d online: %s", len(online), strings.Join(names, " "))
		return nil

	case "clear":
		m.msgs[channels[m.channel]] = nil
		m.renderMessages()
		m.notice = "cleared your view (history is still on the server)"
		return nil

	case "shrug":
		return m.post(KindMsg, `¯\_(ツ)_/¯`)

	case "help", "?":
		m.notice = "/nick · /color · /notify all|mention|off · /me · /who · /invite · /clear · /quit"
		return nil

	case "quit", "exit":
		return tea.Sequence(altScroll(m.out, false), tea.Quit)
	}

	m.notice = "unknown command: /" + name + "  (try /help)"
	return nil
}

// refreshAfterColor re-reads the channel so your own past messages pick up the
// new colour immediately, and tells everyone else about it.
func (m *model) refreshAfterColor() {
	m.msgs = map[string][]Message{}
	m.loadChannel()
	m.renderMessages()
	m.viewport.GotoBottom()
	m.hub.setColor(m.cl, m.user.Color) // refresh the roster too
	m.hub.broadcast(recolorMsg{})
}
