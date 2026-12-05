# ADR-0007: Cross-OS Supervisor Console and Launch Modes

- **Status:** Accepted
- **Date:** 2026-12-03 (retroactive baseline)
- **Deciders:** AGY Mobile Gateway maintainers
- **Related PRs / Issues:** `backend-go/cmd/agy-gateway/console.go`, `docs/INSTALL.md`

## Context and Problem Statement

Developers and self-hosters run `agy-gateway` both as a headless 24/7 Docker/systemd service on Linux and as an interactive workstation bridge on Windows. On Windows, stray child processes (`agy`, `ttyd`) can outlive a closed terminal unless grouped, and interactive users benefit from a local TUI controller.

## Decision

1. **Cross-OS Launch Modes (`shouldRunConsoleController` in `console.go`):**
   - **Windows:** Running the binary directly opens the interactive TUI supervisor console unless `--daemon` or `AGY_HEADLESS=1` is set; child processes are managed cleanly (Job Objects on Windows).
   - **Linux / macOS:** Runs as a foreground HTTP/daemon server by default, with `--console` available to opt into the interactive supervisor TUI.

## Options Considered

- **Headless-only on all OSes:** Rejected because Windows workstation users need an easy local status/start/stop UI without writing service files.

## Consequences

- **Positive:** Ergonomic local UX on Windows while keeping Linux/Docker deployments predictable and script-friendly.
- **Negative / Trade-offs:** Windows automation scripts must explicitly pass `--daemon` or `AGY_HEADLESS=1` to avoid launching the interactive TUI.

## References

- `backend-go/cmd/agy-gateway/console.go`
- `docs/INSTALL.md`
