#!/bin/bash
# Moves this droplet's real sshd off port 22 so shh-chat can have it.
#
# Run this ON the droplet. It is deliberately two-phase, because the dangerous
# part is not moving sshd — it is removing port 22 before you have proven the
# new port works. Lose both and you are locked out of the box.
#
#   ./take-port-22.sh prepare    sshd listens on BOTH 22 and 2222
#   <you verify 2222 works from another terminal, and keep it open>
#   ./take-port-22.sh commit     drop 22, freeing it for shh-chat
#   ./take-port-22.sh rollback   put sshd back on 22 alone
#
# If anything goes wrong, DigitalOcean's web Console (Droplet -> Access ->
# Launch Droplet Console) reaches the machine without sshd at all. That is the
# recovery path; know where it is before you start.
set -euo pipefail

SSHD_PORT="${SSHD_PORT:-2222}"
CONF=/etc/ssh/sshd_config.d/10-shh-chat-port.conf
BACKUP=/root/sshd_config.before-shh-chat

die() { echo "error: $*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || die "run as root"
[[ -d /etc/ssh/sshd_config.d ]] || die "no /etc/ssh/sshd_config.d; this sshd may not support drop-ins"
grep -qE '^[[:space:]]*Include[[:space:]]+/etc/ssh/sshd_config\.d/' /etc/ssh/sshd_config \
  || die "sshd_config does not Include sshd_config.d; edit /etc/ssh/sshd_config by hand instead"

# Opens a port on whichever firewall is actually active. A cloud firewall
# configured in the DigitalOcean panel is NOT visible here — check it yourself,
# because it will silently drop the new port and that is the usual way people
# lock themselves out.
open_firewall() {
	local port=$1
	if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q "^Status: active"; then
		ufw allow "$port"/tcp
	fi
	if command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
		firewall-cmd --permanent --add-port="$port"/tcp && firewall-cmd --reload
	fi
}

listening_on() { ss -tln | grep -qE "[:.]$1[[:space:]]"; }

case "${1:-}" in
prepare)
	[[ -f $BACKUP ]] || cp /etc/ssh/sshd_config "$BACKUP"

	open_firewall "$SSHD_PORT"

	# Both ports, so the session you are reading this in cannot be cut off.
	printf 'Port 22\nPort %s\n' "$SSHD_PORT" > "$CONF"
	sshd -t || { rm -f "$CONF"; die "sshd config invalid; nothing changed"; }
	systemctl reload ssh 2>/dev/null || systemctl reload sshd

	# Debian's socket activation overrides sshd_config's Port, so a plain
	# reload would silently keep listening on 22 only.
	if systemctl is-enabled ssh.socket >/dev/null 2>&1; then
		echo "note: ssh.socket is enabled and overrides Port; switching to the service"
		systemctl disable --now ssh.socket
		systemctl enable --now ssh.service
	fi

	sleep 1
	listening_on "$SSHD_PORT" || die "sshd is not listening on $SSHD_PORT; investigate before continuing"

	cat <<MSG

prepare done. sshd now listens on 22 and $SSHD_PORT.

NEXT, from your laptop, in a SEPARATE terminal, and LEAVE IT OPEN:

    ssh -p $SSHD_PORT root@<this-droplet>

Only once that works, come back and run:

    ./take-port-22.sh commit

If it does not work, the cause is almost always a DigitalOcean cloud firewall
with no rule for $SSHD_PORT. Add one in the panel, then retry.
MSG
	;;

commit)
	listening_on "$SSHD_PORT" || die "sshd is not on $SSHD_PORT; run prepare first"

	# Refuse to strand anyone who is only connected over port 22.
	if [[ "${SSH_CONNECTION:-}" == *" 22" ]]; then
		die "you are connected over port 22. Reconnect on $SSHD_PORT first, then commit."
	fi

	printf 'Port %s\n' "$SSHD_PORT" > "$CONF"
	sshd -t || { printf 'Port 22\nPort %s\n' "$SSHD_PORT" > "$CONF"; die "sshd config invalid; reverted"; }
	systemctl reload ssh 2>/dev/null || systemctl reload sshd

	sleep 1
	listening_on "$SSHD_PORT" || die "sshd vanished from $SSHD_PORT; use the DO console"
	if listening_on 22; then
		echo "warning: something is still on port 22 — shh-chat will fail to bind" >&2
	fi

	cat <<MSG

commit done. Port 22 is free and sshd is on $SSHD_PORT.

Update anything that deploys to this droplet to use the new port:
  - natasa-site/deploy.sh      rsync -e 'ssh -p $SSHD_PORT' / ssh -p $SSHD_PORT
  - ourbit GitHub secrets      add -p $SSHD_PORT to its ssh and scp calls

Then publish shh-chat on 22:
  cd /root/shh-chat && SHH_PUBLIC_PORT=22 docker compose up -d --build
MSG
	;;

rollback)
	printf 'Port 22\n' > "$CONF"
	sshd -t || die "sshd config invalid; fix $CONF by hand via the DO console"
	systemctl reload ssh 2>/dev/null || systemctl reload sshd
	sleep 1
	listening_on 22 && echo "rolled back: sshd is on 22 again" || die "sshd not on 22; use the DO console"
	;;

*)
	sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//'
	exit 1
	;;
esac
