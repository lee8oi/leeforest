# Session Handoff

> Single source of truth for continuing the Leeforest Gateway project in a new conversation. Updated after every completed task. Supersedes all previous handoff files, which have been retired and deleted as of this version.

## Versioning Convention

- A plain `VERSION` file at repo root tracks the current development version (currently **1.0.3**)
- Increment development bumps after each completed task: 1.0.3 → 1.0.4 → 1.0.5...
- Occasionally tag stable releases via git tags: 1.0.0, 1.1.0, 1.2.0...
- Bump strategy: patch increment for maintenance tasks, minor bump when adding notable features
- Optional: consider tagging 1.1.0 next session — the audit + zero-sudo redesign is a minor-worthy stable point

## Project Overview

The Leeforest Gateway is a custom Go gateway server on a Debian 12 VPS handling TLS termination, reverse proxying, and child app supervision for the leeforest.dev domain. Project was originally documented via a full handoff document (then task-driven maintenance Tasks 1–3, README update), followed by a full code+deployment audit and remediation plus the zero-sudo runtime redesign, both DEPLOYED (December 2026 sessions). Dev environment is native Ubuntu; the repo is fully LF-normalized, so CRLF issues are resolved.

## Session Close-Out (2026-12-11) — READ THIS FIRST

Everything below is historical record. Quick orientation for the new session:

**Live production state (verified at session close):**
- Gateway v1.0.3 (audited code) running as PID-family under systemd, deployed via the zero-sudo kill -TERM pipeline
- One child app: status (port 8081), both domains HTTP/2 200, HTTP→HTTPS redirect working
- No sudo for leeforest anywhere; journalctl readable via systemd-journal group; console (Spark Hosting) is the only root path
- Remotes: `origin` = GitHub mirror, `vps` = bare repo (push-to-deploy, main only). Both main and dev are pushed to both remotes and in sync at c531164.

**How to bootstrap the new session:** read this file top to bottom. The "Remaining Work" section is the task list; "Conventions" is the rulebook.

**Do immediately in the new session (sanity checks):**
- `git status` (should be clean on dev), `git log --oneline -3` (expect c531164 on top)
- `ssh leeforestvps 'systemctl status leeforest --no-pager | head -5'` (gateway active)
- Confirm the pre-session workflow still holds: dev work → `make test` → commit on dev → merge to main at milestones → `git push vps main` (deploy) + `git push origin main` (mirror)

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

### Full Code & Deployment Audit + Remediation + Zero-Sudo Redesign (December 2026 sessions) ✅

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

**Known state (final at session close, 2026-12-11):**
- R1/reroot EXECUTED AND VERIFIED on the VPS: sudoers.d deleted, leeforest lines commented out in /etc/sudoers, `deluser leeforest sudo`, `usermod -aG systemd-journal`, post-receive hook updated to kill -TERM. All five validations passed (`sudo -n -l` fails; journalctl works; gateway healthy; reload script OK).
- Audited gateway v1.0.3 DEPLOYED via the new zero-sudo hook (00:01 UTC 2026-12-11): graceful shutdown → systemd revival in ~6s → single status child → both domains 200, HTTP→HTTPS redirect working. Fast-forward merge dev→main, no conflicts.
- Handoff updates committed and merged to main (c531164); BOTH main and dev pushed to BOTH remotes (GitHub mirror + VPS bare repo). Everything in sync; local repo clean on dev.
- Session-close infra note: local ~/.ssh/config gained ServerAliveInterval 30 / ServerAliveCountMax 6 for leeforestvps (fixes NAT idle drops); tmux installed on VPS for survivable sessions (backup of ssh config at ~/.ssh/config.bak-keepalive).
- Learning: group changes (usermod/deluser) only apply at NEW login sessions; a resumed tmux shell keeps old credentials. Always kill pre-change tmux servers before validating.
- VPS strays still to clean (low priority): stale `/opt/leeforest/scripts/reload-gateway.sh` (pre-fix copy, echoes a sudo hint), `config.json.bak`, root-owned `config.json.backup-20260821-*`.

## Remaining Work (in suggested order)

### R1/reroot: Remove ALL sudo from leeforest — ✅ DONE (verified 2026-12-11)

**Decision:** runtime is fully user-space; brief deploy downtime is acceptable (dev server, no meaningful traffic). No SIGUSR2/self-upgrade needed.

The insight: the hook doesn't need to restart the service — only to make the gateway *exit*. Same user → `kill -TERM` is plain IPC. systemd `Restart=always` does the actual restart.

**Executed:** journal group added → sudoers.d deleted → leeforest lines commented in /etc/sudoers (two lines, 48-49) → `deluser leeforest sudo` → hook updated to kill -TERM. All five validations passed; first deploy through new hook succeeded.

**Note for future sessions:** the executed teardown differed from the original plan in one detail — the scoped NOPASSWD rules also lived as lines 48-49 in /etc/sudoers itself (which is why `sudo -l` showed them twice). They were commented out via visudo rather than deleted; can be purged cosmetically later.

**Known accepted limitation:** if the gateway is already DOWN when a push happens, the hook replaces the binary but nothing restarts it — needs console `systemctl start`. Documented in gateway-operations.md.

