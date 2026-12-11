#!/bin/bash
# ~/code/leeforest/scripts/pull-backups.sh (dev machine)
#
# Pull the newest VPS-local backup snapshot to the dev machine
# (weekly cadence; run via cron, a systemd user timer, or by hand).
# Also prunes local copies older than 90 days.
#
# Depends on: ssh alias "leeforestvps", and on
# deploy/backup-snapshot.sh having been run on the VPS
# (snapshots at ~/backups/leeforest-backup-*.tar.gz)

set -euo pipefail

REMOTE="leeforestvps"
REMOTE_DIR='backups'
LOCAL_DIR="$HOME/code/leeforest/backups"
RETENTION_DAYS=90

mkdir -p "$LOCAL_DIR"

echo "[pull-backups] Fetching snapshot list from $REMOTE..."
REMOTE_SNAPSHOTS="$(ssh "$REMOTE" "ls -1t '$REMOTE_DIR'/leeforest-backup-*.tar.gz 2>/dev/null | head -1")"

if [ -z "$REMOTE_SNAPSHOTS" ] ; then
    echo "[pull-backups] No snapshots found on $REMOTE in ~/$REMOTE_DIR — nothing to pull."
    exit 0
fi

NEWEST="${REMOTE_SNAPSHOTS##*/}"
LOCAL_PATH="$LOCAL_DIR/$NEWEST"

if [ -e "$LOCAL_PATH" ]; then
    echo "[pull-backups] Newest snapshot $NEWEST already present locally."
    exit 0
fi

echo "[pull-backups] Pulling $NEWEST ..."
scp "$REMOTE:$REMOTE_DIR/$NEWEST" "$LOCAL_PATH"
echo "[pull-backups] Pulled to $LOCAL_PATH"

find "$LOCAL_DIR" -name "leeforest-backup-*.tar.gz" -mtime +"$RETENTION_DAYS" -delete
echo "[pull-backups] Done."
