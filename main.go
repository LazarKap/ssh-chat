package main

import (
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/ssh"
	"github.com/charmbracelet/wish"
	"github.com/charmbracelet/wish/activeterm"
	bm "github.com/charmbracelet/wish/bubbletea"
	"github.com/charmbracelet/wish/logging"
	gossh "golang.org/x/crypto/ssh"

	"github.com/muesli/termenv"
)

// typingMsg says someone is composing in a channel. It carries a timestamp so
// receivers can expire it without needing a matching "stopped typing" event.
type typingMsg struct {
	User    string
	Channel string
}

// recolorMsg tells every session to re-read, because a colour changed.
type recolorMsg struct{}

// client is one connected session. The name is empty until signup finishes,
// which is why the hub holds a pointer the TUI can update in place.
type client struct {
	prog  *tea.Program
	name  string
	color string // stored preference, so the roster matches the transcript
}

// Hub fans messages and presence changes out to every connected session.
type Hub struct {
	mu      sync.Mutex
	clients map[*client]struct{}
}

func newHub() *Hub { return &Hub{clients: map[*client]struct{}{}} }

func (h *Hub) add(c *client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	h.broadcast(presenceMsg(h.online()))
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
	h.broadcast(presenceMsg(h.online()))
}

// setName publishes the username chosen at signup, so other sessions see the
// new member appear in the sidebar immediately.
func (h *Hub) setName(c *client, name string) {
	h.mu.Lock()
	c.name = name
	h.mu.Unlock()
	h.broadcast(presenceMsg(h.online()))
}

// setColor republishes the roster so everyone's sidebar matches the colour
// they already see on that person's messages.
func (h *Hub) setColor(c *client, color string) {
	h.mu.Lock()
	c.color = color
	h.mu.Unlock()
	h.broadcast(presenceMsg(h.online()))
}

// except broadcasts to everyone but one client, used for "x is typing" so you
// never see yourself typing.
func (h *Hub) except(skip *client, msg tea.Msg) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c != skip && c.prog != nil {
			go c.prog.Send(msg)
		}
	}
}

// onlineUser is one person in the roster, with the colour to draw them in.
type onlineUser struct {
	Name  string
	Color string
}

