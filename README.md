# shh

A Discord-shaped chat server you reach over SSH. No install, no signup form, no
password — the SSH key you connect with *is* your account.

```
ssh -p 2222 anyname@your-server
```

The name before the `@` becomes your suggested nick, so `ssh lazar@...` offers
`lazar` — prefilled, not forced, because people type a name just to try the
command. Change it any time with `/nick`.

First connection with an unrecognised key opens a short onboarding: what this
is, confirm your nick, then the controls. Every connection after that skips all
of it and signs you straight in.

## What it does

- **Key-based accounts.** Your public key is the identity. Nothing to remember,
  nothing to leak, no password reset flow.
- **Onboarding and nick registration** on first connect, in the same stepped-box
  style as [dayline](https://github.com/LazarKap/dayline)'s first-run setup. It
  shows the fingerprint of the key you're registering, and a rejected nick tells
  you what's actually wrong with it rather than restating the rules.
- **Channels** with persistent history (`#general`, `#random`, `#dev`, `#help`).
- **Live presence** — the sidebar shows who is connected right now.
- **Keyboard first** — `tab` / `shift+tab` cycle channels, `enter` sends.
  Clicking a channel and scrolling with the wheel work too.
- **Slash commands** — `/nick <name>` to rename (past messages follow you, since
  they reference your account rather than your name), `/help` for the list.
- **Colour** — per-user colours so people stay recognisable at a glance.
- **One static binary.** Pure-Go SQLite, so no libc, no database server, and
  nothing to install on the host but the file itself.

## Running it locally

```sh
go build -o shh-chat .
./shh-chat
# then, in another terminal:
ssh -p 2222 me@localhost
```

Configuration is three environment variables:

| Variable   | Default   | Meaning                                  |
|------------|-----------|------------------------------------------|
| `SHH_HOST` | `0.0.0.0` | Address to bind                          |
| `SHH_PORT` | `2222`    | Port to listen on                        |
| `SHH_DATA` | `data`    | Directory for the database and host key  |

The first run generates an SSH host key in `SHH_DATA`. Keep that directory —
replacing the host key makes every returning client print a scary mismatch
warning.

## Deploying

It ships as one static binary under systemd — no Docker, no runtime deps.

```sh
./deploy.sh root@164.92.249.93        # cross-compiles and ships
```

First time only, on the server: `/opt/shh-chat/setup.sh` creates the `shh`
user, installs the unit and opens the port.

### Taking port 22

`ssh you@chat.shh` with no `-p` means literally port 22, which the host's own
`sshd` owns. `deploy/take-port-22.sh` moves sshd aside, in two phases, because
the dangerous step is removing port 22 before the new port is proven:

```sh
./take-port-22.sh prepare     # sshd on BOTH 22 and 2222, ufw opened
# verify `ssh -p 2222 root@host` in a separate terminal, LEAVE IT OPEN
./take-port-22.sh commit      # drop 22, freeing it
./take-port-22.sh rollback    # undo
```

Two things make this bite if done by hand, and both are handled:

- Ubuntu's `ufw allow OpenSSH` opens **port 22 only** and does not follow sshd
  to a new port, so moving sshd without opening 2222 first locks you out.
- On Debian/Ubuntu, `ssh.socket` overrides `Port` in `sshd_config`, so a plain
  reload silently keeps listening on 22 alone.

DigitalOcean's **Web Console** (Droplet → Access) reaches the machine without
sshd at all. That is the recovery path — know where it is before you start.

Afterwards, anything deploying to that droplet needs the new port, including
this project (`SSH_PORT=2222 ./deploy.sh`).

## Layout

| File         | What's in it                                           |
|--------------|--------------------------------------------------------|
| `main.go`    | SSH server wiring and the broadcast hub                 |
| `onboard.go` | First-run wizard: welcome, nick registration, ready     |
| `tui.go`     | The chat itself: channels, transcript, composer         |
| `styles.go`  | Shared palette — named tones, not raw colours           |
| `render.go`  | Per-session renderer and key identity                   |
| `db.go`      | SQLite schema, queries, nick validation                 |

Adding a channel is one line — the `channels` slice at the top of `db.go`.

## Notes

Two things about rendering over SSH that are easy to get wrong, both handled in
`render.go`:

- Lip Gloss's package-level renderer inspects the *server* process's stdout. Under
  Docker or systemd that isn't a terminal, so every style silently loses its
  colour. The renderer has to be built from the session instead.
- wish's `MakeRenderer` enables termenv's colour cache, which eagerly sends an
  OSC 11 background-colour query and reads the answer off the session — which
  eats whatever the user typed first. Nothing here uses `AdaptiveColor`, so that
  query is skipped and the background set explicitly.

Built on [wish](https://github.com/charmbracelet/wish),
[Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss). Pinned to the v1
(`github.com/charmbracelet/...`) line; the newer `charm.land/...` v2 modules
require Go 1.26 and a Bubble Tea v2 rewrite.
