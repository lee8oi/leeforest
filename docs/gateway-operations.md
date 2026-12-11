# Leeforest Gateway — Operations Manual

> Practical guide for deploying, configuring, and operating the gateway. Companion to gateway-structure.md; see also gateway-quickref.md.

## VPS Details

- Host: server1.leeforest.dev
- IP: 66.29.133.233
- OS: Debian 12, kernel 6.1.0-52-amd64
- Provider: Spark Hosting
- User: leeforest
- SSH alias: `ssh leeforestvps` (key-based, root disabled, password auth disabled)

## Directory Layout

    /opt/leeforest/
    ├── leeforest              # Gateway binary
    ├── leeforest.pid          # PID file (written at startup, removed at shutdown)
    ├── config.json            # Live configuration (NOT in git)
    ├── certs/                 # Autocert certificate cache (0700 perms)
    ├── www/                   # Static file root
    ├── apps/                  # Child app binaries
    │   └── <appname>/
    │       └── <appname>      # Compiled binary
    └── scripts/
        └── reload-gateway.sh  # SIGHUP reload script

    /opt/git/
    ├── leeforest.git          # Gateway bare repo (push-to-deploy)
    ├── <appname>.git          # Child app bare repos (push-to-deploy)

    /etc/systemd/system/
    └── leeforest.service      # Systemd unit file

## Development Environment

- Native Ubuntu (as of December 2026; previously WSL)
- Project path: `~/code/leeforest`
- Cross-compile: `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`

## Git Repository Topology

### Remotes and branches

    origin  git@github.com:lee8oi/leeforest.git   (stable mirror, both fetch/push)
    vps     ssh://leeforestvps/opt/git/leeforest.git  (bare repo, push-to-deploy)

- **`dev`** — development branch. Push to VPS for safekeeping: `git push vps dev`.
  Pushing dev does NOT deploy (the post-receive hook only deploys `main`);
  it serves as an offsite backup and history.
- **`main`** — stable branch. `git push vps main` deploys to the VPS
  (post-receive hook builds and restarts). `git push origin main` updates
  the GitHub mirror at stable milestones.

Workflow: develop on `dev` → merge to `main` at a stable milestone →
push `main` to both remotes.

- `.gitattributes`: explicit `eol=lf` for Go, shell, Makefile, systemd,
  JSON, markdown, and VERSION files (repo was renormalized to LF in
  December 2026)
- `.gitignore`: excludes `config.json`, `bin/`, editor files, OS files

### .gitignore (full content)

    # Binaries
    bin/

    # Local config overrides (production secrets)
    config.local.json
    config.production.json
    config.json

    # Editor files
    .vscode/
    .idea/
    *.swp
    *.swo
    *~

    # OS files
    .DS_Store
    Thumbs.db

### .gitattributes (full content)

    * text=auto

    *.go text eol=lf
    *.sh text eol=lf
    Makefile text eol=lf
    *.service text eol=lf
    *.json text eol=lf
    *.md text eol=lf
    VERSION text eol=lf

    *.png binary
    *.jpg binary
    *.ico binary

## Deployment Workflows

### Gateway Code Deployment

Push to main triggers the post-receive hook:

    git push vps main

The hook serializes with `flock`, checks out code, cleans stale
tracked files, builds the binary, and signals the gateway to exit.

**Design note on the clean step:** the worktree root doubles as the
leeforest user's `$HOME`, so an exclusion-flag clean (`-e`) proved
dangerous — a dry run showed it would delete `.ssh/`, `.cache/`,
`.bashrc`, and VPS-only sites under `www/`. Instead the hook runs plain
`git clean -fd`, which never removes ignored files, and the protection
list for live/unmanaged files lives in the bare repo's `info/exclude`.
That file is the single reviewable contract; extend it whenever a new
live file or VPS-only directory appears at the worktree root.

