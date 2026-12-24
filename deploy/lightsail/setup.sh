#!/usr/bin/env bash
# One-time server setup for Ubuntu 24.04. Safe to run again.
#   sudo bash setup.sh
# If the repository is not on the server yet, fetch just this file first (see README.md).
set -Eeuo pipefail

REPO_URL=${REPO_URL:-https://github.com/vuongthanh148/dodongtruongthoi_be.git}
BRANCH=${BRANCH:-main}
ROOT=/opt/dodong
export DEBIAN_FRONTEND=noninteractive

log() { echo "== $*"; }
[ "$(id -u)" = 0 ] || { echo "run as root: sudo bash setup.sh"; exit 1; }

log "packages and security updates"
apt-get update -y
apt-get upgrade -y
apt-get install -y ca-certificates curl git ufw locales unattended-upgrades docker.io docker-compose-v2 docker-buildx
cat >/etc/apt/apt.conf.d/20auto-upgrades <<'CONF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
CONF

log "swap file 2 GB, swappiness 10"
if ! swapon --show=NAME --noheadings | grep -qx /swapfile; then
  if [ ! -f /swapfile ]; then
    fallocate -l 2G /swapfile
    chmod 600 /swapfile
    mkswap /swapfile
  fi
  swapon /swapfile
fi
grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >>/etc/fstab
echo 'vm.swappiness=10' >/etc/sysctl.d/99-dodong.conf
sysctl -q -p /etc/sysctl.d/99-dodong.conf

log "time zone Asia/Ho_Chi_Minh and locale vi_VN.UTF-8"
timedatectl set-timezone Asia/Ho_Chi_Minh
locale-gen vi_VN.UTF-8
update-locale LANG=vi_VN.UTF-8

log "firewall: only 22 and 443"
ufw default deny incoming
ufw default allow outgoing
ufw allow 22/tcp
ufw allow 443/tcp
ufw allow 443/udp
ufw --force enable
# Docker publishes ports around ufw. That is fine here because docker-compose.yml publishes only 443.

log "SSH: key login only"
has_key=0
for f in /home/ubuntu/.ssh/authorized_keys /root/.ssh/authorized_keys; do
  [ -s "$f" ] && has_key=1
done
if [ "$has_key" = 1 ]; then
  cat >/etc/ssh/sshd_config.d/00-dodong.conf <<'CONF'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin prohibit-password
CONF
  sshd -t && systemctl reload ssh
else
  echo "WARNING: no authorized_keys found, password login left ON so you are not locked out."
fi

log "folders"
install -d -m 700 -o root -g root "$ROOT"
if [ ! -d "$ROOT/repo/.git" ]; then
  git clone --branch "$BRANCH" "$REPO_URL" "$ROOT/repo"
fi
# Which branch the timer deploys. Written once; edit the file to change it.
[ -f "$ROOT/deploy.conf" ] || printf 'BRANCH=%s\n' "$BRANCH" >"$ROOT/deploy.conf"
chmod 600 "$ROOT/deploy.conf"

log "systemd units"
cp "$ROOT/repo/deploy/lightsail/dodong-deploy.service" "$ROOT/repo/deploy/lightsail/dodong-deploy.timer" /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now docker
chmod +x "$ROOT"/repo/deploy/lightsail/*.sh

cat <<'MSG'

Setup done. The deploy timer is installed but NOT started: it starts after the first deploy works.
Next: create /opt/dodong/api.env (README.md, step 2).
MSG
