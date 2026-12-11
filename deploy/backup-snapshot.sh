#!/bin/bash
# /opt/leeforest/scripts/backup-snapshot.sh
#
# Daily VPS-local backup snapshot (user cron, no sudo):
#   - config.json (+ its stray backups)
#   - /opt/git bare repos WITH hooks and info/exclude
#   - /etc/systemd/system/leeforest.service (world-readable)
#   - /opt/leeforest/certs (Autocert cache; re-provisionable but cheap)
# Not included: VPS-only www/ sites (kept elsewhere), binaries, static
# tree, caches — all reproducible from repo + config + certs.
#
# Snapshots land in ~/backups/ as leeforest-backup-YYYYMMDD-HHMMSS.tar.gz
# (built in a tmp dir, then atomically moved into place). Prunes
# snapshots older than 7 days.
#
# Repo copy: deploy/backup-snapshot.sh — keep in sync; deploy by copying
# to /opt/leeforest/scripts/ on the VPS (see Backup section in
# docs/gateway-operations.md).

set -euo pipefail

TIMESTAMP="$(date -u +%Y%m%d-%H%M%S)"
BACKUP_DIR="$HOME/backups"
TMP_DIR="$HOME/.backup-tmp"
SNAPSHOT="$BACKUP_DIR/leeforest-backup-$TIMESTAMP.tar.gz"
RETENTION_DAYS=7

log() { echo "[backup-snapshot] $*"; }

mkdir -p "$BACKUP_DIR"
rm -rf "$TMP_DIR"
mkdir -p "$TMP_DIR"

# stage 1: configuration
mkdir -p "$TMP_DIR/config"
cp -a "$HOME/config.json" "$TMP_DIR/config/"
# stray config backups (may exist; ignore failure if not)
cp -a "$HOME"/config.json.bak "$HOME"/config.json.backup-* "$TMP_DIR/config/" 2>/dev/null || true
# systemd unit (world-readable; captures any drift from the repo copy)
mkdir -p "$TMP_DIR/systemd"
cp -a /etc/systemd/system/leeforest.service "$TMP_DIR/systemd/"

# stage 2: certs
mkdir -p "$TMP_DIR/certs"
cp -a "$HOME/certs/." "$TMP_DIR/certs/"

# stage 3: bare repos, including hooks and info/exclude
mkdir -p "$TMP_DIR/git"
for repo in /opt/git/*.git; do
    cp -a "$repo" "$TMP_DIR/git/$(basename "$repo")"
done

# archive (atomic: build in tmp, then move)
log "Creating $SNAPSHOT ..."
tar -C "$TMP_DIR" -czf "$SNAPSHOT.tmp" config systemd certs git
mv "$SNAPSHOT.tmp" "$SNAPSHOT"
rm -rf "$TMP_DIR"

log "Snapshot complete: $SNAPSHOT ($(du -h "$SNAPSHOT" | cut -f1))"

# prune old snapshots (keep $RETENTION_DAYS)
log "Pruning snapshots older than $RETENTION_DAYS days..."
find "$BACKUP_DIR" -name "leeforest-backup-*.tar.gz" -mtime +"$RETENTION_DAYS" -delete
log "Done. Current snapshots:"
ls -1t "$BACKUP_DIR" | head -5
