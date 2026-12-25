# AGY Mobile Gateway Documentation Index

> Zero-telemetry Homelab Edge Gateway & Mobile PWA for Google Antigravity (`agy acp` / CLI) and Local LLMs (Ollama), built with pure Go (zero CGO) and embedded Svelte 5.

## Core Guides

- [AGENTS.md](../AGENTS.md): Always-on agent instructions, stack map, UI/security invariants, and build checklist.
- [README.md](../README.md): Project positioning, quickstart, features, and deployment overview.
- [CONTRIBUTING.md](../CONTRIBUTING.md): Branching workflow, Go/Svelte standards, and PR checklist.
- [PULL_REQUEST_TEMPLATE.md](../.github/PULL_REQUEST_TEMPLATE.md): PR template capturing circumstances, changes, trade-offs, and verification.
- [ARCHITECTURE.md](ARCHITECTURE.md): System topology Mermaid diagram, Go backend package map, and data flows (`v1.5.0`).
- [INSTALL.md](INSTALL.md): Host, Docker, Raspberry Pi, and Cloudflare Tunnel installation guide.
- [TOOLHUB.md](TOOLHUB.md): Central Tool Hub (UTCP / OpenAPI / `/mcp`) setup, templates, and security model.
- [BACKLOG.md](BACKLOG.md): Active backlog items and issue tracking.
- [ROADMAP-V2-CORE-PLATFORM.md](ROADMAP-V2-CORE-PLATFORM.md): Core platform roadmap (`v1.1`–`v1.4`).
- [WINDOWS-AGY-ONBOARDING.md](WINDOWS-AGY-ONBOARDING.md): Windows workstation compute-node onboarding notes.
- [packages/cockpit/README.md](../packages/cockpit/README.md): Shared cockpit package documentation.
- [.gemini/rules/ui-icons.md](../.gemini/rules/ui-icons.md): Strict SVG icon / zero-Unicode-emoji UI rule.
- [.env.example](../.env.example): Environment configuration template for gateway, standalone, and bot bridges.

## Architecture Decision Records (ADRs)

- [0000-template.md](adr/0000-template.md): Lean MADR template for recording architectural decisions and trade-offs.
- [0001-zero-cgo-go-sqlite-and-embedded-svelte5-pwa.md](adr/0001-zero-cgo-go-sqlite-and-embedded-svelte5-pwa.md): Why the gateway uses pure Go + `modernc.org/sqlite` (WAL/FTS5) and `//go:embed` Svelte 5 PWA assets.
- [0002-acp-jsonrpc-primary-with-stream-json-fallback.md](adr/0002-acp-jsonrpc-primary-with-stream-json-fallback.md): Why `internal/jobs` uses bidirectional `agy acp` JSON-RPC over SSH stdio with `agy -p --output-format stream-json` fallback.
- [0003-least-privilege-ssh-ttyd-proxy-and-webauthn.md](adr/0003-least-privilege-ssh-ttyd-proxy-and-webauthn.md): Least-privilege `ai` SSH execution, `agy-ttyd` `/terminal/ws` reverse proxy for HITL `sudo`, pure-Go WebAuthn, and safe RPi SSH key preservation.
- [0004-multi-host-and-dual-boot-auto-detection.md](adr/0004-multi-host-and-dual-boot-auto-detection.md): Dynamic `host_profiles` switching and Linux/Windows dual-boot auto-detection in `SSHRunner`.
- [0005-optional-package-isolation-cockpit.md](adr/0005-optional-package-isolation-cockpit.md): Core vs. `packages/cockpit` isolation via separate Go module, `/api/cockpit/*` proxy, and optional Svelte `import.meta.glob`.
- [0006-resumable-sse-via-sqlite-job-events.md](adr/0006-resumable-sse-via-sqlite-job-events.md): Durable `jobs` + `job_events` SQLite WAL persistence with `?after=` / `Last-Event-ID` cursor resume.
- [0007-cross-os-supervisor-console-and-launch-modes.md](adr/0007-cross-os-supervisor-console-and-launch-modes.md): Windows TUI supervisor (`--daemon` / `AGY_HEADLESS=1`) vs. Linux/macOS foreground server (`--console`).
- [0008-centralized-tool-hub-utcp-mcp-and-hitl-timeout.md](adr/0008-centralized-tool-hub-utcp-mcp-and-hitl-timeout.md): Centralized Tool Hub (`UTCP / OpenAPI -> /mcp` Streamable HTTP), SSRF/vault/HITL guardrails, Ollama tool-calling, and 30s fail-closed HITL timeout.
- [0009-host-doctor-progressive-memory-and-gateway-kit-plugin.md](adr/0009-host-doctor-progressive-memory-and-gateway-kit-plugin.md): Host Doctor (`/api/doctor`), 3-layer progressive memory (`ai-memory` sidecar + SQLite FTS5 fallback with non-overlap rule), and sanitized `agy-gateway-kit` plugin.
- [0010-workspace-presets-handoff-continuity-and-evolution-opt-in.md](adr/0010-workspace-presets-handoff-continuity-and-evolution-opt-in.md): Workspace profiles (`workspace_profiles`), cross-device continuity & Morning Briefing, Terminal host switcher, and `ENABLE_EVOLUTION=false` opt-in.
- [0011-agy-v16-swarm-grillme-and-autonomous-code-hitl.md](adr/0011-agy-v16-swarm-grillme-and-autonomous-code-hitl.md): AGY `v1.6.4` `/swarm` board reader & modal, `/grill-me` elicitation upgrades, dynamic ACP commands, and autonomous code auto-approval with fail-closed guards and post-action audit.
