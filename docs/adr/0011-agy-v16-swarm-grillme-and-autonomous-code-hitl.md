# ADR-0011: AGY v1.6.4 Swarm, Grill-Me, Dynamic ACP Commands & Autonomous Code Audit

- **Status:** Accepted
- **Date:** 2026-12-25
- **Deciders:** Maintainers (`ryanslx`)
- **Related PRs / Issues:** `v1.5.0` release (direct on `main`)

## Context and Problem Statement

Upgrading compute nodes to Google Antigravity CLI `v1.6.4` exposed native ACP capabilities (`available_commands_update`, `promptCapabilities.audio`, `_meta.antigravity.{tier,autoReview,turnUsage}`), multi-agent `/swarm` workspaces persisted on disk under `<brainDir>/<convID>/.system_generated/swarm/`, and interactive `/grill-me` interviews (`elicitation/create` with `(Recommended)` hints, open-text prompts, and `cancel` vs `decline`). At the same time, selecting `autonomous` mode in the gateway still blocked on code-edit HITL prompts because `mapPermModeToACP("autonomous")` called `session/set_mode("auto")` after launching `--dangerously-skip-permissions` and `handleACPServerRequest` ignored `permMode`.

## Decision

1. **Dynamic ACP v1.6.4 Discovery (`GET /api/acp/commands`):** Parse `available_commands_update` during live turns and via a cached ephemeral control session (`5m` TTL, invalidated on host switch) that always merges the core AGY v1.6.4 slash commands (`/swarm`, `/grill-me`, `/plan`, `/goal`, `/boost`, `/teamwork`, `/learn`, `/schedule`, `/browser`, `/btw`, `/compact`, `/usage`) with host-installed skills.
2. **Native Read-Only Swarm Reader (`GET /api/conversations/{conv_id}/swarm`):** Read `<brainDir>/<convID>/.system_generated/swarm/{swarm,members,plan}.json` and bounded tail `board.jsonl` (`2 MiB` cap) directly via `LocalRunner` and `SSHRunner` (supporting `?after_seq=N` incremental polling) and display them in the lazy-loaded mobile `SwarmModal.svelte` (Overview / Members / Live Board). Avoid sending `session/close` prematurely when swarm tools run during a turn.
3. **`/grill-me` First-Class Elicitation:** Distinguish `accept`, `decline` (skip), and `cancel` (end interview); flag `(Recommended)` options with a clean SVG-only badge; and support open-ended `type: "string"` questions. Allow command chaining such as `/plan /grill-me <task>` to pass directly to `agy acp` without local `/plan` interception.
4. **Autonomous Code Auto-Approval with Fail-Closed Guards & Post-Action Audit:** Stop overriding `--dangerously-skip-permissions` with `session/set_mode("auto")` when `permMode == "autonomous"`. In `handleACPServerRequest`, deterministically auto-approve non-shell code/file modification tools (`edit_file`, `write_file`, `apply_edits`, `mcp_agy-fast_fast_apply_edits`, or structured `diffs`) only when every target path passes `isSensitiveOrProtectedPath` and command previews pass `isPrivilegedOrDestructiveCommand`. Sensitive paths (`.env` except `.example`/`.sample`/`.template`, `.ssh`, keys/certs, `/etc/sudoers*`, `/etc/systemd/`, OAuth/credentials) and privileged/destructive commands (`sudo`, `rm -rf`, `dd`, `mkfs`, `git push --force`/`-f`, `uci`, `systemctl`) remain strictly fail-closed HITL. Every auto-approved edit emits a non-blocking `auto_approved` SSE event, records `autonomous_code_approved` telemetry, and renders a collapsible post-action diff summary inside the chat bubble.

## Options Considered

- **Option A (Chosen):** Keep official `agy acp` / CLI untouched, add a read-only swarm state reader and deterministic fail-closed code auto-approver with post-action audit. Preserves zero-CGO simplicity and full Antigravity ToS compliance.
- **Option B:** Auto-approve every `session/request_permission` unconditionally in `autonomous` mode. Rejected because it removes guardrails around secrets, `sudo`, and destructive shell operations.
- **Option C:** Build a custom swarm orchestrator in Go. Rejected because it duplicates AGY's native `/swarm` board/worker lifecycle and diverges from upstream CLI semantics.

## Consequences

- **Positive:** Mobile parity with AGY `v1.6.4` (`/swarm`, `/grill-me`, dynamic host skills, context usage pill, audio blocks), uninterrupted coding in `autonomous` mode with full post-action diff visibility, and preserved fail-closed protection on secrets/privileged operations.
- **Negative / Trade-offs:** `GET /api/acp/commands` performs one brief ephemeral `session/new` + `session/close` handshake per cache refresh when no turn has already populated the cache; `SwarmModal` polls every 2.5s while open with live follow enabled.

## References

- `backend-go/internal/runner/files_telemetry.go` (`GetSwarmState`, `parseSwarmState`)
- `backend-go/internal/jobs/acp.go` (`ListAGYACPCommands`, `classifyAutonomousCodeApproval`, `parseElicitationQuestions`)
- `frontend/src/components/SwarmModal.svelte`
- `frontend/src/components/InteractiveQuestionCard.svelte`
- `frontend/src/components/ChatPane.svelte`
