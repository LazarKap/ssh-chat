package main

import (
	"fmt"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// alert pokes the user's terminal. Three mechanisms, because terminal support
// varies and none of them is universal:
//
//   - BEL, which nearly every terminal turns into a tab badge or a dock bounce
//   - OSC 9, a real desktop notification in iTerm2, kitty, WezTerm and others
//   - the window title, handled separately, which works essentially everywhere
//
// All three are safe to interleave with Bubble Tea's output because none of
// them moves the cursor or paints anything.
func alert(out io.Writer, inTmux bool, text string) tea.Cmd {
	if out == nil {
		return nil
	}
	return func() tea.Msg {
		fmt.Fprint(out, "\a")
		// Strip BEL and ESC from the body so a message cannot inject control
		// sequences into the notification it triggers.
		clean := strings.Map(func(r rune) rune {
			if r == '\a' || r == 0x1b {
				return -1
			}
			return r
		}, text)
		if len(clean) > 120 {
			clean = clean[:120] + "…"
		}
		osc := fmt.Sprintf("\x1b]9;%s\a", clean)
		if inTmux {
			osc = tmuxWrap(osc)
		}
		fmt.Fprint(out, osc)
		return nil
	}
}

// tmuxWrap hands a sequence to the outer terminal. tmux does not forward OSC
// it does not recognise, so anything meant for the real terminal has to be
// wrapped like this — with every ESC doubled — and tmux needs
// `set -g allow-passthrough on` for it to let the sequence out at all.
func tmuxWrap(seq string) string {
	return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
}

// title shows unread counts where the eye already looks: the tab.
func (m model) title() tea.Cmd {
	total := 0
	for _, n := range m.unread {
		total += n
	}
	if total > 0 {
		return tea.SetWindowTitle(fmt.Sprintf("(%d) ssh · #%s", total, channels[m.channel]))
	}
	return tea.SetWindowTitle("ssh · #" + channels[m.channel])
}

// wants reports whether an incoming message should poke the terminal.
func (m model) wants(msg Message, mentioned bool) bool {
	if m.user == nil || msg.Username == m.user.Username {
		return false
	}
	switch m.user.Notify {
	case NotifyOff:
		return false
	case NotifyAll:
		return true // the caller already filters out system notices
	default: // mention
		return mentioned
	}
}
