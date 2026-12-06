# Architecture — AGY Mobile Gateway (`v1.0.0`)

> **Positioning:** Zero-Telemetry Homelab Edge Gateway & Mobile PWA for Google Antigravity (`agy acp` / CLI) and Local LLMs (Ollama).  
> **Stack:** Pure Go (`go 1.26.0`, zero-CGO `modernc.org/sqlite`) + embedded Svelte 5 / Tailwind CSS v4 PWA (`//go:embed`).

---

## 1. System Topology & Data Flow

```mermaid
flowchart TD
    subgraph Clients ["Client Surfaces"]
        PWA["PWA Mobile (Svelte 5 + Tailwind v4)\nResumable SSE / WebAuthn / Touch Terminal"]
        TG["Telegram Bot Bridge\nLong-Polling / Webhook (Photos, Voice, Docs)"]
        HOOK["External Webhooks\n(Siri, Tasker, Home Assistant)"]
    end

    subgraph EdgeNode ["Raspberry Pi 5 (24/7 Edge Control Plane — :8088)"]
        GW["agy-gateway (Go Core)\nAuth (WebAuthn/PIN) + Jobs Manager + Scheduler"]
        DB[("gateway.db\nSQLite WAL + FTS5")]
        TTYD["agy-ttyd (:7681)\nWeb Terminal Sidecar"]
        WOL["Wake-on-LAN\nUDP Magic Packet (:9)"]
        NOTIFIER["Notifier\n(Web Push VAPID / ntfy / OS Toast)"]
        EVO["Evolution Service\n(Experimental / On Hold)"]
    end

    subgraph ComputeNode ["Workstation GPU (CachyCore / Dell G15 / Windows)"]
        SSHD["sshd (:22)\nEd25519 Keyed (user ai)"]
        ACP["Google Antigravity CLI\n(agy acp — JSON-RPC stdio)"]
        CLI["Antigravity Fallback\n(agy -p --output-format stream-json)"]
        OLLAMA["Ollama Local (:11434)\n/api/chat"]
        WHISPER["Faster-Whisper (:8000)\n/v1/audio/transcriptions"]
        INBOX["~/agy-inbox/\nUploads & Attachments"]
        OUTBOX["~/agy-outbox/\nGenerated Artifacts"]
    end

    subgraph ExternalEcosystem ["Decoupled Ecosystem"]
        AEGYS_BOT["Aegys Bot (AetherCore-Works/aegys-bot)\nDiscord / Telegram (AI_BACKEND=ollama)"]
        AIMEM["ai-memory MCP Server\nStreamable HTTP"]
    end

    PWA -->|HTTPS / WSS / Resumable SSE| GW
    TG -->|Bot API HTTPS| GW
    HOOK -->|POST /api/webhook/prompt| GW

    GW <-->|Persistence / FTS5 / Configs| DB
    GW <-->|WS Proxy /terminal/ws| TTYD
    GW -.->|UDP Broadcast :9| WOL
    WOL -.->|Wakes Host| ComputeNode
    GW -->|Dispatch Alerts| NOTIFIER
    GW -.->|Webhook /api/v1/notify| AEGYS_BOT
    EVO <-->|MCP Streamable HTTP| AIMEM

    GW -->|SSH Stdio Bidirectional| ACP
    GW -->|SSH Process Stream| CLI
    GW -->|LAN HTTP| OLLAMA
    GW -->|LAN HTTP Multipart| WHISPER
    GW -->|SCP / SFTP| INBOX
    GW -->|Remote Read / Download| OUTBOX
    TTYD -->|Interactive SSH PTY| SSHD
```

---

## 2. Go Backend Package Map (`backend-go/`)

- **`cmd/agy-gateway/`**: HTTP server (`net/http.ServeMux`), WebSocket reverse proxy for `ttyd`, TUI/CLI console (`console.go`), `evolution` cron wiring, and daemon lifecycle.
- **`internal/auth/`**: Auth middleware supporting `GATEWAY_AUTH_TOKEN`, salted SHA-256 PINs, HMAC-SHA256 `HttpOnly` session cookies (`agy_session`), and pure-Go **WebAuthn** (CBOR decoding + ES256 / P-256 signature verification).
- **`internal/automation/`**: Cron scheduler (`robfig/cron`), multi-channel notifier (Web Push VAPID RFC 8291, `ntfy`, OS toast, outbound `AEGYS_NOTIFY_URL`), and file retention.
- **`internal/botbridge/`**: Messaging bridges — full Telegram integration (`polling` + `webhook`, chunking, Inbox media download, Whisper transcription, Outbox file delivery) plus WhatsApp/Discord adapters.
- **`internal/config/`**: Env/dotenv loader with cross-OS path defaults (`gateway`, `standalone`, `ide-bridge`).
- **`internal/db/`**: Zero-CGO SQLite (`modernc.org/sqlite`) in `WAL` mode, schema migrations, prepared queries, and `FTS5` search.
- **`internal/events/`**: Lightweight, panic-isolated in-process Core Event Bus (`OnJobCompleted`, `OnJobFailed`, `OnOutboxFileCreated`, `OnHostStatusChanged`, `OnInteractionNeeded`) decoupling publishers from optional subscribers.
- **`internal/evolution/`**: Telemetry analyzer, `ai-memory` Streamable HTTP MCP client, and `ollama-worker` integration *(experimental / on hold)*.
- **`internal/jobs/`**: Bidirectional `agy acp` JSON-RPC session manager (`InteractiveQuestionCard` / `RespondRequest`) with resilient `agy -p --output-format stream-json` fallback, `429 RESOURCE_EXHAUSTED` detection, and Event Bus publishing (zero direct notification coupling).
- **`internal/modules/`**: Standardized optional package contract (`packages/<modulo>/`, `ENABLE_<MODULO>=false`), `Registry` exposed via `/api/features`, and reusable `EventSubscriber` bridge for sidecars such as DevHub.
- **`internal/runner/`**: `LocalRunner` and `SSHRunner` abstraction with dynamic multi-host switching (`SetActiveHost`) and GPU/RAM/CPU telemetry.
- **`internal/web/`**: `//go:embed` static server for the compiled Svelte 5 PWA and shareable HTML conversation snapshots.
- **`internal/wol/`**: UDP port 9 Wake-on-LAN Magic Packet sender.

