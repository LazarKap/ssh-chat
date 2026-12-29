#!/bin/bash
# Build and ship ssh-chat to the droplet. Usage: ./deploy.sh [root@host]
#
# SSH_PORT is the port the SERVER'S sshd is on — set it to 2222 after you have
# run take-port-22.sh, since this script can no longer reach the box on 22.
set -euo pipefail

HOST="${1:-${SSHCHAT_SERVER:-root@164.92.249.93}}"
SSH_PORT="${SSH_PORT:-22}"
DIR=/opt/ssh-chat

cd "$(dirname "$0")"

echo "Building for linux/amd64 ..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o build/ssh-chat .

echo "Shipping the landing page ..."
# Screenshots live in docs/ for the README; the site serves its own copies.
cp docs/01-welcome.svg docs/02-nick.svg docs/03-room.svg web/
rsync -az -e "ssh -p $SSH_PORT" web/ "$HOST:/var/www/chat/"

echo "Shipping to $HOST (ssh port $SSH_PORT) ..."
rsync -az -e "ssh -p $SSH_PORT" build/ssh-chat deploy/ssh-chat.service deploy/setup.sh deploy/take-port-22.sh \
	"$HOST:$DIR/"

# SSHCHAT_PORT only applies on the very first deploy, when setup.sh runs. After
# that the port lives in /opt/ssh-chat/env on the server.
ssh -p "$SSH_PORT" "$HOST" "
	set -e
	chmod +x $DIR/ssh-chat $DIR/setup.sh $DIR/take-port-22.sh
	id -u sshchat >/dev/null 2>&1 || SSHCHAT_PORT='${SSHCHAT_PORT:-2222}' $DIR/setup.sh
	chown sshchat:sshchat $DIR/ssh-chat
	install -m644 $DIR/ssh-chat.service /etc/systemd/system/ssh-chat.service
	systemctl daemon-reload
	systemctl restart ssh-chat
	sleep 1
	systemctl is-active ssh-chat
	echo \"listening on: \$(grep SSHCHAT_PORT $DIR/env)\"
"
echo "deployed"
