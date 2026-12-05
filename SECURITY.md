# Security Policy

## Supported Versions

| Version | Supported |
| ------- | --------- |
| `main` (v1.3+) | :white_check_mark: |
| `< v1.3` | :x: |

## Reporting a Vulnerability

Please **do not** open public GitHub issues for security vulnerabilities.

Instead, report vulnerabilities privately via GitHub Security Advisories (`Security -> Advisories -> Report a vulnerability`) or directly to the maintainers of `AetherCore-Works`.

Include:
- Affected component/endpoint and version/commit hash.
- Impact assessment and minimal reproduction notes.
- Any suggested remediation.

We aim to acknowledge reports within 48 hours and provide a fix or mitigation plan as quickly as possible.

## Deployment Security Baseline

1. **Always configure authentication:** Set `GATEWAY_AUTH_TOKEN` (high-entropy random string) or configure a PIN/Passkey before exposing the gateway beyond `127.0.0.1`.
2. **Isolate `agy-ttyd`:** Keep `TTYD_BIND=127.0.0.1` so the SSH web terminal is only reachable through the authenticated `/terminal/ws` proxy.
3. **Fail-closed webhooks:** Any enabled webhook (`ENABLE_WEBHOOKS`, `ENABLE_TELEGRAM_BOT`, `ENABLE_WHATSAPP_BOT`, `ENABLE_DISCORD_BOT`) requires its dedicated secret environment variable. Never reuse `GATEWAY_AUTH_TOKEN` as `WEBHOOK_SECRET`.
4. **Tool Hub Vault:** Set `GATEWAY_MASTER_KEY` (>=32 random characters) and store API tokens in the encrypted Vault (`${SECRET:NAME}`). Internal gateway environment variables are blocked from Tool Hub template expansion.
5. **TLS in transit:** Terminate TLS via reverse proxy (Caddy/Cloudflare Tunnel) or set `TLS_CERT_FILE` + `TLS_KEY_FILE`.
