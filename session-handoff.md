# Session Handoff

> Single source of truth for continuing the Leeforest Gateway project in a new conversation. Updated after every completed task. Supersedes all previous handoff files, which have been retired and deleted as of this version.

## Versioning Convention

- A plain `VERSION` file at repo root tracks the current development version (currently **1.0.2**)
- Increment development bumps after each completed task: 1.0.2 → 1.0.3 → 1.0.4...
- Occasionally tag stable releases via git tags: 1.0.0, 1.1.0, 1.2.0...
- Bump strategy: patch increment for maintenance tasks, minor bump when adding notable features

## Project Overview

The Leeforest Gateway is a custom Go gateway server on a Debian 12 VPS handling TLS termination, reverse proxying, and child app supervision for the leeforest.dev domain. Project was originally documented via a full handoff document (then task-driven maintenance Tasks 1–3, README update), followed by a full code+deployment audit and remediation (December 2026 session). Dev environment is native Ubuntu; the repo is fully LF-normalized, so CRLF issues are resolved.

## Branch / Remote Model (decided December 2026)

- **`dev`** = development branch. All work happens here. `git push vps dev` backs it up on the VPS; the post-receive hook only deploys `main`, so dev pushes never deploy.
- **`main`** = stable. At milestones: merge `dev` → `main`, `git push vps main` (deploys), `git push origin main` (GitHub mirror update).
- Remotes: `origin` = git@github.com:lee8oi/leeforest.git (stable mirror, both directions); `vps` = ssh://leeforestvps/opt/git/leeforest.git (bare repo, push-to-deploy).
- The old dual-push-URL `origin` was retired.

## Completed Work History

### Tasks 1–3 + README (previous sessions) ✅
- Task 1: systemd ReadWritePaths fixed to /opt/leeforest; key learning: service file changes need manual SCP + daemon-reload
- Task 2: unused `strip_prefix` removed from `Site` struct (`APIRoute` keeps its own)
- Task 3: config validation on load+reload (required fields, empty/unique hostnames+paths, port range 1–65535)
- README update; docs moved to docs/; VERSION + session-handoff.md created (commit a86d480)

### Full Code & Deployment Audit + Remediation (this session) ✅

**Audit findings fixed in code (commit edb9b76):**
- Listener errors now watched in the signal loop via `select`; gateway exits non-zero on listener death so systemd Restart=always recovers it (previously errors were silently buffered forever)
- Child apps now get SIGTERM first (`Cmd.Cancel` + 5s `WaitDelay`) instead of instant SIGKILL
- Static file server cached and refreshed on reload (was instantiated per-request); fixes the `staticRoot` data race AND completes old Task 5
- API route prefixes match at component boundaries: `/api/app` no longer matches `/api/apple`
- Initial app spawn deduplicated by binary path (duplicate binary_path across sites no longer double-spawns)
- PID writes/reads and `cfg.Sites` reads in reconcile now under mutex
- **Removed manual X-Forwarded-For Director**: Go 1.26's ReverseProxy already appends the client IP and sanitizes forwarded headers; our manual append produced `client, client` chains. Plain `NewSingleHostReverseProxy` now.
- Skipped router entries (parse errors) are logged, not silent
- **Added tests** (first in repo): table-driven config validation tests + router dispatch tests (proxying, strip/no-strip, boundary matching, static fallback, reload refreshes cached file server, XFF chain, hostname-suffix attack). `make test` runs them.

**Repo hygiene (commits 2673713, c04fcf4, aa47d5a):**
- Full CRLF→LF renormalization; `.gitattributes` now has explicit `eol=lf` for go/sh/Makefile/service/json/md/VERSION
- Makefile pruned: scp/rsync deploy targets REMOVED (competed with git push-to-deploy, drifted); added `make test`
- deployment.sh fixed: referenced nonexistent root-level `leeforest.service` (was broken); now uses `deploy/leeforest.service`, idempotent, prerequisite checks (git/go/curl) — this completes old Task 6
- All docs synced to new reality: dev/main branch model, new hook, XFF behavior, boundary matching, restart-required keys (`listen_https`, `listen_http`, `cert_cache`, `redirect_http` need restart, not SIGHUP), stale `strip_prefix` in site template removed, WSL references removed
- systemd unit hardened (repo copy): UMask=0077, RestrictAddressFamilies, LockPersonality, MemoryDenyWriteExecute, PrivateDevices, Protect*, SystemCallFilter=@system-service — **NOT yet deployed to VPS; needs SCP + daemon-reload + verification that Go runtime survives the filter**

