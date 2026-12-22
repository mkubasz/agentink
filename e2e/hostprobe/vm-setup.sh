#!/usr/bin/env bash
# Inside the machine, as root: a real OpenSSH server, as a rented VPS has, and
# what `just gate` compiles with. Argument: the account the probe uses.
set -euo pipefail
account=$1
key=$(cat) # before apt-get, which reads the same input
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq openssh-server iptables git build-essential curl ca-certificates \
  python3 unzip xz-utils time iproute2 >/dev/null
cat >/etc/ssh/sshd_config.d/10-probe.conf <<'CONF'
Port 2222
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
CONF
install -d -m 700 -o "$account" -g "$account" "/home/$account/.ssh"
install -m 600 -o "$account" -g "$account" /dev/stdin "/home/$account/.ssh/authorized_keys" <<<"$key"
# The recipes make their temporary directories where macOS wants them.
install -d -m 1777 /private/tmp
systemctl daemon-reload
systemctl enable -q ssh.socket 2>/dev/null || systemctl enable -q ssh
systemctl restart ssh.socket 2>/dev/null || true
systemctl restart ssh
# Without this every Rex session ends about 10 s after the last logout, and
# `rex server install` may not turn it on: it is the owner's one sudo on a VPS.
loginctl enable-linger "$account"
# When memory runs out the kernel may take the account's service manager (it runs at
# 100, programs at 0), and every Rex session goes with it until the next login. Not
# below 0: programs inherit the setting, so a lower one would shield the hog too.
mkdir -p /etc/systemd/system/user@.service.d
printf '[Service]\nOOMScoreAdjust=0\nRestart=on-failure\n' >/etc/systemd/system/user@.service.d/agentink.conf
systemctl daemon-reload
systemctl restart "user@$(id -u "$account").service"
