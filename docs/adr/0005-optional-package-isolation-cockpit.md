# ADR-0005: Optional Package Isolation (`packages/cockpit`)

- **Status:** Accepted
- **Date:** 2026-12-03 (retroactive baseline)
- **Deciders:** AGY Mobile Gateway maintainers
- **Related PRs / Issues:** `packages/cockpit/README.md`

## Context and Problem Statement

Optional companion modules (such as the personal Cockpit) should be usable inside the mobile gateway without polluting the core open-source codebase, adding mandatory dependencies, or breaking builds when the optional package is absent.

## Decision

1. **Separate Go Module & Proxy Boundary:** Keep `packages/cockpit` as an isolated module/package and expose it through `/api/cockpit/*` proxy routes in the gateway when enabled.
2. **Optional Frontend Discovery:** Load optional UI modules in Svelte via `import.meta.glob` so the core PWA compiles cleanly whether `packages/cockpit` is present or omitted.

## Options Considered

- **Direct imports from `packages/cockpit` into `backend-go/internal/`:** Rejected because it tightly couples optional personal tooling to the core open-source build.

## Consequences

- **Positive:** Clean core boundary; optional features can evolve or be omitted without breaking CI or open-source contributors.
- **Negative / Trade-offs:** Requires maintaining a small proxy/discovery boundary between core and optional packages.

## References

- `packages/cockpit/README.md`
- `backend-go/cmd/agy-gateway/`