---

## 3. SQLite Schema (`gateway.db`)

Configured with `WAL` mode, `synchronous=NORMAL`, 10s busy timeout, and single-writer pool (`SetMaxOpenConns(1)`):

| Table(s) | Purpose |
| :--- | :--- |
| `jobs`, `job_events` | Execution tracking (`agy` / `ollama`) and resumable SSE buffer (`Last-Event-ID` / `?after=`). |
| `local_conversations`, `local_messages` | Persistent local Ollama chat history. |
| `conversation_metadata`, `conversations_fts` | Pinned threads, custom titles, tags, colors, and `FTS5` (`unicode61`) full-text search. |
| `host_profiles` | Dynamic multi-host SSH + WoL targets (`CachyCore`, `Dell G15`, `RPi`, Windows). |
| `webauthn_credentials` | Registered Passkey public keys (P-256 X/Y coordinates + `sign_count`). |
| `bot_sessions` | Persistent `platform:chat_id -> conversation_id` mapping for bots. |
| `automations`, `alert_events`, `settings`, `push_subscriptions` | Cron tasks, alert history, HMAC/VAPID secrets, and Web Push endpoints. |
| `slash_commands`, `conversation_artifacts`, `snapshots` | Custom `/` templates, Outbox file links, and shared HTML snapshots. |
| `telemetry_events`, `evolution_cycles`, `evolution_proposals`, `aegys_rules` | Evolution Loop telemetry and rule/shortcut proposals. |

---

## 4. Security & Antigravity ToS Compliance

1. **Defense-in-Depth:**
   - **Edge:** Exposed only behind Cloudflare Zero Trust (2FA) or WireGuard/Tailscale — never directly on public WAN ports.
   - **App Layer:** Opt-in WebAuthn Passkeys (FaceID/TouchID), salted SHA-256 PIN, or Bearer token with HMAC-SHA256 `HttpOnly` cookies.
2. **Least Privilege (`ai` Service User):**
   - `SSHRunner` connects with an Ed25519 key to the restricted `ai` account (no passwordless `sudo`). Privileged operations require manual human intervention in `agy-ttyd`.
3. **Google Antigravity ToS (Section 6 — Dec 2026):**
   - Invokes the unmodified official `agy` binary via `agy acp` or `agy -p`.
   - Zero OAuth token extraction/proxying, zero raw model proxy endpoints, and strictly **single-account** operation (no automated account rotation or quota pooling on `429`).

---

## 5. Core vs. Optional Feature Matrix

| Capability | Component | Status | Env / Flag |
| :--- | :--- | :--- | :--- |
| Interactive ACP & HITL Cards | `internal/jobs/acp.go` | **Core (Production)** | Default (`agy acp`) |
| Resilient CLI Fallback | `internal/jobs/manager.go` | **Core (Production)** | Automatic (`agy -p`) |
| Zero-CGO Static Core + PWA | `backend-go/` + `frontend/` | **Core (Production)** | Single binary |
| Multi-Host Switching | `internal/db/hosts.go` | **Core (Production)** | `/api/hosts` |
| WebAuthn Passkeys + PIN | `internal/auth/` | **Core (Opt-in)** | `GATEWAY_AUTH_TOKEN` or UI PIN |
| Wake-on-LAN | `internal/wol/` | **Core (Opt-in)** | `ENABLE_WOL=true` |
| Touch Terminal (`xterm.js`) | `Dockerfile.ttyd` + WS Proxy | **Optional Sidecar** | `ENABLE_TERMINAL=true` |
| Telegram Bot Bridge | `internal/botbridge/telegram.go` | **Optional (Ready)** | `ENABLE_TELEGRAM_BOT=true` |
| Aegys Outbound Alerts | `internal/automation/subscribers.go` | **Optional (Event Subscriber)** | `AEGYS_NOTIFY_URL` |
| DevHub Optional Package | `packages/devhub/` + `internal/modules/` | **Optional (Event Subscriber)** | `ENABLE_DEVHUB=false` (`DEVHUB_URL`) |
| Voice Transcription | `POST /api/transcribe` | **Optional (Ready)** | `ENABLE_WHISPER=true` |
| Evolution Loop | `internal/evolution/` | **Experimental (On Hold)** | `ENABLE_EVOLUTION=true` (`ENABLE_AI_MEMORY=false`) |
