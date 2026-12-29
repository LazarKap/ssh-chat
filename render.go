package main

import (
	"io"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/ssh"
	"github.com/muesli/termenv"
	gossh "golang.org/x/crypto/ssh"
)

// sessionEnv lets termenv read the *client's* environment, so the colour
// profile is decided from their TERM/COLORTERM with no terminal round-trip.
type sessionEnv []string

func (e sessionEnv) Environ() []string { return e }

func (e sessionEnv) Getenv(key string) string {
	for _, kv := range e {
		if name, val, ok := strings.Cut(kv, "="); ok && name == key {
			return val
		}
	}
	return ""
}

// sessionRenderer builds a lipgloss renderer bound to one SSH session.
//
// Two things make this necessary instead of lipgloss's package-level renderer
// or wish's MakeRenderer:
//
//   - The default renderer probes the *server* process's stdout, which is not a
//     terminal under Docker or systemd, so every style would lose its colour.
//   - wish's MakeRenderer enables termenv's colour cache, which eagerly sends an
//     OSC 11 background-colour query and reads the reply off the session. That
//     read consumes whatever the user typed first, so an early keystroke is
//     silently swallowed. Nothing here uses AdaptiveColor, so the background is
//     never needed; it is set explicitly and the query skipped entirely.
func sessionRenderer(s ssh.Session) *lipgloss.Renderer {
	pty, _, ok := s.Pty()
	if !ok || pty.Term == "" || pty.Term == "dumb" {
		return lipgloss.NewRenderer(s, termenv.WithProfile(termenv.Ascii))
	}

	env := sessionEnv(append(s.Environ(), "TERM="+pty.Term))

	if pty.Slave != nil {
		// Writing to the pty slave is what wish itself does when one exists.
		r := lipgloss.NewRenderer(pty.Slave, termenv.WithEnvironment(env))
		r.SetHasDarkBackground(true)
		return r
	}

	r := lipgloss.NewRenderer(s, termenv.WithEnvironment(env), termenv.WithUnsafe())
	r.SetHasDarkBackground(true)
	return r
}

// identity is everything a session knows about the key it signed in with: the
// authorized-key string that keys the account row, plus the type and
// fingerprint shown during onboarding so people can confirm which key they are
// registering.
type identity struct {
	out         io.Writer // where to send bells and notifications
	inTmux      bool      // client is running tmux, so sequences need wrapping
	pubkey      string
	keyType     string
	fingerprint string
	login       string // the name they typed before the @
}

func newIdentity(key ssh.PublicKey, login string) identity {
	return identity{
		pubkey:      string(gossh.MarshalAuthorizedKey(key)),
		keyType:     key.Type(),
		fingerprint: gossh.FingerprintSHA256(key),
		login:       login,
	}
}
