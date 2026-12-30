package main

import "github.com/charmbracelet/lipgloss"

// tones is the shared palette, in the same spirit as dayline's: named roles
// rather than raw colours, so a screen asks for "chan" or "key" and stays
// consistent with every other screen.
var tones = map[string]lipgloss.Color{
	"ssh":  "#ec4899",
	"chan": "#3b82f6",
	"key":  "#8b5cf6",
	"ok":   "#10b981",
	"warn": "#f59e0b",
	"err":  "#ef4444",
	"you":  "#f59e0b",
}

// Usernames get a stable colour so people stay recognisable at a glance.
var nameColors = []lipgloss.Color{
	"#3b82f6", "#ec4899", "#10b981", "#f59e0b",
	"#8b5cf6", "#ef4444", "#06b6d4", "#a3e635",
}

// styles is built per session. The package-level lipgloss renderer probes the
// server process's own stdout, which is not a terminal under Docker or systemd,
// so it would strip every colour; a renderer made from the SSH session detects
// the client's terminal instead. See render.go.
type styles struct {
	r *lipgloss.Renderer

	bold    lipgloss.Style
	dim     lipgloss.Style
	soft    lipgloss.Style
	divider lipgloss.Style
	box     lipgloss.Style

	heading lipgloss.Style
	item    lipgloss.Style
	active  lipgloss.Style
}

func newStyles(r *lipgloss.Renderer) styles {
	return styles{
		r:       r,
		bold:    r.NewStyle().Bold(true),
		dim:     r.NewStyle().Foreground(lipgloss.Color("#6b7280")),
		soft:    r.NewStyle().Foreground(lipgloss.Color("#9ca3af")),
		divider: r.NewStyle().Foreground(lipgloss.Color("#374151")),
		box: r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(tones["ssh"]).
			Padding(1, 3),
		heading: r.NewStyle().Bold(true).Foreground(lipgloss.Color("#6b7280")),
		item:    r.NewStyle().Foreground(lipgloss.Color("#d1d5db")).PaddingLeft(1),
		active: r.NewStyle().Bold(true).Foreground(lipgloss.Color("#f9fafb")).
			Background(lipgloss.Color("#374151")).PaddingLeft(1),
	}
}

// fg colours text with a named tone.
func (st styles) fg(tone string) lipgloss.Style {
	return st.r.NewStyle().Foreground(tones[tone])
}

// h is a bold, toned heading — the wizard's workhorse.
func (st styles) h(tone, s string) string {
	return st.r.NewStyle().Bold(true).Foreground(tones[tone]).Render(s)
}

// section is a panel heading: a tone-coloured label on a quiet band, so the
// panels read as panels rather than as loose lines of grey text.
func (st styles) section(tone, label string, w int) string {
	return st.r.NewStyle().
		Bold(true).
		Foreground(tones[tone]).
		Background(lipgloss.Color("#1b2029")).
		Width(w).
		Render(" " + label)
}

// bar is a colour-coded "▌ Label" row, used for the concept list on the
// welcome screen.
func (st styles) bar(tone, label string) string {
	return st.h(tone, "▌ "+label)
}

// pill is the inverted badge used for the logo mark and status chips.
func (st styles) pill(tone, s string) string {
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