func (h *Hub) online() []onlineUser {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := map[string]bool{}
	var out []onlineUser
	for c := range h.clients {
		if c.name != "" && !seen[c.name] {
			seen[c.name] = true
			out = append(out, onlineUser{Name: c.name, Color: c.color})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// broadcast delivers to every session. Send is spawned per client so one slow
// terminal cannot stall the sender.
func (h *Hub) broadcast(msg tea.Msg) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.prog != nil {
			go c.prog.Send(msg)
		}
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// helpShown marks a connection that has already seen noKeyHelp.
type helpShownKey struct{}

var helpShown = helpShownKey{}

// noKeyHelp is shown to a connection that offered no public key.
const noKeyHelp = `
  Your SSH key is your account here, and this connection offered none.

  Make one, then connect again:

      ssh-keygen -t ed25519
      ssh chat.lahzar.com
`

// startedAt backs the uptime shown in the sidebar.
var startedAt = time.Now()

func main() {
	var (
		host    = env("SSHCHAT_HOST", "0.0.0.0")
		port    = env("SSHCHAT_PORT", "2222")
		dataDir = env("SSHCHAT_DATA", "data")
	)

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		log.Fatalln("cannot create data dir:", err)
	}

	store, err := openStore(filepath.Join(dataDir, "ssh-chat.db"))
	if err != nil {
		log.Fatalln("cannot open database:", err)
	}
	defer store.Close()

	hub := newHub()

	srv, err := wish.NewServer(
		wish.WithAddress(net.JoinHostPort(host, port)),
		wish.WithHostKeyPath(filepath.Join(dataDir, "host_ed25519")),
		// Every key is welcome. A key we have not seen becomes a new account,
		// which is the whole point: no signup form.
		wish.WithPublicKeyAuth(func(ssh.Context, ssh.PublicKey) bool { return true }),
		// Only reached when public-key auth could not be used at all, which
		// means the client had no key to offer. That is the one case worth
		// explaining, and a banner could not do it — a banner prints for
		// everyone, including the people who got in fine.
		wish.WithKeyboardInteractiveAuth(
			func(ctx ssh.Context, challenge gossh.KeyboardInteractiveChallenge) bool {
				// Clients retry this method a few times before giving up, so
				// say it once rather than three times in a row.
				if ctx.Value(helpShown) == nil {
					ctx.SetValue(helpShown, true)
					_, _ = challenge("", noKeyHelp, nil, nil)
				}
				return false
			}),
		wish.WithMiddleware(
			// The cap, not the choice: the per-session renderer still degrades to
			// whatever the client's TERM actually supports. Allowing truecolor
			// means a hex from /color lands exactly on terminals that can show it.
			bm.MiddlewareWithProgramHandler(programHandler(store, hub), termenv.TrueColor),
			activeterm.Middleware(), // a TUI needs a PTY
			logging.Middleware(),
		),
	)
	if err != nil {
		log.Fatalln("cannot create server:", err)
	}

	log.Printf("ssh-chat listening on %s:%s", host, port)
	if err := srv.ListenAndServe(); err != nil && err != ssh.ErrServerClosed {
		log.Fatalln(err)
	}
}

func programHandler(store *Store, hub *Hub) bm.ProgramHandler {
	return func(s ssh.Session) *tea.Program {
		id := newIdentity(s.PublicKey(), s.User())
		// Bells go to the same place Bubble Tea paints, so they interleave
		// cleanly rather than racing a second writer.
		if pty, _, ok := s.Pty(); ok && pty.Slave != nil {
			id.out = pty.Slave
		} else {
			id.out = s
		}
		// Only visible if the client forwards it (SendEnv TMUX). Without it we
		// send the plain sequence, which is correct for everyone not in tmux.
		for _, kv := range s.Environ() {
			if strings.HasPrefix(kv, "TMUX=") && len(kv) > len("TMUX=") {
				id.inTmux = true
			}
		}

		user, err := store.UserByKey(id.pubkey)
		if err != nil {
			wish.Fatalln(s, "database error:", err)
			return nil
		}

		c := &client{}
		if user != nil {
			c.name, c.color = user.Username, user.Color
		}

		st := newStyles(sessionRenderer(s))

		// No mouse capture. Click targeting in a remote terminal is imprecise,
		// and capturing the mouse also steals the terminal's own text selection,
		// which people need in a chat app to copy what someone said.
		opts := append(bm.MakeOptions(s), tea.WithAltScreen())
		p := tea.NewProgram(newModel(store, hub, c, st, id, user), opts...)
		c.prog = p
		hub.add(c)

		// Keep the connection warm. The TUI only writes when the screen
		// changes, so a quiet room looks like a dead connection to every NAT
		// and stateful firewall between here and the client — they drop the
		// mapping after a few minutes and the next keystroke returns a broken
		// pipe. A periodic request is traffic, which is all they need to see.
		if conn, ok := s.Context().Value(ssh.ContextKeyConn).(gossh.Conn); ok {
			go func() {
				t := time.NewTicker(45 * time.Second)
				defer t.Stop()
				for {
					select {
					case <-s.Context().Done():
						return
					case <-t.C:
						// A reply is never expected; the point is the packet.
						if _, _, err := conn.SendRequest("keepalive@openssh.com", true, nil); err != nil {
							return
						}
					}
				}
			}()
		}

		// Drop the client once the SSH session ends, so presence stays honest.
		go func() {
			<-s.Context().Done()
			name := c.name
			hub.remove(c)
			if name != "" {
				hub.broadcast(Message{
					Kind: KindSystem, Body: name + " left", At: time.Now().UTC(),
				})
			}
		}()

		return p
	}
}
