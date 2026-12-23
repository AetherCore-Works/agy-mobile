# Central Tool Hub (UTCP / OpenAPI / MCP)

The **Central Tool Hub** lets AGY Mobile Gateway aggregate external REST APIs as declarative **UTCP manuals** (or imported OpenAPI 3.x / Swagger 2.0 specs) and expose them through a single **MCP Streamable HTTP** endpoint (`/mcp`), the Gateway PWA (**Tool Hub** modal), and local Ollama tool-calling.

## Why a Centralized Tool Hub?

Instead of registering one MCP server per REST service (which spawns extra processes and floods every LLM turn with dozens of full JSON schemas), the Tool Hub exposes only **3 progressive meta-tools**:

| Meta-tool | Purpose | Context Cost |
| :--- | :--- | :--- |
| `hub_search` | Stage 1 discovery: search tools by keyword or manual name (compact metadata only) | Tiny |
| `hub_describe` | Stage 2 inspection: load HTTP method, path, `query_params`, `body_schema`, and approval policy for one tool | On demand |
| `hub_call` | Stage 3 execution: invoke the tool through SSRF guard, vault resolution, HITL approval, and audit logging | On demand |

Adding 20 or 200 REST tools across multiple manuals keeps the baseline MCP schema footprint constant.

> **When to keep a separate MCP server:** stateful, browser, or local-protocol tools (e.g., Playwright, persistent memory graphs, filesystem/editor tooling) remain better as dedicated MCP servers.

## Quick Setup (3 Steps)

1. **Install a Starter Template** (or import OpenAPI JSON) in the **Manuais** tab of the Tool Hub modal. Use **Instalar pendentes** to add all remaining starter templates at once.
2. **Configure `Base URL`:** edit inline on the manual card (**Base URL** button) or set the matching `*_BASE_URL` environment variable on the gateway container. For private LAN hosts, explicitly add the IP/CIDR or hostname to `TOOLHUB_LAN_ALLOWLIST`.
3. **Store Secrets in the Vault:** open **MCP & Cofre** (or click any amber `SECRET:*` chip on a manual card) and save the API token in the write-only AES-256-GCM vault. Validate read-only calls in the **Testar** tab.

## Starter Templates (Sanitized)

| Template | Tools | Base URL Placeholder / Default | Required Vault Secret |
| :--- | :---: | :--- | :--- |
| `beszel` | 1 | `${BESZEL_BASE_URL}` (e.g., `http://192.0.2.10:8090`) | `SECRET:BESZEL_TOKEN` |
| `disbox` | 17 | `${DISBOX_BASE_URL}` (e.g., `http://192.0.2.10:8000`) | `SECRET:DISBOX_API_TOKEN` |
| `github` | 2 | `https://api.github.com` | `SECRET:GITHUB_TOKEN` |
| `home-assistant` | 2 | `${HA_BASE_URL}` (e.g., `http://192.0.2.10:8123`) | `SECRET:HA_TOKEN` |
| `n8n` | 2 | `${N8N_BASE_URL}` (e.g., `http://192.0.2.10:5678`) | `SECRET:N8N_API_KEY` |
| `plane` | 2 | `${PLANE_BASE_URL}` (e.g., `https://plane.example.com`) | `SECRET:PLANE_API_KEY` |

## Security Model

- **`SafeEnvLookup` allowlist:** templates may only expand non-secret env vars matching `TOOLHUB_ENV_*` or `*_BASE_URL`. Internal gateway secrets (`GATEWAY_*`, `AUTH_*`, `SSH_*`, `*TOKEN*`, `*KEY*`, etc.) are always blocked.
- **Write-Only AES-256-GCM Vault:** secrets referenced as `${SECRET:NAME}` are encrypted with a key derived from `GATEWAY_MASTER_KEY` (use >=32 random bytes). Secret metadata shows key names only; plaintext values are never returned to the UI or LLM.
- **SSRF Guard & `TOOLHUB_LAN_ALLOWLIST`:** outbound requests to loopback, link-local, metadata, and private IP ranges are blocked unless explicitly allowlisted via `TOOLHUB_LAN_ALLOWLIST`.
- **HITL Fail-Closed Approvals:** mutating HTTP methods (`POST`, `PUT`, `PATCH`, `DELETE`) require explicit approval when invoked by agents (`mcp`/`ollama`), with timeout governed by `HITL_APPROVAL_TIMEOUT_SEC`.
- **Audit Log:** every execution and guardrail block is recorded with method, tool name, source, status, HTTP status, and duration in the **Auditoria** tab.

## Connecting Antigravity CLI (`agy`)

Copy the command from the **MCP & Cofre** tab:

```bash
agy mcp add --type http agy-toolhub https://<your-gateway-host>/mcp
```

## Troubleshooting

- **Manual shows `Falta ENV/Segredo`:** click the amber `*_BASE_URL` chip to set the Base URL inline (or set the env var and restart the container), or click the `SECRET:*` chip to jump to **MCP & Cofre** with the key pre-filled.
- **Vault badge says `Defina GATEWAY_MASTER_KEY`:** set a strong random `GATEWAY_MASTER_KEY` (>=32 chars) in the gateway environment and restart.
- **LAN service blocked:** add the host IP or CIDR to `TOOLHUB_LAN_ALLOWLIST` and restart the gateway.
- **Tool call returns timeout / approval denied:** mutating tools wait for HITL approval in the **Testar** tab (a banner appears at the top of the modal when approvals are pending).
