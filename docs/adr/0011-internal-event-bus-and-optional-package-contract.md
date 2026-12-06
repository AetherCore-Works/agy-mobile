# ADR-0011: Internal Event Bus and Standardized Optional Package Contract

- **Status:** Accepted
- **Date:** 2026-12-06
- **Deciders:** AGY Mobile Gateway maintainers
- **Related PRs / Issues:** `AGYGATEWAY-11`, `ADR-0005`

## Context and Problem Statement

As optional integrations grew (Web Push, `ntfy`, Aegys Bot outbound alerts, Cockpit, and upcoming modules like DevHub), notification delivery and optional package wiring risked creeping directly into core execution loops such as `backend-go/internal/jobs/manager.go` (which previously contained hardcoded `sendNtfy` HTTP calls) and hard-coded Svelte glob imports for individual packages.

We needed a lightweight in-process Event Bus in the Go Core and a uniform contract for optional packages under `packages/*` so new modules can subscribe to Core lifecycle events and expose lazy-loaded UI panels without modifying `jobs/manager.go` or coupling Core builds to optional modules.

## Decision

1. **Lightweight Core Event Bus (`backend-go/internal/events`):**
   - Introduce a concurrency-safe in-process `*events.Bus` with asynchronous, panic-isolated fan-out and graceful shutdown draining (`Wait()`).
   - Standardize Core typed subscription methods and publishers:
     - `OnJobCompleted` (`job.completed`)
     - `OnJobFailed` (`job.failed`)
     - `OnOutboxFileCreated` (`outbox.file_created`)
     - `OnHostStatusChanged` (`host.status_changed`)
     - `OnInteractionNeeded` (`job.interaction_needed`, replacing direct `sendNtfy` calls inside `internal/jobs/acp.go`)
   - Remove hardcoded `sendNtfy` HTTP logic from `backend-go/internal/jobs/manager.go`; `jobs.Manager` and `watchdogState` act solely as publishers.

2. **Subscriber-Only Delivery Channels & Optional Modules:**
   - **Web Push**, **Aegys Bot**, **`ntfy`**, and Core alert history attach as independent subscribers via `Notifier.RegisterEventBusSubscribers(bus)` (`backend-go/internal/automation/subscribers.go`).
   - **DevHub** (and future sidecar modules) subscribe strictly via `modules.EventSubscriber` (`backend-go/internal/modules/subscriber.go`) attached through `modules.Registry` only when enabled, buffering recent events and optionally forwarding JSON envelopes to `<MODULE_URL>/api/events`.

3. **Standardized Optional Package Contract (`backend-go/internal/modules` & `frontend/src/lib/optionalPackages.ts`):**
   - **Directory layout:** `packages/<modulo>/` (with optional UI panel at `packages/<modulo>/ui/*Panel.svelte`).
   - **Opt-in flag:** `ENABLE_<MODULO>=false` by default (validated and exposed via `modules.Registry` and `GET /api/features` under `optional_modules`).
   - **Lazy UI loading:** `frontend/src/lib/optionalPackages.ts` discovers panels via `import.meta.glob('../../../packages/*/ui/*Panel.svelte')` so Vite automatically code-splits present packages and builds cleanly when optional packages are omitted. `optionalCockpit.ts` delegates directly to this loader.

## Options Considered

- **Direct callbacks on `jobs.Manager` (`OnJobFinish`, `OnOutbox`, etc.):** Rejected because every new consumer (DevHub, Aegys Bot, telemetry, webhooks) would require editing `jobs/manager.go` and `main.go` wiring, re-introducing tight coupling.
- **External message broker (Redis / NATS):** Rejected because it violates the zero-dependency single-binary edge footprint (Raspberry Pi / standalone desktop).

## Consequences

- **Positive:**
  - `jobs/manager.go` has zero imports or awareness of `ntfy`, Web Push, Aegys Bot, or DevHub.
  - Panic isolation in `events.Bus` prevents faulty optional subscribers from crashing the Core gateway.
  - Adding a new optional package follows one predictable contract across backend (`packages/<modulo>/`, `ENABLE_<MODULO>=false`, `modules.Registry`) and frontend (`import.meta.glob`).
- **Negative / Trade-offs:**
  - In-process events are ephemeral (non-durable across process restarts); durable state remains in SQLite (`jobs`, `job_events`, `alert_events`).
  - Asynchronous dispatch requires calling `eventBus.Wait()` in tests and during graceful shutdown.

## References

- `backend-go/internal/events/bus.go`
- `backend-go/internal/modules/registry.go`
- `backend-go/internal/modules/subscriber.go`
- `backend-go/internal/automation/subscribers.go`
- `frontend/src/lib/optionalPackages.ts`
- `docs/adr/0005-optional-package-isolation-cockpit.md`
