<div align="center">

# ssh

**A Discord-shaped chat server you reach over SSH.**<br>
No install, no signup form, no password — the key you connect with *is* your account.

```
ssh chat.lahzar.com
```

[![Go](https://img.shields.io/badge/Go-1.23-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev)
[![Bubble Tea](https://img.shields.io/badge/TUI-Bubble%20Tea-ec4899?style=flat-square)](https://github.com/charmbracelet/bubbletea)
[![SQLite](https://img.shields.io/badge/storage-SQLite-3b82f6?style=flat-square&logo=sqlite&logoColor=white)](https://modernc.org/sqlite)
[![Static binary](https://img.shields.io/badge/deploy-single%20static%20binary-10b981?style=flat-square)](#deploying)
[![License](https://img.shields.io/badge/license-MIT-8b5cf6?style=flat-square)](#license)

**[chat.lahzar.com](https://chat.lahzar.com)** — the same hostname serves the
landing page on 443 and the chat itself on 22.

<img src="docs/03-room.svg" alt="The room: channels, who is here, and the transcript" width="100%">

</div>

---

## First connection

An unrecognised key walks three screens. A key that has been here before skips
all of it and lands straight in the transcript.

<p align="center">
  <img src="docs/01-welcome.svg" alt="Welcome screen" width="49%">
  <img src="docs/02-nick.svg" alt="Nick screen, prefilled from the ssh login name" width="49%">
</p>

The name before the `@` becomes your suggested nick, so `ssh lazar@…` offers
`lazar` — prefilled, not forced. The key's fingerprint is shown so you can see
which one you are binding the account to.

> Every image here is a real capture: a live session recorded through a
> terminal emulator and rendered cell by cell, so the colours are the ones the
> program actually emits.

## Why

Every chat app wants you to install something and fill in a form. This one doesn't.
You already have an SSH client and an SSH key, so that's the entire onboarding:
one command, pick a nick, you're in. Every connection after that signs you in
automatically.

It also runs where the alternatives can't — port 22 is open on locked-down
networks, it works over a terrible connection, and the whole thing is a 9 MB
binary instead of a 500 MB Electron app.

## What you get

| | |
|---|---|
| 🔑 **Key-based accounts** | Your public key is the identity. Nothing to remember, nothing to leak, no password reset flow. |
| 💬 **Channels** | `#general` `#random` `#dev` `#help`, each with history that persists between visits. |
| 🟢 **Live presence** | See who's connected right now, updating as people come and go. |
| 🎨 **Colour** | Per-user colours so people stay recognisable at a glance. |
| ⌨️ **Keyboard-first** | `tab` cycles channels, `↑↓` scrolls, `enter` sends. No mouse capture, so your terminal's own text selection still works. |
| ✏️ **Slash commands** | `/nick` rename · `/color` recolour yourself · `/me` emote · `/who` · `/clear` · `/help` |
| ⌨️ **Typing indicators** | See `marko is typing…` as it happens. |
| 🔔 **Unread markers** | A count on any room with messages you haven't seen. |
| 📊 **Server stats** | Members, messages, today's traffic and uptime in the sidebar. |
| 📣 **Mentions** | Lines containing `@yournick` get a marker down the side. |
| 🔊 **Notifications** | Terminal bell, a real desktop notification where the terminal supports it, and an unread count in the window title. |
| 📦 **One static binary** | Pure-Go SQLite. No libc, no database server, nothing to install on the host. |

## Commands

| Command | What it does |
|---|---|
| `/nick <name>` | Rename yourself — past messages follow you |
| `/color <hex\|name>` | Set your colour: `/color pink` or `/color #ff8800`, `/color reset` to undo |
| `/me <action>` | Emote: `/me waves` |
| `/who` | List who's online |
| `/clear` | Clear your view (history stays on the server) |
| `/notify all\|mention\|off` | When your terminal should alert you (default: mentions) |
| `/invite` | Prints the command to send a friend |
| `/help` | The list above |

### Notifications

Three mechanisms, because none is universal:

- **BEL** — nearly every terminal turns this into a tab badge or dock bounce.
- **OSC 9** — a real desktop notification in iTerm2, kitty, WezTerm and others.
- **Window title** — `(3) ssh · #general`, which works essentially everywhere.

Default is mentions only. `/notify all` for every message, `/notify off` for none.
The preference is stored on your account, so it follows you between machines.

Named colours: `red orange amber yellow lime green teal cyan sky blue indigo violet purple pink rose white grey`

## How it works

```mermaid
flowchart LR
    A["💻 ssh chat.lahzar.com"] -->|public key| B{known key?}
    B -->|no| C["📝 onboarding<br/>pick a nick"]
    B -->|yes| D["💬 chat"]
    C --> D
    D <-->|broadcast| E[("🗄️ SQLite<br/>users · messages")]
    D <-->|presence| F["👥 other sessions"]
```

Your authorized-key string is the primary identity. An unrecognised key lands on
a short onboarding; a known one goes straight to the transcript.

## Running it locally

```sh
go build -o ssh-chat . && ./ssh-chat
```

```sh
# another terminal — the name before the @ becomes your suggested nick
ssh -p 2222 localhost
```

| Variable | Default | Meaning |
|---|---|---|
| `SSHCHAT_HOST` | `0.0.0.0` | address to bind |
| `SSHCHAT_PORT` | `2222` | port to listen on |
| `SSHCHAT_DATA` | `data` | directory for the database and host key |

> [!IMPORTANT]
> The first run generates an SSH host key in `SSHCHAT_DATA`. Keep that directory —
> replacing the host key makes every returning client print a mismatch warning.

To see the onboarding again, `rm -rf data/` or connect with a different key.

## Deploying

One cross-compiled static binary under systemd. No Docker, no runtime deps.

```sh
./deploy.sh root@your-server
```

First deploy creates the `sshchat` user, installs the unit and opens the port.
The unit runs unprivileged with `CAP_NET_BIND_SERVICE`, which is all that
binding port 22 requires.

### Taking port 22

`ssh host` with no `-p` means literally port 22 — which the host's own `sshd`
owns. `deploy/take-port-22.sh` moves sshd aside in two phases, because the step
that locks you out is removing port 22 before the replacement is proven:

```sh
./take-port-22.sh prepare   # sshd on BOTH 22 and 2222, ufw opened
#   verify `ssh -p 2222 root@host` in another terminal — leave it open
./take-port-22.sh commit    # drop 22, freeing it
./take-port-22.sh rollback  # undo
```

> [!WARNING]
> Two things bite here, both handled by the script:
> - Ubuntu's `ufw allow OpenSSH` opens **port 22 only** and does *not* follow sshd to a new port.
> - `ssh.socket` overrides `Port` in `sshd_config`, so a plain reload keeps listening on 22 alone.
>
> Your cloud provider's web console reaches the machine without sshd at all.
> Know where it is before you start.

## Layout

| File | What's in it |
|---|---|
| `main.go` | SSH server wiring and the broadcast hub |
| `web/` | The landing page Caddy serves at `https://chat.lahzar.com` |
| `onboard.go` | First-run wizard: welcome, nick, ready |
| `tui.go` | The chat: channels, transcript, composer |
| `styles.go` | Shared palette — named tones, not raw colours |
| `render.go` | Per-session renderer and key identity |
| `db.go` | SQLite schema, queries, nick validation |

Adding a channel is one line — the `channels` slice at the top of `db.go`.

## Two rendering traps

Both are handled in `render.go`, and both are easy to get wrong:

- Lip Gloss's package-level renderer inspects the **server** process's stdout.
  Under systemd that isn't a terminal, so every style silently loses its colour.
  The renderer has to be built from the session instead.
- wish's `MakeRenderer` enables termenv's colour cache, which eagerly sends an
  OSC 11 background-colour query and reads the reply off the session — eating
  whatever the user typed first. Nothing here uses `AdaptiveColor`, so that
  query is skipped and the background set explicitly.

## Built with

[wish](https://github.com/charmbracelet/wish) ·
[Bubble Tea](https://github.com/charmbracelet/bubbletea) ·
[Lip Gloss](https://github.com/charmbracelet/lipgloss) ·
[modernc SQLite](https://modernc.org/sqlite)

Pinned to the v1 (`github.com/charmbracelet/...`) line; the newer `charm.land/...`
v2 modules need Go 1.26 and a Bubble Tea v2 rewrite.

## License

MIT
