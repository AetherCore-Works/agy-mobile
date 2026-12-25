# AGY Mobile Gateway

<p align="center">
  <img src="backend-go/internal/web/static/icon.svg" width="128" height="128" alt="AGY Mobile Gateway Logo" />
</p>

<p align="center">
  <b>Zero-Telemetry Homelab Edge Gateway & Mobile PWA for Google Antigravity (<code>agy acp</code> / CLI) and Local LLMs (Ollama).</b><br>
  Run a lightweight 24/7 control plane on a Raspberry Pi, wake your GPU workstation on demand via Wake-on-LAN, and drive interactive coding agents from your phone over Cloudflare Zero Trust (2FA) or WireGuard/Tailscale — with zero app installs and zero telemetry.
</p>

<p align="center">
  <a href="https://github.com/AetherCore-Works/agy-mobile/releases/latest"><strong>Download v1.0.0 Binaries</strong></a> ·
  <a href="docs/INSTALL.md">Installation Guide</a> ·
  <a href="docs/ARCHITECTURE.md">Architecture</a> ·
  <a href="#antigravity-tos-compliance">ToS Compliance</a>
</p>

---

## Why Homelab Edge Gateway?

Most remote coding-agent control panels assume your workstation is always on, ship heavy native apps, or collect opt-out usage telemetry. **AGY Mobile Gateway** is purpose-built for a self-hosted homelab workflow:

- **24/7 Raspberry Pi Control Plane + 1-Tap Wake-on-LAN:** Keep a single static Go binary running on low-power edge hardware; monitor your workstation with a 60s health watchdog and wake your desktop GPU node on demand with a UDP Magic Packet.
- **100% Self-Hosted, Zero Telemetry:** Zero analytics SDKs, zero external ingest servers, zero cloud relays. All chats, artifacts, and FTS5 search indexes stay strictly in your local SQLite (`WAL`) database.
- **Native Interactive `agy acp` + Resilient Fallbacks:** Primary execution uses Google Antigravity's official **Agent Client Protocol (`agy acp`)** over JSON-RPC stdio for interactive `ask_question` prompts and Human-in-the-Loop (HITL) approvals directly in the mobile UI — with automatic fallback to `agy -p` headless CLI and explicit local **Ollama** GPU fallback.
- **Zero-Install Mobile PWA (`~120 KB` gzipped):** Svelte 5 + Tailwind CSS v4 embedded directly inside the Go binary via `//go:embed`. Survives mobile app switching via resumable SSE (`Last-Event-ID` / `after=` + `visibilitychange` auto-reconnect).

---

## Features

