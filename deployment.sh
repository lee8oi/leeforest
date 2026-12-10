#!/bin/bash
# deployment.sh — Initial Leeforest Gateway server setup (run as root on a
# fresh Debian 12 VPS).
#
# Prerequisites (checked before anything runs):
#   - git, go (1.26+), and curl installed
#   - SSH key access configured for the leeforest user (done manually;
#     copy your pubkey into the user's authorized_keys afterwards)
#
# Idempotent: safe to re-run on an existing installation. Existing
# config.json, certs, and apps are never touched.

set -euo pipefail

SERVICE_USER="leeforest"
OPT_ROOT="/opt/leeforest"
GIT_ROOT="/opt/git"

# --- Prerequisite checks -------------------------------------------------
fail=0
for cmd in git go curl; do
    if ! command -v "$cmd" >/dev/null 2>&1; then
        echo "MISSING PREREQUISITE: $cmd is not installed"
        fail=1
    fi
done
if [ "$fail" = 1 ]; then
    echo "Install the missing prerequisites and re-run. On Debian:"
    echo "  apt-get install -y git curl"
    echo "  See https://go.dev/dl/ for Go 1.26+"
    exit 1
fi
if ! go version | grep -qE 'go1\.(2[6-9]|[3-9][0-9])'; then
    echo "WARNING: Go older than 1.26 detected ($(go version)); post-receive hooks may fail to build"
fi

# --- Service user ---------------------------------------------------------
if id "$SERVICE_USER" >/dev/null 2>&1; then
    echo "User $SERVICE_USER already exists"
else
    useradd -r -s /bin/false -d "$OPT_ROOT" "$SERVICE_USER"
    echo "Created user $SERVICE_USER"
fi

# --- Directory structure --------------------------------------------------
mkdir -p "$OPT_ROOT"/{www,certs,apps,scripts} "$GIT_ROOT"
chown -R "$SERVICE_USER:$SERVICE_USER" "$OPT_ROOT" "$GIT_ROOT"

# --- Journal access (no sudo for log reading) ------------------------------
# The leeforest user reads gateway logs via the systemd-journal group.
if ! id -nG "$SERVICE_USER" | tr ' ' '\n' | grep -qx systemd-journal; then
    usermod -aG systemd-journal "$SERVICE_USER"
    echo "Added $SERVICE_USER to systemd-journal group (takes effect in new sessions)"
else
    echo "$SERVICE_USER already in systemd-journal group"
fi

# --- No sudo for the gateway user --------------------------------------------
# Runtime is fully user-space: deploys signal the gateway (same user) and
# systemd Restart=always revives it; logs are read via systemd-journal.
# Any sudoers rules for this user (including legacy ones from older setups)
# are removed. Root is console/provisioning-only.
if [ -f /etc/sudoers.d/leeforest ]; then
    rm /etc/sudoers.d/leeforest
    echo "Removed /etc/sudoers.d/leeforest (runtime needs no sudo)"
fi
if id -nG "$SERVICE_USER" | grep -qw sudo; then
    deluser "$SERVICE_USER" sudo
    echo "Removed $SERVICE_USER from sudo group"
fi

# --- Service file -----------------------------------------------------------
cp "$(dirname "$0")/deploy/leeforest.service" /etc/systemd/system/leeforest.service
chmod 0644 /etc/systemd/system/leeforest.service
systemctl daemon-reload
systemctl enable leeforest
echo "Service file installed and enabled. NOT started — config.json must"
echo "exist at $OPT_ROOT/config.json first (see config.json.example)."
echo "Then: systemctl start leeforest"