**Post-receive hook** (repo copy at `deploy/post-receive.hook`, live at
`/opt/git/leeforest.git/hooks/post-receive`):

    #!/bin/bash
    #
    # Gateway deploy hook: build on push to main, signal gateway to exit,
    # let systemd Restart=always revive it with the new binary.
    #
    # Serialization: flock on a lock file so concurrent pushes queue instead
    # of interleaving checkouts/builds (each build takes ~10-30s).
    # Stale-file cleanup: plain "git clean -fd" removes files deleted from
    # the repo but NEVER touches ignored files. The protection list for
    # live/unmanaged files (config.json, certs/, apps/, $HOME dotfiles,
    # VPS-only www/ sites, ...) lives in $GIT_DIR/info/exclude so it can be
    # reviewed and extended without editing this hook.

    set -u

    TARGET="/opt/leeforest"
    GIT_DIR="/opt/git/leeforest.git"

    exec 9>"$GIT_DIR/.deploy.lock"
    flock 9

    while read oldrev newrev ref; do
        branch=$(echo "$ref" | sed 's|refs/heads/||')
        if [ "$branch" = "main" ]; then
            echo "Deploying main branch..."

            git --work-tree="$TARGET" --git-dir="$GIT_DIR" checkout -f main

            # Remove files deleted from the repo. Respects .gitignore and
            # info/exclude, so live files survive (see header comment).
            git --work-tree="$TARGET" --git-dir="$GIT_DIR" clean -fd

            # Build the Go binary
            cd "$TARGET" || exit 1
            echo "Building binary..."
            if ! go build -o leeforest ./cmd/gateway; then
                echo "Build failed! Aborting deployment."
                exit 1
            fi
            echo "Build successful."

            # Signal the gateway to exit; systemd Restart=always brings
            # it back with the new binary. No sudo needed - the hook and
            # the gateway run as the same user.
            if [ -f "$TARGET/leeforest.pid" ]; then
                kill -TERM "$(cat "$TARGET/leeforest.pid")" \
                    && echo "Gateway signaled to restart." \
                    || echo "WARNING: gateway PID found but kill failed - may need console systemctl start."
            else
                echo "WARNING: no PID file - gateway not running. Binary updated; use console: systemctl start leeforest"
            fi
            echo "Deployment complete."
        fi
    done

**Protection list** (`/opt/git/leeforest.git/info/exclude` on the VPS):

    # Live/VPS-only files protected from git clean -fd in the deploy hook.
    # git clean never removes ignored files, so this list is the contract.
    # Review whenever new live files appear at the worktree root.
    /.*
    /leeforest
    /leeforest.pid
    /config.json*
    /certs/
    /apps/
    /scripts/
    /go/
    /www-cdn/
    /www/relixa/
    /www/scaffold/
    /www/spacemonopoly/

Leading-slash patterns anchor to the worktree root, so `/.*` protects
home dotfiles without ignoring anything deeper in the tree.

**Key difference from child app hooks:** Gateway uses `systemctl restart` (full process restart) because the gateway binary itself changes. Child app hooks use SIGHUP (hot reload) because only config/routes change.

### Alternative: Make-based Deployment

The old scp/rsync-based Make targets (`make deploy`, `deploy-www`,
`deploy-config`) were **removed** in December 2026. They competed with
the git push-to-deploy flow and had drifted behind it (hard-coded IP,
rsync overwriting repo-managed `www/`). The Makefile now only provides
local targets:

- `make build` — Cross-compiles to `bin/leeforest`
- `make test` — Runs `go test ./...`
- `make run` — Builds and runs locally with `config.json`
- `make clean` — Removes `bin/`

Deploy with git only. `www/` static files deploy through the repo via
push-to-deploy (the post-receive checkout updates them).

## Child App Deployment

Child apps are deployed via their own bare git repos with post-receive hooks. See `docs/child-app.md` for the full procedure and hook template.

**Post-receive hook template for child apps:**

    #!/bin/bash
    set -e

    APP_NAME="<appname>"
    TARGET="/opt/leeforest/apps/$APP_NAME"
    GIT_DIR="/opt/git/$APP_NAME.git"

    while read oldrev newrev ref; do
        branch=$(echo "$ref" | sed 's|refs/heads/||')
        if [ "$branch" = "main" ]; then
            echo "Deploying $APP_NAME..."

            mkdir -p "$TARGET"
            git --work-tree="$TARGET" --git-dir="$GIT_DIR" checkout -f main

            cd "$TARGET"
            echo "Building binary..."
            go build -o "$APP_NAME" .
            if [ $? -ne 0 ]; then
                echo "Build failed!"
                exit 1
            fi
            echo "Build successful."

            kill -SIGHUP "$(cat /opt/leeforest/leeforest.pid)"
            echo "Gateway signaled to reload."
        fi
    done

