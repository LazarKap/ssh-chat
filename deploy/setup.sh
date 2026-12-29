#!/bin/bash
# One-time setup for shh-chat on an Ubuntu droplet. Run as root, on the server.
#
# This does NOT move sshd. Run take-port-22.sh separately for that, and only
# set SHH_PORT=22 here once port 22 is actually free.
set -euo pipefail

PORT="${SHH_PORT:-2222}"
DIR=/opt/shh-chat

[[ $EUID -eq 0 ]] || { echo "run as root" >&2; exit 1; }

id -u shh >/dev/null 2>&1 || useradd --system --home "$DIR" --shell /usr/sbin/nologin shh
mkdir -p "$DIR/data"
chown -R shh:shh "$DIR"
chmod 700 "$DIR/data"

echo "SHH_PORT=$PORT" > "$DIR/env"

install -m644 "$(dirname "$0")/shh-chat.service" /etc/systemd/system/shh-chat.service
systemctl daemon-reload
systemctl enable shh-chat >/dev/null

if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q "^Status: active"; then
	ufw allow "$PORT"/tcp >/dev/null
	echo "ufw: opened $PORT/tcp"
fi

echo "setup done. Deploy the binary with deploy/deploy.sh, then:"
echo "  systemctl start shh-chat"
