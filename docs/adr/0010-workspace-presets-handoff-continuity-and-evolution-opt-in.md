# ADR-0010: Workspace Presets, Cross-Device Continuity, Morning Briefing, and Modular Evolution Opt-In

- **Status:** Accepted
- **Date:** 2026-12-05
- **Deciders:** Marcos Ryan (`Phoenix7290`)
- **Related PRs / Issues:** `AGYGATEWAY-47`..`AGYGATEWAY-49` (Phase 4 `v1.4.0`)

## Context and Problem Statement

1. Switching between multiple repositories and hosts from mobile required re-selecting the host profile, `cwd`, `additionalDirectories`, model, mode, and sandbox flags on every session.
2. Continuing a desktop AGY session from mobile and getting a concise daily status digest required manual browsing.
3. With `ai-memory` (Phase 3) serving as the primary durable knowledge store, keeping `ENABLE_EVOLUTION=true` by default risked overlapping memory/rule loops on new installs.

## Decision

1. **Workspace Profiles (`AGYGATEWAY-47`):**
   - Persist `workspace_profiles` in `gateway.db` (`host_id`, `cwd`, `additional_dirs_json`, `default_model`, `default_effort`, `default_mode`, `sandbox`, `toolhub_manuals_json`, `is_active`) with `/api/workspaces` CRUD + `/activate`.
   - Add `WorkspaceModal.svelte` (lazy-loaded) and expose a compact host `<select>` in `TerminalModal.svelte` when multiple hosts exist.
2. **Cross-Device Continuity & Morning Briefing (`AGYGATEWAY-48`):**
   - `GET /api/handoff/pending` aggregates recent sessions from the active host alongside `ai-memory` status and pinned fallback notes for 1-tap resume on mobile.
   - `POST /api/briefing/morning` generates a deterministic digest (host health, AGY quota, unread alerts, pending Tool Hub approvals, recent sessions) with optional Notifier dispatch and `0 8 * * *` cron scheduling.
3. **Evolution Opt-In (`AGYGATEWAY-49`):**
   - Set `ENABLE_EVOLUTION=false` by default in `config.go` and `.env.example`, keeping the evolution module strictly opt-in alongside `ai-memory`.

## Consequences

- **Positive:** 1-tap project+host switching, fast mobile continuation of desktop sessions, scheduled morning digests, and cleaner separation between `ai-memory` and telemetry-driven evolution.
- **Negative / Trade-offs:** Operators who rely on the autonomous `0 3 * * *` evolution loop must explicitly set `ENABLE_EVOLUTION=true`.

## References

- `backend-go/internal/db/workspaces.go`
- `backend-go/cmd/agy-gateway/workspaces.go`
- `frontend/src/components/WorkspaceModal.svelte`
- `frontend/src/components/TerminalModal.svelte`
