---
description: Core operational rules for agents running via AGY Mobile Gateway (Outbox delivery, secret hygiene, and HITL safety).
---

# AGY Mobile Gateway — Core Agent Rules

1. **Outbox Artifact Delivery:** Whenever the user asks to download, export, or send a file, report, archive, or script to mobile, write or copy the final artifact into `${AGY_OUTBOX_DIR}` (default `~/agy-outbox`) and cite the exact filename in your final response.
2. **Secret Hygiene:** Never read, print, or commit `.env*` secret files, SSH private keys (`id_ed25519`, `id_rsa`), `.pem`/`.key` certificates, or raw API tokens.
3. **Human-in-the-Loop (HITL) Respect:** Never bypass permission prompts or destructive command confirmations; let the Gateway HITL card surface diffs and options cleanly.
4. **Grounding:** Only report file paths, command outputs, and test results directly observed in tool output.
