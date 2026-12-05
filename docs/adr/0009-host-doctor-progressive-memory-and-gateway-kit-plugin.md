# ADR-0009: Host Doctor, 3-Layer Progressive Memory (`ai-memory` + SQLite FTS5), and `agy-gateway-kit` Plugin

- **Status:** Accepted
- **Date:** 2026-12-04
- **Deciders:** Marcos Ryan (`Phoenix7290`)
- **Related PRs / Issues:** `AGYGATEWAY-43`..`AGYGATEWAY-46` (Phase 3 `v1.3`)

## Context and Problem Statement

Connecting a fresh workstation (Linux, macOS, or Windows) to the Gateway previously required manual setup of MCP servers (`ai-memory`, `/mcp`), Outbox rules, and hooks. Reimplementing `ai-memory` inside Go would violate the zero-CGO static binary design and create permanent divergence from the dedicated memory engine, yet standalone or Ollama-only setups still need lightweight persistence.

## Decision

Adopt a **3-layer progressive memory & onboarding architecture**:
1. **Layer 1 — Host Doctor (`/api/doctor`) + Guided Onboarding + Sanitized Agent Plugin (`plugins/agy-gateway-kit/`):**
   - `GET /api/doctor` inspects `agy --version`, `agy mcp list`, `agy plugin list`, `ai-memory` reachability, Ollama, and Whisper on the active host.
   - `POST /api/doctor/action` runs 1-click `agy mcp add` or `agy plugin install` actions.
   - `plugins/agy-gateway-kit/` packages strictly sanitized, reusable rules (`Outbox`, secret hygiene, HITL), hooks (`PreToolUse` `.env`/key guard), MCP config, and skills — validated via `agy plugin validate --strict` and CI leak checks.
2. **Layer 2 — Opt-In Sidecar (`compose.yaml` `profiles: ["memory"]`):**
   - Optional `ai-memory` service activated via `docker compose --profile memory up -d` or `--with-memory` / `-WithMemory` installer flags.
3. **Layer 3 — Zero-Setup SQLite FTS5 Fallback (`backend-go/internal/memory/`):**
   - `memory_notes` + `memory_notes_fts` tables in `gateway.db`, exposed via `/api/memory/notes` and optional `memory_search` / `memory_save` tools on `/mcp`.
   - **Non-overlap rule:** When `Host Doctor` detects an active external/sidecar `ai-memory`, the Gateway automatically defers its fallback memory on AGY ACP prompts and `/mcp` tools (while keeping it available for local Ollama conversations).

## Options Considered

- **Option A (Chosen):** 3-layer progressive model (Host Doctor + sanitized plugin + opt-in sidecar + SQLite FTS5 fallback with non-overlap deferral).
- **Option B:** Embed a custom full graph-memory engine inside Go. Rejected due to complexity, CGO/dependency pressure, and divergence from `ai-memory`.

## Consequences

- **Positive:** New machines reach full productivity in 1 click; standalone/Ollama users get zero-setup FTS5 memory; zero overlap when `ai-memory` is present; public plugin stays 100% free of personal LAN IPs or tokens.
- **Negative / Trade-offs:** Remote 1-click plugin installation requires network/GitHub access or a local path accessible to the target host.

## References

- `backend-go/internal/doctor/doctor.go`
- `backend-go/internal/memory/memory.go`
- `plugins/agy-gateway-kit/`
- `compose.yaml` (`profiles: ["memory"]`)
- `frontend/src/components/DoctorModal.svelte`