- **Single Zero-CGO Static Binary (`backend-go/`):** Pure-Go core embedding the compiled Svelte 5 frontend and SQLite `WAL` + `FTS5` (`modernc.org/sqlite`). Prebuilt binaries for Linux (`amd64`/`arm64`), Windows (`amd64`), and macOS (`arm64`) on [GitHub Releases](https://github.com/AetherCore-Works/agy-mobile/releases/latest).
- **Interactive ACP, `/grill-me` & HITL Cards (`v1.5.0`):** Bidirectional `agy acp` JSON-RPC session management with native mobile question/interview cards (`InteractiveQuestionCard` with `(Recommended)` highlights, free-text prompts, and `cancel`/`decline`), diff-aware HITL approvals, collapsible tool-call timelines, and autonomous code auto-approval with post-action diff audit (keeping fail-closed HITL for `.env`, SSH keys, `sudo`, and destructive commands).
- **Native `/swarm` Board & Dynamic ACP Commands (`v1.5.0`):** Read-only mobile **Swarm Sheet** (`GET /api/conversations/{id}/swarm`) inspecting `.system_generated/swarm/` (Overview, Members with direct worker navigation, Live Board with `@mentions`/`[done]` filtering) and live `GET /api/acp/commands` discovery surfacing `/swarm`, `/grill-me`, `/goal`, `/boost`, `/teamwork`, `/learn`, `/btw`, and host-installed skills.
- **Three Gateway Modes (`GATEWAY_MODE`):**
  - `gateway`: 24/7 Raspberry Pi / homelab server orchestrating a compute workstation over SSH/SCP + Wake-on-LAN.
  - `standalone`: Runs directly on your local Linux, macOS, or Windows PC.
  - `ide-bridge`: Experimental `.agy-bridge/inbox|outbox` JSON queue for IDE-side watchers.
- **Cloud + Local Hybrid Routing:** Switch seamlessly between Google Antigravity cloud models and local GPU models served by Ollama (`/api/chat` with persistent history), plus automatic quota (`429`) detection and explicit Ollama fallback.
- **Voice-to-Agent (`Whisper`):** Optional `ENABLE_WHISPER=true` + `WHISPER_URL` exposes `POST /api/transcribe` backed by any OpenAI-compatible `faster-whisper` endpoint.
- **Inbox & Outbox File Transfers:** Upload photos, camera captures, or documents from your phone to `~/agy-inbox/` and preview/download generated artifacts from `~/agy-outbox/`.
- **Automations, Alerts & Outbound Bot Push:** Scheduled checks/prompts, webhooks, Telegram bridge, and unified outbound alert push (`AEGYS_NOTIFY_URL`) to notify Discord/Telegram via [Aegys Bot](https://github.com/AetherCore-Works/aegys-bot) when jobs finish or alerts fire.
- **Native `xterm.js` WebSocket Terminal:** Integrated mobile SSH terminal proxied through `/terminal/ws` to `ttyd` with `visualViewport` keyboard handling and quick action keys.
- **Slash Commands & Full-Text Search:** Mobile `/` palette (`/usage`, `/compact`, `/plan`, `/clear`, `/diff`, `/mem`, `/status`, `/evolve`) and instant SQLite FTS5 conversation search.

---

## Architecture

```mermaid
flowchart LR
    subgraph Mobile ["Smartphone (Cloudflare Access 2FA / WireGuard / Tailscale)"]
        UI["Svelte 5 PWA (~120 KB)\nResumable SSE + ACP HITL + xterm.js"]
    end

    subgraph Pi ["Raspberry Pi (24/7 Control Plane)"]
        GW["agy-gateway (Go :8088)\nSQLite WAL/FTS5 + Watchdog + Cron + WS Proxy"]
        TTYD["agy-ttyd (:7681)\nBase path /terminal"]
        WoL["Wake-on-LAN\nUDP Magic Packet"]
        BOT["Aegys Bot (Optional)\nOutbound Alerts (/api/v1/notify)"]
    end

    subgraph Desktop ["Workstation (On-Demand Compute Node)"]
        SSH["sshd (:22)\nEd25519 Keyed"]
        AGY["Official Antigravity CLI\n(agy acp / agy -p)"]
        Ollama["Local Ollama GPU\n(/api/chat)"]
        Whisper["Faster-Whisper (Optional)\n(/v1/audio/transcriptions)"]
    end

    UI -->|HTTPS / SSE / WSS| GW
    GW <-->|WS Proxy /terminal/ws| TTYD
    GW -->|SSH / SCP| SSH
    GW -.->|Webhook Push| BOT
    TTYD -->|Interactive SSH| SSH
    SSH --> AGY
    GW -->|LAN HTTP| Ollama
    GW -.->|LAN HTTP| Whisper
    GW -.->|UDP 9 Broadcast| WoL
    WoL -.->|Wake Packet| Desktop
```

> For the full technical specification (SQLite schema, Go package map, WebAuthn security model, and Core vs. Optional feature matrix), see **[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)**.

---

## Antigravity ToS Compliance

AGY Mobile Gateway is designed to stay strictly within Google Antigravity's Terms of Service (`antigravity.google/terms`):

- Invokes **only the official, unmodified `agy` binary** through supported interfaces (`agy acp` JSON-RPC and `agy -p` headless CLI).
- **Never** extracts, copies, or proxies OAuth tokens outside the official Antigravity runtime.
- **Never** acts as a raw model proxy / OpenAI-compatible inference endpoint for external agent loops.
- Intended strictly for **single-user personal operation** (no account sharing, pooling, or quota rotation).

---

## Repository Structure

```text
agy-mobile-gateway/
├── backend-go/              # Pure-Go backend (zero-CGO, static binary, embedded UI)
│   ├── cmd/agy-gateway/     # HTTP/SSE API, ACP endpoints, automations, WS proxy, tests
│   └── internal/            # auth, automation, botbridge, config, db, evolution, jobs (acp + cli), runner, web, wol
│       └── web/static/dist/ # Compiled Svelte 5 bundle embedded via //go:embed
├── frontend/                # Svelte 5 + Vite + TypeScript + Tailwind CSS v4 source
├── packages/cockpit/        # Optional isolated Cockpit companion module
├── docs/                    # ARCHITECTURE.md, INDEX.md, INSTALL.md, adr/, ROADMAP-V2-CORE-PLATFORM.md
├── scripts/                 # Build, RPi deploy, and test helper scripts
├── compose.yaml             # Docker Compose stack (agy-gateway + agy-ttyd)
├── compose.dev.yml          # Local development Compose override
├── Dockerfile               # Multi-stage Go container build
└── Dockerfile.ttyd          # Custom ttyd WebSocket terminal image
```

---

## Quickstart & Development

See the full multi-platform guide (Windows/Linux/macOS binaries, IDE bridge, and optional mods) in [docs/INSTALL.md](docs/INSTALL.md).

### 1. Standalone (Prebuilt Release Binary)
Download the binary for your OS from [GitHub Releases](https://github.com/AetherCore-Works/agy-mobile/releases/latest) and run it with `GATEWAY_MODE=standalone`.

### 2. Gateway Setup (Raspberry Pi / Docker)
```bash
git clone https://github.com/AetherCore-Works/agy-mobile.git /opt/stacks/agy-gateway
cd /opt/stacks/agy-gateway
mkdir -p ssh data
ssh-keygen -t ed25519 -f ssh/id_ed25519 -N "" -C "agy-gateway"
chmod 600 ssh/id_ed25519
```

Authorize `ssh/id_ed25519.pub` on your compute node, configure `.env` for your LAN IPs and optional mods (never commit `.env` or private keys), and start the stack:
```bash
docker compose up -d --build
```

### 3. Local Development (Frontend + Go Backend)
```bash
# Frontend (compiles directly into backend-go/internal/web/static/dist/)
cd frontend
npm install
npm run build

# Go backend tests & local server
cd ../backend-go
go test -v -race ./...
GATEWAY_MODE=standalone go run ./cmd/agy-gateway
```

---

## License
[MIT License](./LICENSE). Feel free to fork, customize, and contribute!
