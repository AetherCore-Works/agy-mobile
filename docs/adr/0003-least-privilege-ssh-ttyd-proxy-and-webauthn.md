# ADR-0003: Least-Privilege SSH, `agy-ttyd` Reverse Proxy, and Pure-Go WebAuthn

- **Status:** Accepted
- **Date:** 2026-12-03 (retroactive baseline)
- **Deciders:** AGY Mobile Gateway maintainers
- **Related PRs / Issues:** `5a4a040` (`v1.0.0`), `docs/ARCHITECTURE.md`

## Context and Problem Statement

Exposing a remote workstation gateway over LAN and Cloudflare Tunnel requires strong user authentication, strict privilege separation on compute nodes, and a safe path for occasional `sudo` administration from mobile without exposing raw SSH ports or storing privileged keys inside the gateway container.

## Decision

1. **Pure-Go Auth (`backend-go/internal/auth/`):** Authenticate clients using `GATEWAY_AUTH_TOKEN`, salted SHA-256 PINs, HMAC-SHA256 `HttpOnly` cookies (`agy_session`), and pure-Go WebAuthn (CBOR + ES256/P-256).
2. **Least-Privilege SSH (`BatchMode=yes`):** The gateway connects to compute nodes strictly as the non-privileged service user (`ai`) using Ed25519 keys.
3. **HITL Terminal via `agy-ttyd` Proxy (`/terminal/ws`):** Administrative (`sudo`) tasks are performed strictly Human-in-the-Loop through the `agy-ttyd` sidecar (`:7681`, `-b /terminal`), proxied by Go via `httputil.ReverseProxy`.
4. **Safe RPi Deployments (`scripts/deploy-rpi.sh`):** Deployments must preserve `ssh/`, `data/`, and `.env` on the Raspberry Pi (`--exclude='ssh' --exclude='data' --exclude='.env'`) so `rsync --delete` never wipes production SSH keys.

## Options Considered

- **Granting passwordless `sudo` to the gateway runner:** Rejected due to unacceptable blast radius if an AI prompt or token is compromised.
- **Exposing `ttyd` directly on a separate public port:** Rejected to keep auth and TLS termination unified behind the Go gateway.

## Consequences

- **Positive:** Strong defense-in-depth; mobile WebAuthn login; zero direct `sudo` exposure to automated jobs.
- **Negative / Trade-offs:** Requires maintaining the `agy-ttyd` sidecar and preserving `ssh/` exclusions in all deployment scripts.

## References

- `AGENTS.md`, `scripts/deploy-rpi.sh`
- `backend-go/internal/auth/`, `backend-go/internal/runner/`