**Key difference:** Child app hooks end with `kill -SIGHUP` (hot reload) instead of `systemctl restart` (cold restart). The gateway stays running and picks up the new binary via config reconciliation.

## Config Schema Reference

Config lives at `/opt/leeforest/config.json` on the VPS. Example file (`config.json.example`) is in the repo:

    {
      "domain": "example.dev",
      "static_root": "/opt/leeforest/www",
      "cert_cache": "/opt/leeforest/certs",
      "listen_https": ":443",
      "listen_http": ":80",
      "redirect_http": true,
      "sites": [
        {
          "hostname": "app.example.dev",
          "upstream_port": 8081,
          "binary_path": "/opt/leeforest/apps/appname/appname"
        }
      ],
      "api_routes": [
        {
          "path": "/api/appname/",
          "upstream_port": 8081,
          "strip_prefix": true
        }
      ]
    }

### Field Reference

| Field | Type | Required | Default | Description |
|---|---|---|---|---|
| `domain` | string | Yes | — | Primary domain for TLS host policy |
| `static_root` | string | Yes | — | Directory for static file fallback |
| `cert_cache` | string | Yes | — | Autocert certificate cache directory |
| `listen_https` | string | No | `:443` | HTTPS listen address |
| `listen_http` | string | No | `:80` | HTTP listen address |
| `redirect_http` | bool | No | `false` | If true, HTTP redirects to HTTPS (ACME challenges still pass through) |
| `sites` | array | No | `[]` | Subdomain reverse proxy entries |
| `api_routes` | array | No | `[]` | Path-based reverse proxy entries |

**Site fields:**

| `hostname` | string | Yes | Subdomain for vhost matching (e.g., `app.leeforest.dev`) |
| `upstream_port` | int | Yes | Localhost port the child app listens on |
| `binary_path` | string | No | Absolute path to child app binary (empty = proxy-only site, no supervision) |

**APIRoute fields:**

| Field | Type | Required | Description |
|---|---|---|---|
| `path` | string | Yes | Path prefix to match (e.g., `/api/appname/`) |
| `upstream_port` | int | Yes | Localhost port to proxy to |
| `strip_prefix` | bool | No | If true, removes matched path prefix before forwarding |

**Prefix matching semantics:** an API route matches at a component
boundary. With `path: /api/app`, the route matches `/api/app`,
`/api/app/x`, and `/api/app/` — but NOT `/api/apple`. Routes with a
trailing slash (`/api/app/`) match everything under that directory;
routes without one match the exact path or a deeper component.

**Restart-required keys:** `listen_https`, `listen_http`, `cert_cache`,
and `redirect_http` are read only at startup. Changing them requires a
service restart (see Root Access below); SIGHUP reload does
not re-bind listeners or recreate the Autocert manager.

**IMPORTANT:** `config.json` is in `.gitignore` and must NOT be committed. It exists only on the VPS. `config.json.example` serves as the reference template in the repo.

## Port Allocation Registry

| Port | App | Status |
|---|---|---|
| 8081 | status | Active |
| 8082 | (available) | Reserved for next app |
| 8084 | testapp | Removed (temporary) |
| 8085+ | (available) | Available for new apps |

Convention: skip 8084 (previously used by temporary testapp). New apps should use 8082, then 8085, 8086, etc.

## Systemd Unit File

Located at `/etc/systemd/system/leeforest.service`. Repo copy at `deploy/leeforest.service`:

    [Unit]
    Description=Lee Forest Gateway Server
    After=network-online.target
    Wants=network-online.target

    [Service]
    Type=simple
    User=leeforest
    Group=leeforest
    WorkingDirectory=/opt/leeforest
    ExecStart=/opt/leeforest/leeforest -config /opt/leeforest/config.json
    Restart=always
    RestartSec=5

    # Hardening
    NoNewPrivileges=yes
    ProtectSystem=strict
    ReadWritePaths=/opt/leeforest
    ProtectHome=yes
    PrivateTmp=yes

    AmbientCapabilities=CAP_NET_BIND_SERVICE
    CapabilityBoundingSet=CAP_NET_BIND_SERVICE

    [Install]
    WantedBy=multi-user.target

