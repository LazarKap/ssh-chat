# shh

A Discord-shaped chat server you reach over SSH. No install, no signup form, no
password — the SSH key you connect with *is* your account.

```
ssh -p 2222 anyname@your-server
```

First connection with an unrecognised key drops you into a one-field signup:
pick a username, press enter, you're in. Every connection after that signs you
in automatically.

## What it does

- **Key-based accounts.** Your public key is the identity. Nothing to remember,
  nothing to leak, no password reset flow.
- **Channels** with persistent history (`#general`, `#random`, `#dev`, `#help`).
- **Live presence** — the sidebar shows who is connected right now.
- **Mouse support** — click a channel to jump to it, scroll the transcript with
  the wheel. Keyboard works too: `tab` / `shift+tab` to cycle channels.
- **Colour** — per-user colours so people stay recognisable at a glance.
- **One static binary.** Pure-Go SQLite, so no libc, no database server.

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

The droplet's real `sshd` already owns port 22, so this listens on 2222:

```sh
./deploy.sh                      # defaults to root@139.59.153.121
SHH_SERVER=root@1.2.3.4 ./deploy.sh
```

That rsyncs the source and runs `docker compose up -d --build` on the server.
Data lives in a named volume, so rebuilds don't lose accounts or history.

To eventually get the clean `ssh you@chat.shh` with no `-p`, either move the
host's `sshd` to another port and change the published port to `22:2222`, or
give the chat its own droplet.

## Layout

| File         | What's in it                                           |
|--------------|--------------------------------------------------------|
| `main.go`    | SSH server wiring and the broadcast hub                 |
| `tui.go`     | The Bubble Tea model: signup, channels, transcript      |
| `render.go`  | Per-session colour setup                                |
| `db.go`      | SQLite schema and queries                               |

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
