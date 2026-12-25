# AGENTS.md — AGY Mobile Gateway

Project-level instructions for AI coding agents and automated contributors working in this repository.

## 1. Tech Stack & Architecture
- **Backend (`backend-go/`):** Zero-CGO Go (`cmd/agy-gateway`, `internal/{auth,automation,botbridge,config,db,evolution,jobs,runner,web,wol}`) + SQLite WAL/FTS5 (`modernc.org/sqlite`). Runs inside Docker (`agy-gateway` multi-stage build) on a Raspberry Pi (`network_mode: host`, port `8088`) or standalone on Linux/macOS/Windows, communicating with remote compute nodes via SSH/SCP (`BatchMode=yes`) when in `gateway` mode.
- **Terminal (`agy-ttyd`):** `ttyd` running on port `7681` with `-b /terminal`. The Go backend proxies `/terminal/ws` via `httputil.ReverseProxy` so the frontend's native `xterm.js` works across both LAN and Cloudflare Tunnel.
- **Frontend (`frontend/`):** Svelte 5 (runes `$state`, `$derived`, `$props`, `$effect`) + Vite + TypeScript + Tailwind CSS v4 + `@xterm/xterm`. Compiled output goes directly to `backend-go/internal/web/static/dist/` for `//go:embed`.
- **Ecosystem (`packages/cockpit/`, `docs/`):** Shared cockpit package, documentation index (`docs/INDEX.md`), and Architecture Decision Records (`docs/adr/`).

## 2. Strict UI & Design Rules
- **Zero Unicode Emojis in UI:** Never place Unicode emojis in Svelte components, HTML, status labels, or error messages. Use `src/components/Icon.svelte` with `src/lib/icons.ts` (`24x24`, `stroke-width="1.85"`, `stroke="currentColor"`).
- **Mobile-First Viewport:** Keep `max-width: 100vw; overflow-x: hidden;` and test narrow mobile widths (~375px). Always preserve `window.visualViewport` sizing in `TerminalModal.svelte`.

## 3. Security & Privacy Boundaries
- **Never commit secrets:** Do not commit `.env`, `ssh/id_*` private keys, API tokens, or `data/*.db` SQLite files.
- **Safe Raspberry Pi Deployment (`scripts/deploy-rpi.sh`):** When deploying to `rpi:/opt/stacks/agy-gateway/`, ALWAYS use `./scripts/deploy-rpi.sh` (or explicitly pass `--exclude='ssh' --exclude='data' --exclude='.env'` to `rsync`). Running `rsync --delete` without `--exclude='ssh'` wipes the container's production SSH keypair on the Raspberry Pi.
- **Never self-deploy in foreground over SSH:** Never run `ssh rpi "docker compose up -d --build agy-gateway"` directly from an agent session running through AGY Mobile Gateway. Stopping the old `agy-gateway` container cuts the active SSH/ACP pipe and SIGHUPs `docker compose` mid-recreate, leaving `agy-gateway` stuck in `Created`. `./scripts/deploy-rpi.sh` splits zero-downtime image build (Phase A, with local ARM64 cross-compile + `:previous` tagging) from detached swap on the RPi via `systemd-run --user` (`scripts/rpi-swap.sh`, Phase B) with `flock`, healthcheck verification, and automatic rollback. Use `--detach` when deploying from Mobile Gateway and inspect results with `./scripts/deploy-rpi.sh --status`.
- **Least Privilege:** The gateway executes non-privileged commands as the service user (`ai`). Administrative (`sudo`) tasks are strictly Human-in-the-Loop via the interactive `agy-ttyd` terminal.
- **Do not bypass permission modes:** Always respect the user-selected `permission_mode` (`readonly`, `copilot`, `auto`, `autonomous`).

## 4. Build & Verification Checklist
Before committing any change:
1. **Frontend build:** `cd frontend && npm run build` (verify `backend-go/internal/web/static/dist/` updates cleanly with zero TypeScript/Svelte errors).
2. **Backend tests:** `cd backend-go && go test -v -race ./...`
3. **Emoji check:** Ensure no Unicode emojis were introduced in `frontend/src/`.
4. **Live smoke test:** Verify `GET /`, `/api/health`, `/api/status`, `/api/models`, `/api/features`, and `/api/settings` on the running gateway.

## 5. Documentation & PR Workflow
- Read `docs/INDEX.md` first before opening multiple documentation files.
- Record non-trivial architectural choices, protocol changes, or invariants as an ADR in `docs/adr/` using `docs/adr/0000-template.md`, and register new files in `docs/INDEX.md`.
- Use English **Conventional Commits** (`feat(scope): ...`, `fix(scope): ...`, `docs: ...`); add a short body explaining *why* / circumstances when non-obvious.
- Fill all sections of `.github/PULL_REQUEST_TEMPLATE.md`, especially **Context & Circumstances** and **Trade-offs & Decisions**.
- **Audit Cadence:** Every **10 PRs** (or before each minor release), generate a NotebookLM audit pack (`handoff-pack.sh --target notebooklm --drive`) and apply the `## AGY-HANDOFF` drift fixes.