**Decisions made this session:**
- (a) GitHub = stable mirror only; develop on `dev`, push to VPS; merge to `main` at stable milestones, then push main to both remotes
- (b) Stale worktree files may be cleaned via exclusion-list `git clean` (planned post-receive hook update)
- (c) Fully user-space runtime: remove ALL sudo for leeforest; deploys = kill -TERM + systemd Restart=always; logs via systemd-journal group; root = console-only for provisioning. Brief deploy downtime accepted (dev server). No SIGUSR2 self-upgrade needed.

**Known state:**
- All work committed on `dev` (5 commits ahead of main). NOT pushed anywhere yet.
- VPS still running pre-audit binary (since Oct 31); VPS config.json / certs / PID unaffected by any of this.
- VPS still has OLD sudoers (broad catch-all + duplicated scoped rules) and the OLD hook (uses sudo systemctl restart). Teardown sequence in R1 below.

## Remaining Work (in suggested order)

### R1/reroot: Remove ALL sudo from leeforest (user-space runtime redesign)

**Decision (this session):** runtime is fully user-space; brief deploy downtime is acceptable (dev server, no meaningful traffic). No SIGUSR2/self-upgrade needed.

The insight: the hook doesn't need to restart the service — only to make the gateway *exit*. Same user → `kill -TERM` is plain IPC. systemd `Restart=always` does the actual restart.

**VPS teardown order (interactive, console as break-glass):**
1. `sudo usermod -aG systemd-journal leeforest` — FIRST, so log reading survives
2. `sudo rm /etc/sudoers.d/leeforest` — all NOPASSWD rules obsolete
3. `sudo deluser leeforest sudo` — drops the catch-all (verify source first: `id`, `sudo grep -n leeforest /etc/sudoers /etc/sudoers.d/*`)
4. Update the post-receive hook's final line from `sudo /usr/bin/systemctl restart leeforest` to `kill -TERM "$(cat "$TARGET/leeforest.pid")"`

**Post-teardown validation (new SSH session):**
- `journalctl -u leeforest -n 50 --no-pager` works (group membership took effect)
- `sudo -n -l` shows nothing
- End-to-end deploy test: trivial push to main → hook builds, kill -TERM, gateway exits (children get SIGTERM + 5s grace), systemd revives it in ~5s → `curl -sI https://leeforest.dev` OK, status child respawned
- `reload-gateway.sh` still works (never needed sudo)

**Known accepted limitation:** if the gateway is already DOWN when a push happens, the hook replaces the binary but nothing restarts it — needs console `systemctl start`. Documented in gateway-operations.md.

All repo files are already updated to match this design (commit pending below).

### R5: Post-receive hook update (deploy to VPS when merging to main)
- The hook content in docs now includes: flock serialization, exclusion-list `git clean`, kill -TERM restart. Install the new hook on the VPS manually when deploying.

### R6-deploy: Service file deploy + VPS cleanup (with first main merge)
- SCP hardened `deploy/leeforest.service` to VPS, `daemon-reload`, restart, verify gateway + child apps still work under SystemCallFilter (watch for Go runtime/ptrace issues; loosen filter if needed)
- Remove VPS strays: `config.json.bak`, `config.json.backup-20260821-*` (root-owned), after capturing them in backups
- Consider aligning leeforest user shell (/bin/bash vs /bin/false; bash needed for interactive SSH admin, so probably keep bash and accept it)

