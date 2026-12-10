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

# --- Sudoers (scoped, no broad grants) ------------------------------------
# The post-receive hook needs to restart the gateway; operators need to
# read recent logs. Nothing else is passwordless.
SUDOERS_FILE="/etc/sudoers.d/leeforest"
if [ ! -f "$SUDOERS_FILE" ]; then
    cat > "$SUDOERS_FILE" <<'EOF'
leeforest ALL=(ALL) NOPASSWD: /usr/bin/systemctl restart leeforest
leeforest ALL=(ALL) NOPASSWD: /usr/bin/journalctl -u leeforest -n 50 --no-pager
EOF
    chmod 0440 "$SUDOERS_FILE"
    visudo -c -f "$SUDOERS_FILE"
    echo "Installed $SUDOERS_FILE (scoped NOPASSWD rules only)"
else
    echo "$SUDOERS_FILE exists; left untouched"
fi

# --- Service file -----------------------------------------------------------
cp "$(dirname "$0")/deploy/leeforest.service" /etc/systemd/system/leeforest.service
chmod 0644 /etc/systemd/system/leeforest.service
systemctl daemon-reload
systemctl enable leeforest
echo "Service file installed and enabled. NOT started — config.json must"
echo "exist at $OPT_ROOT/config.json first (see config.json.example)."
echo "Then: systemctl start leeforest"
