# Session Handoff

> Single source of truth for continuing the Leeforest Gateway project in a new conversation. Updated after every completed task. Supersedes all previous handoff files, which have been retired and deleted as of this version.

## Versioning Convention

- A plain `VERSION` file at repo root tracks the current development version (currently **1.0.1**)
- Increment development bumps after each completed task: 1.0.1 → 1.0.2 → 1.0.3...
- Occasionally tag stable releases via git tags: 1.0.0, 1.1.0, 1.2.0...
- Bump strategy: patch increment for maintenance tasks, minor bump when adding notable features

## Project Overview

The Leeforest Gateway is a custom Go gateway server on a Debian 12 VPS handling TLS termination, reverse proxying, and child app supervision for the leeforest.dev domain. Project was originally documented via a full handoff document (now retired and deleted), then used a task-driven maintenance plan executed through Tasks 1-3. A README update followed. Dev environment is now native Ubuntu (previously WSL), so line-ending issues from CRLF should no longer affect VPS builds.

## Completed Work History

### Task 1: Fix systemd ReadWritePaths Discrepancy ✅
- Repo and VPS `deploy/leeforest.service` updated to `ReadWritePaths=/opt/leeforest`
- sysconsole references removed from all docs; testapp orphaned binary cleaned up
- Verified: PID file writable, reload works, gateway and child apps running clean
- Key learning: the post-receive hook only checks out work tree + rebuilds binary — service file changes require manual SCP + `systemctl daemon-reload`

### Task 2: Remove Unused strip_prefix from Site Struct ✅
- `StripPrefix bool` removed from `Site` struct in config.go; `APIRoute` untouched
- `config.json.example` updated; deployed via git push; subdomain routing verified unchanged
- Key rationale: `APIRoute` already covers path-based routing with prefix stripping; adding path-stripping to `Site` would need a new `path` field with unclear semantics

### Task 3: Add Config Validation on Reload ✅
- `validate()` in config.go extended: sites/api_routes checked for empty hostnames, port range 1–65535, duplicate hostnames, empty API paths, duplicate API paths
- Deployed, verified with bad configs rejected and existing config still passing; routing unchanged
- Docs synced (gateway-structure, gateway-operations, child-app)

### README Update ✅
- Fixed Go version requirement to "Go 1.26 or newer", removed "zero external dependencies" claim, removed strip_prefix from Site config, added validation section, added docs/ references, switched child app step 5 to reload-gateway.sh (SIGHUP), added WebSocket and documentation sections, added config-validation security bullets
- Committed

### Recent Structural Changes (post-handoff-state, pre-session-start)
- Docs relocated to `docs/`: gateway-structure.md, gateway-operations.md, gateway-quickref.md, child-app.md, local-build.md, handoff-full.md (since deleted)
- `GATEWAY-QUICKREF.md` renamed to `docs/gateway-quickref.md` (lowercase)
- README's Documentation table references remain valid (relative paths unchanged)

### Housekeeping (this session)
- `VERSION` file created (1.0.1)
- `session-handoff.md` created as the single handoff file
- Retired and deleted: `handoff-state.md`, `task-1-handoff.md`, `task-2-handoff.md`, `task-3-handoff.md`, `docs/handoff-full.md`
- `.gitignore` fix: removed `*-handoff.md` and `handoff-state.md` rules so `session-handoff.md` can be committed
- **Committed locally as `a86d480` — NOT yet pushed.** Hold push/deploy until ready for further development & testing.

## Current Documentation Layout

| File | Role |
|---|---|
| README.md | Project overview, setup, deployment — updated post-Task 3 |
| VERSION | Development version tracker |
| session-handoff.md | THIS FILE — conversation continuity |
| docs/gateway-structure.md | Architecture reference |
| docs/gateway-operations.md | Operations manual |
| docs/gateway-quickref.md | One-page cheat sheet |
| docs/child-app.md | Child app management guide |
| docs/local-build.md | Local build/test/deploy guide |

## Remaining Tasks

### Task 4: Automated Backups
- config.json, bare repos with hooks, patched service file exist only on VPS
- No backup strategy currently in place; VPS failure would lose live config and VPS-only modifications
- Need to decide: what to back up, where to store, how to trigger (cron/systemd timer), retention

### Task 5: Static File Server Caching (performance)
- `handle()` in router.go instantiates `http.FileServer(http.Dir(staticRoot))` per unmatched request
- Should cache the file server instance and refresh on config reload
- Low risk, but touches the hot path
- (Original issue list item 6; renumbered to Task 5)

### Task 6: deployment.sh Prerequisites
- Script assumes Go, git, and SSH keys already configured
- Could add prerequisite checks or companion setup script
- Lower priority
- (Original issue list item 7; renumbered to Task 6)

## Key Reference Information

### VPS Access
- Host: server1.leeforest.dev (66.29.133.233), SSH alias `ssh leeforestvps`, user leeforest, Debian 12, key-based auth only

### Development Environment
- Native Ubuntu (as of this session)
- Project path: ~/code/leeforest

### Gateway Architecture Summary
- Go binary at /opt/leeforest/leeforest, supervised by systemd (leeforest.service)
- TLS via Autocert (Let's Encrypt) with dynamic host policy
- Reverse proxy router: subdomain (vhost) mapping + API path routing, static fallback
- Child app supervision with exponential backoff (1s → 30s max)
- SIGINT/SIGTERM graceful shutdown; SIGHUP hot reload
- Git push-to-deploy via bare repo post-receive hooks (build + restart)

### Config Schema (post-Task 3, verified against config.go)

    domain         string  (required)
    static_root    string  (required)
    cert_cache     string  (required)
    listen_https   string  (default :443)
    listen_http    string  (default :80)
    redirect_http  bool
    sites[]        hostname (required), upstream_port (1-65535), binary_path (optional, empty = proxy-only)
    api_routes[]   path (required), upstream_port (1-65535), strip_prefix (bool)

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
- Gateway deploys: `git push origin main` → post-receive (build + restart)
- Child app config changes: SIGHUP reload (`sudo /opt/leeforest/scripts/reload-gateway.sh`; repo copy at `deploy/reload-gateway.sh`)
- Child app binary deploys: restart that app's process (managed by gateway supervisor)
- Service file changes: manual SCP + `daemon-reload`
- Dev version bumps after each task completion (VERSION file)
- Release tags occasionally when stable (git tag + push)
- session-handoff.md is the single handoff file going forward, and IS tracked in git

## Suggested Next Steps
1. Push pending commit `a86d480` when ready (hold until further development/testing)
2. Plan Task 4 (automated backups) with the questions above
3. Task 5 (static file server caching)
4. Task 6 (deployment.sh prerequisites)
