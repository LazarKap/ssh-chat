package main

import "github.com/charmbracelet/lipgloss"

// tones follow dayline's palette: named roles, saturated text colours, and no
// background fills except one quiet pill. Colour carries meaning here; it is
// never a band behind a heading.
var tones = map[string]lipgloss.Color{
	"ssh":  "#ec4899", // the mark, and you
	"chan": "#3b82f6", // rooms
	"key":  "#8b5cf6", // keys and commands
	"ok":   "#10b981", // presence, joins
	"warn": "#f59e0b", // emotes, notices
	"err":  "#ef4444",
	"you":  "#f59e0b", // unread, mentions
}

// Usernames get a stable colour so people stay recognisable at a glance.
var nameColors = []lipgloss.Color{
	"#3b82f6", "#ec4899", "#10b981", "#f59e0b",
	"#8b5cf6", "#ef4444", "#06b6d4", "#a3e635",
}

// styles is built per session. The package-level lipgloss renderer probes the
// server process's own stdout, which is not a terminal under systemd, so it
// would strip every colour; a renderer made from the SSH session detects the
// client's terminal instead. See render.go.
type styles struct {
	r *lipgloss.Renderer

	bold    lipgloss.Style
	dim     lipgloss.Style
	soft    lipgloss.Style
	text    lipgloss.Style
	divider lipgloss.Style
	box     lipgloss.Style
}

func newStyles(r *lipgloss.Renderer) styles {
	return styles{
		r:       r,
		bold:    r.NewStyle().Bold(true),
		dim:     r.NewStyle().Foreground(lipgloss.Color("#6b7280")),
		soft:    r.NewStyle().Foreground(lipgloss.Color("#9ca3af")),
		text:    r.NewStyle().Foreground(lipgloss.Color("#d1d5db")),
		divider: r.NewStyle().Foreground(lipgloss.Color("#374151")),
		box: r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(tones["ssh"]).
			Padding(1, 3),
	}
}

// fg colours text with a named tone.
func (st styles) fg(tone string) lipgloss.Style {
	return st.r.NewStyle().Foreground(tones[tone])
}

// h is a bold, toned heading.
func (st styles) h(tone, s string) string {
	return st.r.NewStyle().Bold(true).Foreground(tones[tone]).Render(s)
}

// section is a panel heading: bold and toned, on the terminal's own ground.
// A band behind it reads as a smear rather than as structure.
func (st styles) section(tone, label string) string {
	return st.h(tone, label)
}

// bar is a colour-coded "▌ Label" row — dayline's device for a list whose
// items belong to different categories.
func (st styles) bar(tone, label string) string {
	return st.h(tone, "▌ "+label)
}

// pill is the one filled element: a quiet grey chip, not a loud colour block.
func (st styles) pill(_, s string) string {
	return st.r.NewStyle().Bold(true).
		Foreground(lipgloss.Color("#e5e7eb")).
		Background(lipgloss.Color("#374151")).
		Padding(0, 1).Render(s)
}

// badge inverts a tone, for the rare thing that must be impossible to miss.
func (st styles) badge(tone, s string) string {
	return st.r.NewStyle().Bold(true).
		Foreground(lipgloss.Color("#111827")).
		Background(tones[tone]).
		Padding(0, 1).Render(s)
}

// logo is the wordmark, optionally followed by a soft subtitle.
func (st styles) logo(subtitle string) string {
	mark := st.h("ssh", "ssh")
	if subtitle == "" {
		return mark
	}
	return mark + st.soft.Render("  ·  "+subtitle)
}

func (st styles) name(n string) lipgloss.Style { return st.nameOf(n, "") }

// nameOf uses a stored colour preference when there is one, and otherwise
// derives a stable colour from the name so people stay recognisable.
func (st styles) nameOf(n, pref string) lipgloss.Style {
	c := lipgloss.Color(pref)
	if pref == "" {
		c = nameColors[colorIndex(n, len(nameColors))]
	}
	return st.r.NewStyle().Bold(true).Foreground(c)
}

func (st styles) dot(tone string) string { return st.fg(tone).Render("●") }
