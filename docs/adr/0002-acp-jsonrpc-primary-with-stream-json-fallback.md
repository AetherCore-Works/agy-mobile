# ADR-0002: Primary `agy acp` JSON-RPC with `stream-json` Fallback

- **Status:** Accepted
- **Date:** 2026-12-04 (retroactive baseline)
- **Deciders:** AGY Mobile Gateway maintainers
- **Related PRs / Issues:** `a327cc0`, `bd196dc`, `b991fe9`, `a64d390` (#AGYGATEWAY-29, #AGYGATEWAY-33..37)

## Context and Problem Statement

One-shot CLI invocations (`agy -p`) cannot support interactive agent turns (questions, approvals, live mode switching) cleanly, yet relying exclusively on `agy acp` without a fallback risks downtime when CLI versions or flags change on remote compute nodes. Additionally, quota exhaustion (`429 RESOURCE_EXHAUSTED`) and prompt-injection boundaries must be handled explicitly.

## Decision

1. **Primary Bidirectional ACP (`backend-go/internal/jobs/`):** Run `agy acp` over SSH stdio using JSON-RPC, supporting interactive `InteractiveQuestionCard` / `RespondRequest` flows and permission modes (`readonly`, `copilot`, `auto`, `autonomous`).
2. **Resilient Fallback (`agy -p --output-format stream-json`):** Keep `agy -p` stream-json execution as an automatic fallback when ACP is unavailable or unsupported on a node, while detecting `429 RESOURCE_EXHAUSTED` cleanly.

## Options Considered

- **One-shot `agy -p` only:** Rejected because it blocks interactive HITL confirmations and rich bidirectional session control.
- **ACP only without fallback:** Rejected to avoid breaking older or heterogeneous compute nodes during upgrades.

## Consequences

- **Positive:** Rich interactive mobile UX with resumable SSE and graceful degradation across CLI versions.
- **Negative / Trade-offs:** `internal/jobs/` must maintain and test both ACP JSON-RPC framing and `stream-json` parsing.

## References

- `backend-go/internal/jobs/`
- `docs/ARCHITECTURE.md`
