# ADR-0004: Multi-Host Profiles and Dual-Boot Auto-Detection

- **Status:** Accepted
- **Date:** 2026-12-03 (retroactive baseline)
- **Deciders:** AGY Mobile Gateway maintainers
- **Related PRs / Issues:** `5a4a040` (`v1.0.0`), `docs/ARCHITECTURE.md`

## Context and Problem Statement

Workstations in the homelab may boot into Linux or Windows at different times, and users need to switch between compute nodes (e.g., primary desktop vs. secondary laptop) from the mobile PWA without editing `.env` or restarting the gateway container.

## Decision

1. **Dynamic Host Switching (`host_profiles` + `/api/hosts/{id}/activate`):** Persist compute-node profiles in SQLite (`internal/db/`) and allow live switching via `Runner.SetActiveHost`.
2. **Dual-Boot Auto-Detection (`SSHRunner` in `backend-go/internal/runner/`):** When a host supports dual-boot (`hasDualBoot` / `resolveTarget`), probe SSH to detect whether Linux or Windows is currently booted and route commands/paths accordingly.

## Options Considered

- **Static `.env` host configuration only:** Rejected because switching between workstation OSes or nodes would require SSHing into the Pi to edit `.env` and restart Docker.

## Consequences

- **Positive:** Seamless mobile switching across heterogeneous compute nodes and dual-boot OSes.
- **Negative / Trade-offs:** `SSHRunner` must maintain OS-specific path/command resolution and handle transient probe timeouts gracefully.

## References

- `backend-go/internal/runner/`, `backend-go/internal/db/`
- `docs/ARCHITECTURE.md`