The service file in the repo (`deploy/leeforest.service`) and on the VPS (`/etc/systemd/system/leeforest.service`) are kept in sync. If changes are needed:

    # Edit the repo copy, then deploy
    scp deploy/leeforest.service leeforestvps:/tmp/leeforest.service.new
        sudo mv /tmp/leeforest.service.new /etc/systemd/system/leeforest.service
        sudo systemctl daemon-reload
        sudo systemctl restart leeforest

### Initial Server Setup

The `deployment.sh` script (repo root) handles initial setup:

    # Create dedicated user
    sudo useradd -r -s /bin/false -d /opt/leeforest leeforest

    # Create directory structure
    sudo mkdir -p /opt/leeforest/{www,certs,apps,scripts}
    sudo chown -R leeforest:leeforest /opt/leeforest

    # Install the service file
    sudo cp deploy/leeforest.service /etc/systemd/system/
    sudo systemctl daemon-reload
    sudo systemctl enable leeforest
    sudo systemctl start leeforest

Prerequisites not in the script: Go must be installed on the VPS (for
post-receive hooks to compile), git installed, SSH key access
configured, and the bare repos present at `/opt/git/` with hooks.
See Task 6 in the roadmap for planned prerequisite checks.

## Reload Script

Located at `/opt/leeforest/scripts/reload-gateway.sh` (also tracked in repo at `deploy/reload-gateway.sh`):

    #!/bin/bash
    # /opt/leeforest/scripts/reload-gateway.sh
    #
    # Trigger a config reload on the gateway without restarting.
    # Usage: /opt/leeforest/scripts/reload-gateway.sh
    #
    # The gateway catches SIGHUP, reloads config.json, and spawns/stops child apps
    # as needed. Existing apps continue running uninterrupted.

    set -euo pipefail

    SCRIPT_NAME="$(basename "$0")"
    PID_FILE="/opt/leeforest/leeforest.pid"
    LOG_PREFIX="[gateway-reload]"

    log() {
        echo "$LOG_PREFIX $*"
    }

    # Check PID file exists
    if [ ! -f "$PID_FILE" ]; then
        log "ERROR: PID file not found at $PID_FILE"
        log "Is the gateway running?"
        exit 1
    fi

    # Read PID
    PID=$(cat "$PID_FILE")

    # Verify process is alive
    if ! kill -0 "$PID" 2>/dev/null; then
        log "ERROR: Gateway not running (PID $PID appears dead)"
        log "Try: systemctl start leeforest (requires console/root access)"
        exit 1
    fi

    log "Sending SIGHUP to gateway (PID $PID)..."
    kill -SIGHUP "$PID"

    # Wait briefly for reload to complete
    sleep 0.5

    # Verify gateway survived the signal
    if ! kill -0 "$PID" 2>/dev/null; then
        log "ERROR: Gateway crashed after signal"
        log "Check logs: journalctl -u leeforest -n 20"
        exit 1
    fi

    log "SUCCESS: Gateway reloaded config."
    log "Check child apps: journalctl -u leeforest -n 5 --no-pager | grep 'Started app'"
    exit 0

Runs as `leeforest` user, no sudo needed. Verifies gateway survived the signal. Reports next steps on failure.

## Root Access on the VPS (December 2026 redesign)

**There is no sudo for the `leeforest` user.** The entire runtime —
deploys, config reloads, log reading, child apps — operates entirely in
user space:

- **Deploys:** the post-receive hook sends `kill -TERM` to the gateway
  (same user, no privilege needed); the gateway shuts down gracefully
  and systemd `Restart=always` brings it back with the new binary
  within `RestartSec` (5s). Brief downtime on each deploy is accepted
  (this is a development server).
- **Config reloads:** SIGHUP via `reload-gateway.sh` — never needed
  sudo.
