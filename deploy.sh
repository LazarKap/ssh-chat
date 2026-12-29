#!/bin/bash
# Deploys shh-chat to the droplet and rebuilds the container there.
set -euo pipefail

SERVER="${SHH_SERVER:-root@139.59.153.121}"
REMOTE_PATH="${SHH_REMOTE_PATH:-/root/shh-chat}"

echo "Syncing source to $SERVER:$REMOTE_PATH ..."
rsync -avz --delete \
  --exclude '.git' \
  --exclude '.DS_Store' \
  --exclude 'data' \
  --exclude 'shh-chat' \
  ./ "$SERVER:$REMOTE_PATH/"

echo "Rebuilding and restarting ..."
ssh "$SERVER" "cd $REMOTE_PATH && docker compose up -d --build"

echo
echo "Done. Connect with:"
echo "  ssh -p 2222 anyname@${SERVER#*@}"