### R5: Post-receive hook update — ✅ DONE (verified 2026-12-11)
- kill -TERM restart line, flock serialization, and stale-file cleanup all INSTALLED and verified on the VPS.
- Full hook now tracked in the repo at `deploy/post-receive.hook`; live copy at `/opt/git/leeforest.git/hooks/post-receive` (old hook backed up alongside as `post-receive.bak-pre-flock`).
- Design change vs. the original plan: the exclusion-list `git clean -e` approach was ABANDONED after a dry run on the VPS showed it would delete `.ssh/`, `.cache/`, home dotfiles, and the VPS-only sites under `www/` (relixa, scaffold, spacemonopoly) — the worktree root is the leeforest user's `$HOME`, and `-e` flags don't protect future dotfiles. Instead the hook runs plain `git clean -fd` and the protection list lives in `/opt/git/leeforest.git/info/exclude` (git clean never removes ignored files). Anchored patterns (`/.*`, `/config.json*`, …) protect root-level live files without ignoring anything deeper. Dry-run verified: zero deletions.
- The new hook also guards the restart step: warns (instead of failing) when the PID file is missing or the kill fails, pointing at console `systemctl start`.
- Stale `/opt/leeforest/scripts/reload-gateway.sh` synced from the repo copy (`deploy/reload-gateway.sh`) — no more sudo hint. (VPS-side stray resolved; repo copy was already correct.)
- Docs updated: `docs/gateway-operations.md` documents the new hook, the info/exclude protection list, and the rationale.

### R6-deploy: Service file deploy + VPS cleanup (console/root needed — do at console or via provider)
- NOTE: since sudo removal, service file changes need the hosting console. Plan the session in advance: SCP the file to the VPS first (user-space), then use console root to move it into place, daemon-reload, restart.
- Deploy hardened `deploy/leeforest.service` (already on main, in the VPS worktree via checkout), `daemon-reload`, restart, verify gateway + child apps still work under SystemCallFilter (watch for Go runtime/ptrace issues; loosen filter if needed)
- Remove remaining VPS strays: `config.json.bak`, root-owned `config.json.backup-20260821-*` (note: both are now PROTECTED from deploy clean via info/exclude `/config.json*`, so they persist until manually removed with console root)
- Consider aligning leeforest user shell (/bin/bash vs /bin/false; bash needed for interactive SSH admin, so probably keep bash and accept it)
- Old hook backups on the VPS (`post-receive.bak-pre-flock`, `post-receive.bak-pre-sighup` in hooks/ dirs) — harmless, covered by backups; can delete whenever at console or leave

### Task 4: Automated Backups — ✅ DONE (verified 2026-12-11)
- VPS side: `backup-snapshot.sh` (repo copy `deploy/backup-snapshot.sh`) installed at `/opt/leeforest/scripts/`, runs daily 04:00 UTC via leeforest user crontab (no sudo). Stages config.json (+ strays), service file, certs, and all bare repos WITH hooks and info/exclude into timestamped tarballs at `~/backups/`, 7-day retention, log at `~/backups/backup.log`. Verified live: valid JSON config, service file identical to live, all hooks present; ~372 KB per snapshot.
- Dev side: `scripts/pull-backups.sh` pulls the newest snapshot to `~/code/leeforest/backups/` (90-day local retention). Verified end-to-end (snapshot → pull → extract → validate). Run weekly by hand or wire into a local timer if desired.
- Deliberately excluded: VPS-only www/ sites (kept elsewhere), binaries, static tree, caches (all reproducible from repo + config + certs).
- Side discoveries while verifying snapshot contents:
    - Stray 71 MB `go1.23.4.linux-amd64.tar.gz` sitting in `/opt/git/leeforest.git/` root since Dec 2024 (zero git refs; Go 1.26.6 installed separately) — DELETED. Snapshot size dropped from 71 MB to 372 KB.
    - `status.git` post-receive hook still contained `sudo systemctl restart` (dead in the zero-sudo world — would fail silently on next status app deploy). REPLACED with guarded SIGHUP version (repo copy `deploy/status-post-receive.hook`), backup at `post-receive.bak-pre-sighup`. Verified by simulating a push: checkout → build → SIGHUP → "Config reloaded. Active sites:" → status subdomain 200.
    - `relixa.git` has no hooks at all — fine (deployed differently); noted for completeness.
- Remaining related polish: none blocking; consider a systemd user timer on the dev machine for the weekly pull if hand-running gets tedious.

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
1. ~~R1/reroot~~ ✅ done & verified (2026-12-11)
2. ~~Merge dev → main, deploy audited gateway~~ ✅ done — new zero-sudo deploy pipeline proven end-to-end
3. ~~GitHub mirror refresh~~ ✅ done (main pushed to origin; dev backed up on VPS bare repo)
4. ~~R5: full post-receive hook~~ ✅ done & verified (2026-12-11) — flock + clean via info/exclude protection list; reload script synced
5. ~~Task 4: automated backups~~ ✅ done & verified (2026-12-11) — daily VPS snapshots + dev-machine pull; also fixed status hook sudo leftover
6. R6-deploy: hardened service file via console (SystemCallFilter verification), VPS strays cleanup
