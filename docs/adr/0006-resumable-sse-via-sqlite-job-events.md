# ADR-0006: Resumable SSE Streaming via SQLite `job_events`

- **Status:** Accepted
- **Date:** 2026-12-03 (retroactive baseline)
- **Deciders:** AGY Mobile Gateway maintainers
- **Related PRs / Issues:** `5a4a040` (`v1.0.0`), `docs/ARCHITECTURE.md`

## Context and Problem Statement

Mobile browsers aggressively suspend background tabs and drop WebSocket/SSE connections when the user switches apps or locks the screen. Purely in-memory SSE streams lose intermediate tokens, tool outputs, and completion events on reconnect.

## Decision

1. **Durable Event Log (`jobs` + `job_events` in `internal/db/`):** Persist every job status change and streamed output chunk into SQLite (`WAL` mode) with monotonic event IDs.
2. **Cursor-Based Resume (`?after=` / `Last-Event-ID`):** On SSE reconnect, replay missed events from `job_events` starting after the client's last seen cursor before tailing live events.

## Options Considered

- **Ephemeral in-memory ring buffers:** Rejected because gateway restarts or longer mobile backgrounding would lose job history.

## Consequences

- **Positive:** Zero lost output across mobile app switches, page reloads, or brief network drops.
- **Negative / Trade-offs:** Requires periodic retention cleanup (`RETENTION_DAYS`) so `job_events` does not grow unboundedly.

## References

- `backend-go/internal/db/`, `backend-go/internal/jobs/`
- `docs/ARCHITECTURE.md`