- **Logs:** the `leeforest` user is a member of the `systemd-journal`
  group, so `journalctl -u leeforest` works without sudo.
- **Ports 80/443:** bound via `CAP_NET_BIND_SERVICE` granted by
  systemd at start time — not a root task.

`/etc/sudoers.d/leeforest` was therefore deleted entirely.

**What still requires root (rare, provisioning-level):**

- `systemctl start leeforest` after a hard failure or reboot with the
  service stopped
- Service file changes (`/etc/systemd/system/leeforest.service`), then
  `daemon-reload`
- OS/package upgrades, firewall changes

**Break-glass:** hosting provider console (Spark Hosting). If a second
admin user with password-gated sudo is preferred later, add it then.

**Edge case:** if the gateway is already down when a push happens, the
hook replaces the binary but nothing restarts it — `kill` finds no PID.
Requires root/console to `systemctl start`. Acceptable on a dev server.

## Logging

All gateway and child app output goes to journald via systemd:

    # View recent gateway logs
    journalctl -u leeforest -n 20 --no-pager

    # Follow logs in real-time
    journalctl -u leeforest -f

    # Check which child apps are running
    journalctl -u leeforest -n 20 --no-pager | grep "Started app"

Child app stdout/stderr is piped through the gateway process and appears in the same journald stream. Log messages include:

- `HTTP listening on :80` / `HTTPS listening on :443` — server startup
- `Started app: <binary> (PID <pid>)` — child app spawned
- `App <binary> stopped during shutdown` — graceful shutdown
- `<binary> exited with error: <err>` — child crash
- `<binary> exited cleanly` — child exited without error
- `Restarting <binary> in <backoff>...` — crash recovery
- `Received SIGHUP, reloading config...` — config reload triggered
- `Config reloaded. Active sites:` followed by site list — reload success
- `Config reload failed: <err>` — reload error
- `Stopping app supervisor for <binary>` — app context cancelled

## Troubleshooting Playbook

### Gateway won't start

    systemctl status leeforest
    journalctl -u leeforest -n 30 --no-pager

Common causes:
- Config validation failure (missing required fields)
- Binary not executable or wrong architecture
- Port 80/443 already in use
- systemd ProtectSystem blocking PID file write (check ReadWritePaths)

### SIGHUP reload fails

    journalctl -u leeforest -n 10 --no-pager

Look for `Config reload failed:` message. Common causes:
- `config.json` has invalid JSON
- Required fields missing (domain, static_root, cert_cache)
- Site hostname empty: `sites[N]: hostname is required`
- Site port invalid: `sites[N] (hostname): upstream_port must be between 1 and 65535`
- Duplicate site hostname: `sites[N] (hostname): duplicate hostname`
- API route path empty: `api_routes[N]: path is required`
- API route port invalid: `api_routes[N] (path): upstream_port must be between 1 and 65535`
- Duplicate API path: `api_routes[N] (path): duplicate path`
- File not readable by leeforest user

### Child app not starting

Check if binary exists and is executable:

    ls -la /opt/leeforest/apps/<appname>/<appname>

Check if port is already in use:

    ss -tlnp | grep <PORT>

Check gateway logs for spawn errors.

### TLS certificate not provisioning

Verify DNS A record points to 66.29.133.233. Autocert provisions on first HTTPS request. Check that hostname is in config sites. Look for TLS errors in logs.

### Git push deploy fails

The post-receive hook runs `go build` on the VPS. Ensure Go is installed on the VPS. Check hook output for build errors. Remember: `config.json` is in `.gitignore` so it won't be overwritten by checkout.

### Listener died (HTTP or HTTPS error)

If a listener fails mid-run (port stolen by another process, unexpected
bind error), the gateway logs `Fatal: HTTP server error: ...` (or
HTTPS) and exits non-zero. systemd `Restart=always` brings it back up
within `RestartSec` (5s). Check:

    journalctl -u leeforest -n 50 --no-pager | grep "Fatal"
    ss -tlnp | grep -E ':80|:443'

### X-Forwarded-For chain