### Task 4: Automated Backups (still open)
- config.json, bare repos with hooks, patched service file exist only on VPS
- No backup strategy currently in place; VPS failure would lose live config and VPS-only modifications
- Need to decide: what to back up, where to store, how to trigger (cron/systemd timer), retention
- The stray config backups on the VPS confirm the need

### Future (parked)
- Per-child-app users to isolate apps from the gateway identity (needs a privileged broker at spawn time; revisit only if the app portfolio grows)

## Key Reference Information

### VPS Access
- Host: server1.leeforest.dev (66.29.133.233), SSH alias `ssh leeforestvps`, user leeforest, Debian 12, key-based auth only
- VPS layout: /opt/leeforest (worktree + live files), /opt/git (bare repos), /etc/systemd/system/leeforest.service
- Go 1.26.6 on VPS at /usr/local/go

### Development Environment
- Native Ubuntu
- Project path: ~/code/leeforest
- Branch: `dev`; remotes: origin (GitHub mirror), vps (bare repo)

### Gateway Architecture Summary
- Go binary at /opt/leeforest/leeforest, supervised by systemd (leeforest.service)
- TLS via Autocert (Let's Encrypt) with dynamic host policy
- Reverse proxy router: subdomain (vhost) mapping + API path routing (component-boundary prefix match), static fallback (cached FileServer, refreshed on reload)
- Child app supervision with exponential backoff (1s → 30s max); SIGTERM-first stop with 5s grace
- SIGINT/SIGTERM graceful shutdown; SIGHUP hot reload; listener death → Fatal exit → systemd restart
- X-Forwarded-For handled by stdlib ReverseProxy (do NOT manually append)
- Git push-to-deploy via bare repo post-receive hooks (build → kill -TERM → systemd revive; main only; no sudo anywhere)
- Runtime is fully user-space: no sudo rules exist for the leeforest user; logs via systemd-journal group; root = console-only for provisioning

### Config Schema (verified against config.go this session)

    domain         string  (required)
    static_root    string  (required)
    cert_cache     string  (required; restart-only)
    listen_https   string  (default :443; restart-only)
    listen_http    string  (default :80; restart-only)
    redirect_http  bool    (restart-only)
    sites[]        hostname (required), upstream_port (1-65535), binary_path (optional, empty = proxy-only)
    api_routes[]   path (required), upstream_port (1-65535), strip_prefix (bool)

"restart-only" keys are read at startup; SIGHUP does not re-bind listeners or recreate the autocert manager.
Validation checks: required fields, empty/unique hostnames, port range, empty/unique paths.

### Port Allocations
- 8081: status (active)
- 8082: available
- 8084: skip (was testapp)
- 8085+: available

### Conventions
- No triple backticks inside markdown documents — use 4-space indents for code blocks
- Handoff commands assume user is on the VPS; no ssh wrappers
- config.json gitignored — must NOT be committed
- config.json is the ONLY file allowed to contain real domain/port/binary values; config.json.example holds sanitized examples
- Gateway deploys: `git push vps main` → post-receive (build → kill -TERM → systemd revive); dev pushes never deploy
- GitHub (`origin`) receives main only, at stable milestones
- Child app config changes: SIGHUP reload (`/opt/leeforest/scripts/reload-gateway.sh`; repo copy at `deploy/reload-gateway.sh`) — no sudo
- Child app binary deploys: restart that app's process (managed by gateway supervisor)
- Service file changes: manual SCP + `daemon-reload` (console/root)
- Dev version bumps after each task completion (VERSION file)
- Tests required before push: `make test`
- session-handoff.md is the single handoff file and IS tracked in git

## Suggested Next Steps
1. R1/reroot: sudoers teardown on VPS per the sequence above (interactive; keep one session open; console as break-glass)
2. Merge dev → main, push `git push vps main` (deploys audited gateway via the NEW kill -TERM mechanism — this validates both at once) — watch journalctl for clean start, then verify https://leeforest.dev and https://status.leeforest.dev
3. Deploy hardened service file (R6-deploy) + post-receive hook update (R5) on the VPS
4. Push `git push origin main` to refresh the GitHub mirror
5. Plan Task 4 (automated backups)
