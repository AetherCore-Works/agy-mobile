# ADR-0001: Zero-CGO Go, SQLite WAL/FTS5, and Embedded Svelte 5 PWA

- **Status:** Accepted
- **Date:** 2026-12-03 (retroactive baseline from `v1.0.0`)
- **Deciders:** AGY Mobile Gateway maintainers
- **Related PRs / Issues:** `5a4a040` (`v1.0.0`), `2b7bf37`

## Context and Problem Statement

AGY Mobile Gateway runs 24/7 on a Raspberry Pi 5 edge host (`network_mode: host`, port `8088`) while serving a mobile-first PWA and persisting jobs, messages, and settings. Requiring CGO toolchains, an external database server, or a Node.js runtime inside the Pi container increases image size, build time, and operational fragility.

## Decision

1. **Zero-CGO Go + `modernc.org/sqlite` (`backend-go/internal/db/`):** Use pure Go with `modernc.org/sqlite` in `WAL` mode and `FTS5` full-text search so cross-compilation and Alpine/multi-stage Docker builds require zero C toolchains.
2. **Embedded Svelte 5 PWA (`//go:embed` in `backend-go/internal/web/`):** Build the Svelte 5 + Vite + Tailwind v4 frontend into `backend-go/internal/web/static/dist/` and commit the compiled bundle so the Go binary serves the entire PWA without Node.js at runtime or on the Raspberry Pi.

## Options Considered

- **CGO `go-sqlite3` + separate Nginx/Node container:** Rejected due to CGO cross-compile complexity and extra container/runtime overhead on the Pi.
- **External PostgreSQL:** Rejected to keep the edge control plane self-contained in a single `gateway.db` file.

## Consequences

- **Positive:** Single-binary / single-container deployment on ARM64 and x86_64; fast startup; full-text search and crash-safe persistence without external DB services.
- **Negative / Trade-offs:** Contributors modifying `frontend/src/` must run `cd frontend && npm run build` and commit `backend-go/internal/web/static/dist/` alongside source edits.

## References

- `docs/ARCHITECTURE.md`
- `CONTRIBUTING.md`
- `backend-go/internal/db/db.go`, `backend-go/internal/web/`
