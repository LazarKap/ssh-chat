#!/bin/bash
# Build and ship shh-chat to the droplet. Usage: ./deploy.sh [root@host]
#
# SSH_PORT is the port the SERVER'S sshd is on — set it to 2222 after you have
# run take-port-22.sh, since this script can no longer reach the box on 22.
set -euo pipefail

HOST="${1:-${SHH_SERVER:-root@164.92.249.93}}"
SSH_PORT="${SSH_PORT:-22}"
DIR=/opt/shh-chat

cd "$(dirname "$0")"

echo "Building for linux/amd64 ..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o build/shh-chat .

echo "Shipping to $HOST (ssh port $SSH_PORT) ..."
rsync -az -e "ssh -p $SSH_PORT" build/shh-chat deploy/shh-chat.service deploy/setup.sh deploy/take-port-22.sh \
	"$HOST:$DIR/"

ssh -p "$SSH_PORT" "$HOST" "
	set -e
	chmod +x $DIR/shh-chat $DIR/setup.sh $DIR/take-port-22.sh
	chown shh:shh $DIR/shh-chat 2>/dev/null || true
	install -m644 $DIR/shh-chat.service /etc/systemd/system/shh-chat.service
	systemctl daemon-reload
	systemctl restart shh-chat
	sleep 1
	systemctl is-active shh-chat
"
echo "deployed"
