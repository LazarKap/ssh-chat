#!/bin/bash
# One-time setup for ssh-chat on an Ubuntu droplet. Run as root, on the server.
#
# This does NOT move sshd. Run take-port-22.sh separately for that, and only
# set SSHCHAT_PORT=22 here once port 22 is actually free.
set -euo pipefail

PORT="${SSHCHAT_PORT:-2222}"
DIR=/opt/ssh-chat

[[ $EUID -eq 0 ]] || { echo "run as root" >&2; exit 1; }

id -u sshchat >/dev/null 2>&1 || useradd --system --home "$DIR" --shell /usr/sbin/nologin sshchat
mkdir -p "$DIR/data"
chown -R sshchat:sshchat "$DIR"
chmod 700 "$DIR/data"

echo "SSHCHAT_PORT=$PORT" > "$DIR/env"

install -m644 "$(dirname "$0")/ssh-chat.service" /etc/systemd/system/ssh-chat.service
systemctl daemon-reload
systemctl enable ssh-chat >/dev/null

if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q "^Status: active"; then
	ufw allow "$PORT"/tcp >/dev/null
	echo "ufw: opened $PORT/tcp"
fi

echo "setup done. Deploy the binary with deploy/deploy.sh, then:"
echo "  systemctl start ssh-chat"