The gateway relies on Go's stdlib `httputil.ReverseProxy`, which appends
the immediate client IP to any incoming `X-Forwarded-For` chain and
sanitizes other forwarded headers. Child apps should trust the LAST
entry in the chain (the gateway's view of the client), not the whole
header. Do not re-append manually.

### Child app crashes repeatedly

Gateway uses exponential backoff (1s → 2s → 4s → ... max 30s). Check app-specific errors in journald output. The app's stderr is piped through the gateway and visible in `journalctl -u leeforest`.

## Backup and Recovery

Automated backups are in place (December 2026, Task 4):

**VPS side** — user crontab (no sudo), daily at 04:00 UTC:

    0 4 * * * /opt/leeforest/scripts/backup-snapshot.sh >> $HOME/backups/backup.log 2>&1

`backup-snapshot.sh` (repo copy at `deploy/backup-snapshot.sh`) stages and
tarballs, atomically:

- `config.json` (+ any stray config backups)
- `/etc/systemd/system/leeforest.service` (world-readable; captures drift)
- `/opt/leeforest/certs/` (Autocert cache)
- all of `/opt/git/*.git` — bare repos WITH hooks and `info/exclude`

Snapshots land in `~/backups/leeforest-backup-YYYYMMDD-HHMMSS.tar.gz`
(~370 KB each); ones older than 7 days are pruned. Output appends to
`~/backups/backup.log`.

**Dev machine side** — weekly pull of the newest snapshot:

    scripts/pull-backups.sh

Copies the newest VPS snapshot to `~/code/leeforest/backups/` (90-day
local retention). Run it by hand, or via a local cron/systemd user
timer on the dev machine.

**Deliberately NOT backed up:** VPS-only www/ sites (kept elsewhere),
binaries, the static tree, caches — all reproducible from repo +
config + certs.

### What to back up

- `/opt/leeforest/config.json` — not in git, unique to VPS
- `/opt/git/` — all bare repos with hooks
- `/etc/systemd/system/leeforest.service` — may differ from repo copy
- `/opt/leeforest/certs/` — Autocert cache (can be re-provisioned, but saves time)

### Recovery procedure

1. Re-run `deployment.sh` to recreate user and directories
2. Restore bare repos and hooks to `/opt/git/` (from the latest backup
   snapshot: `git/` holds the full bare repos with hooks and info/exclude)
3. Restore `config.json` to `/opt/leeforest/` (from snapshot `config/`)
4. Restore service file to `/etc/systemd/system/` (from snapshot `systemd/`;
   root/console needed for this step)
5. Restore `certs/` from the snapshot to skip ACME re-provisioning
6. Push main to the gateway repo to trigger build and deploy: `git push vps main`
7. If restoring config without redeploying, reload config: `/opt/leeforest/scripts/reload-gateway.sh`

Snapshots are self-describing: `tar -tzf leeforest-backup-*.tar.gz`
lists `config/`, `systemd/`, `certs/`, and `git/` at the top level.
**Note:** on the dev machine, `scripts/pull-backups.sh` retrieves the
newest snapshot into `~/code/leeforest/backups/`.

## Verification Procedures

### After gateway deployment

    # Service is running
    systemctl status leeforest

    # No errors in recent logs
    journalctl -u leeforest -n 20 --no-pager

    # HTTPS responds
    curl -I https://leeforest.dev

    # HTTP redirects to HTTPS
    curl -I http://leeforest.dev

### After config reload

    # Reload succeeded
    journalctl -u leeforest -n 5 --no-pager

    # Each site responds
    curl -I https://<subdomain>.leeforest.dev

    # Child apps are running
    journalctl -u leeforest -n 10 --no-pager | grep "Started app"

### After child app deployment

    # App is listening locally
    curl http://127.0.0.1:<PORT>

    # App is reachable through gateway
    curl https://<subdomain>.leeforest.dev

## Future Improvements

- **Binary change detection** — restart apps whose binary file changed during reconcile
- **Gateway health endpoint** — separate from child app health checks
- **Admin API** — list apps, check status, trigger reloads programmatically
- **Per-handler deadline clearing** — for WebSocket apps instead of global timeout relaxation
- **Automated backups** — no strategy currently in place
