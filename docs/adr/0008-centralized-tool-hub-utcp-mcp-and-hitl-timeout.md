# ADR-0008: Centralized Tool Hub (UTCP / OpenAPI -> MCP) and Configurable Fail-Closed HITL Timeout

- **Status:** Accepted
- **Date:** 2026-12-04
- **Deciders:** Marcos Ryan (`Phoenix7290`)
- **Related PRs / Issues:** `AGYGATEWAY-38`..`AGYGATEWAY-42` (Phase 2 `v1.2`)

## Context and Problem Statement

1. **Tool proliferation & duplication:** Declarative UTCP HTTP manuals lived only inside `aegys-bot`, leaving the mobile PWA, local Ollama models, and external MCP clients (`agy`, Claude, Cursor) without unified access, centralized secret management, or SSRF/HITL guardrails.
2. **Unbounded HITL waits on mobile:** `session/request_permission` in `internal/jobs/acp.go` blocked indefinitely on `select` when the user was away from the phone, stalling jobs until manual cancellation or SSH drop.

## Decision

1. **Centralize the Tool Hub in `backend-go/internal/toolhub/` (Zero-CGO):**
   - Store declarative UTCP manuals (compatible with `aegys-bot/internal/utcp/`), an encrypted write-only AES-256-GCM secret vault (`GATEWAY_MASTER_KEY`), an MCP server registry, and an audit log in the Gateway's SQLite WAL database (`gateway.db`).
   - Support pure-Go OpenAPI 3.x / Swagger 2.0 JSON import and 6 sanitized starter templates (`home-assistant`, `plane`, `github`, `disbox`, `n8n`, `beszel`).
   - Expose **one** auth-protected MCP Streamable HTTP (`2025-03-26`) endpoint at `POST /mcp` using 2-stage progressive discovery via 3 compact meta-tools (`hub_search`, `hub_describe`, `hub_call`) to minimize context token usage, and reuse those same 3 meta-tools in `runOllamaJob` (with automatic fallback for models without tool-calling support).
   - Enforce SSRF protection (`SSRFValidator` + `DialContext` IP re-check + explicit `TOOLHUB_LAN_ALLOWLIST`), secret redaction (`<REDACTED>`), and mandatory HITL confirmation for mutating HTTP methods (`POST`, `PUT`, `PATCH`, `DELETE`).
   - Keep `aegys-bot` standalone-capable via optional `UTCP_HUB_URL` federation (`internal/utcp/hub_client.go`).
2. **Add configurable fail-closed HITL timeout (`HITL_APPROVAL_TIMEOUT_SEC`, default `30`s):**
   - Emit `timeout_sec` and `expires_at` on `approval_needed`, render a live countdown bar in `ChatPane.svelte`, and fail closed (`reject_once` or `cancelled`, never auto-approving) on expiry, emitting `approval_resolved` with `timed_out: true`.

## Options Considered

- **Option A (Chosen):** Centralize UTCP/OpenAPI -> MCP (`POST /mcp`) in the Go Gateway with 3 progressive-discovery meta-tools and optional `UTCP_HUB_URL` federation for `aegys-bot`. Keeps one source of truth for guardrails, secrets, and audit logs across PWA, Ollama, `agy`, and bots.
- **Option B:** Expose every individual REST endpoint as a separate top-level MCP tool and keep UTCP isolated in `aegys-bot`. Rejected due to prompt/context bloat on large APIs and duplicated auth/SSRF logic.

## Consequences

- **Positive:** One catalog serves PWA (`ToolHubModal.svelte`), Ollama local models, MCP clients (`/mcp`), and `aegys-bot` (`UTCP_HUB_URL`); mutating calls and ACP permissions never hang forever when unattended; zero CGO dependencies added.
- **Negative / Trade-offs:** Internal LAN services must be explicitly listed in `TOOLHUB_LAN_ALLOWLIST` (default-deny SSRF); persistent vault secrets require `GATEWAY_MASTER_KEY` (otherwise `${ENV_VAR}` placeholders remain usable).

## References

- `backend-go/internal/toolhub/` (`types.go`, `secrets.go`, `guardrails.go`, `openapi.go`, `templates.go`, `store.go`, `hub.go`, `mcp_server.go`)
- `backend-go/cmd/agy-gateway/toolhub.go`
- `backend-go/internal/jobs/acp.go` (`resolveHITLTimeoutSec`, `selectFailClosedOptionID`)
- `frontend/src/components/ToolHubModal.svelte`
