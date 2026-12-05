# Backlog de Evolução — AGY Mobile Gateway

## Roadmap Estruturado v1.1–v1.4 (Plane `AGYGATEWAY`)
A especificação técnica completa das próximas quatro fases foi consolidada em **[ROADMAP-V2-CORE-PLATFORM.md](./ROADMAP-V2-CORE-PLATFORM.md)** e sincronizada nos Módulos de Fase do Plane:

- **Fase 1 (`v1.1`) — Upgrade de Core ACP (AGY v1.5.24+):** `AGYGATEWAY-33` (`systemPrompt.append`), `AGYGATEWAY-34` (blocos `image` / `embeddedContext`), `AGYGATEWAY-35` (`session/fork`, `additionalDirectories`, `effort`/`mode`/`sandbox`, `compact`), `AGYGATEWAY-36` (Diff Hunks no card HITL + `once` vs `session`), `AGYGATEWAY-37` (`agy usage --json`).
- **Fase 2 (`v1.2`) — Operador Central Tool Hub (REST / UTCP / OpenAPI → MCP):** `AGYGATEWAY-38` (motor UTCP + catálogo SQLite + OpenAPI importer), `AGYGATEWAY-39` (`/mcp` Streamable HTTP com descoberta em 2 estágios + MCP Registry + spike `mcpServers`), `AGYGATEWAY-40` (SSRF guard, RBAC, HITL writes e auditoria), `AGYGATEWAY-41` (`ToolHubModal` + templates + Ollama tool-calling), `AGYGATEWAY-42` (`UTCP_HUB_URL` federado no `aegys-bot`).
- **Fase 3 (`v1.3`) — Onboarding Core Kit, Host Doctor & `ai-memory` First-Class:** `AGYGATEWAY-43` (`/api/doctor` + Wizard na PWA), `AGYGATEWAY-44` (sidecar opt-in `profiles: ["memory"]`), `AGYGATEWAY-45` (fallback leve FTS5 em `gateway.db` com regra de não-sobreposição), `AGYGATEWAY-46` (Agent Plugin sanitizado `agy-gateway-kit` + CI).
- **Fase 4 (`v1.4`) — Workspace Presets, Handoff Cross-Device & Governança Modular:** `AGYGATEWAY-47` (`workspace_profiles` + seletor unificado no `TerminalModal`/Cockpit), `AGYGATEWAY-48` (continuidade Desktop ↔ Mobile + cron *Morning Briefing*), `AGYGATEWAY-49` (isolamento de `packages/evolution` + `ENABLE_EVOLUTION=false`).

---

Itens planejados para os ciclos de refinamento da base `v1.0.0`:

## 1. Atalhos de Skills & MCP no Menu `/` (Slash Commands)
- **`/publish`**: Template pronto para acionar deploy automatizado de aplicações estáticas/web.
- **`/status`**: Template rápido para consultar saúde do host, containers e recursos.
- **`/mcp`**: Templates rápidos para consultas em servidores MCP conectados ao ambiente.
- **Benefício:** Zero digitação longa no celular e roteamento determinístico para o modelo adequado.

## 2. Preview Inline de Mídia do Outbox no Chat
- Quando a IA gerar imagens (`.png`, `.jpg`, `.webp`) ou `.pdf` no Outbox, renderizar miniatura/preview interativo diretamente no card do chat antes mesmo de abrir o modal do Outbox.

---

## 3. Plano de Evolução — AGY Gateway (Lado Servidor / Backend & PWA)
Responsabilidades do núcleo Go (`agy-gateway`), banco SQLite, Scheduler e integrações de infraestrutura:

- [x] **Ponte Telegram no `botbridge` (`POST /api/bot/telegram/webhook` e polling):**
  - Allowlist por `chat_id` / `user_id`, envio com chunking (limite de 4096 chars) e formatação segura (`internal/botbridge/telegram.go`).
- [x] **Push de Automações no `Notifier.Dispatch`:**
  - Flags de notificação e entrega outbound unificada (`AEGYS_NOTIFY_URL` -> `/api/v1/notify`) integradas ao Aegys Bot (`#AGYGATEWAY-17`).
- [x] **Mapeamento de Sessão por Chat/Tópico no SQLite:**
  - Tabela `bot_sessions` persistindo vínculo `platform:chat_id` -> `conversation_id` (com reset `/new`, `/status`, `/wol`, `/outbox`).
- [x] **Entrega de Arquivos do Outbox via Bot:**
  - Envio de fotos, PDFs e arquivos gerados diretamente no Telegram (`sendPhoto`/`sendDocument`) + transcrição de voz via Whisper.
- [ ] **Cron "Morning Briefing":**
  - Task agendada no `Scheduler` consolidando status do host, alertas de containers Docker e pendências.
- [ ] **Conector IoT (Home Assistant REST Proxy / Webhook):**
  - Integrar comandos/ações rápidas via `HOME_ASSISTANT_URL` e `HOME_ASSISTANT_TOKEN` para controlar dispositivos inteligentes via REST API.

---

## 4. Ecossistema Bot — Aegys Bot (Repositório Dedicado)
A camada conversacional multi-canal (Discord, Telegram, WhatsApp via providers plugáveis, roteamento híbrido *Fast-Path/AI-Path* e RBAC em 2 níveis) evolui no repositório dedicado **[AetherCore-Works/aegys-bot](https://github.com/AetherCore-Works/aegys-bot)**, consumindo a API do `agy-gateway` (incluindo federação opcional via `UTCP_HUB_URL` para o Tool Hub central) ou backends LLM standalone.

---

## 5. Próximos Refinamentos de Terminal, Multi-Host & UX Mobile (Planejamento)
Itens aprovados para planejamento e execução em ciclos futuros:

- [x] **Login SSH por Chave no `agy-ttyd`:**
  - Montar `./ssh:/root/.ssh:ro` (com chave dedicada opcional) no serviço `agy-ttyd` do `compose.yaml` e suporte a flag `TTYD_AUTO_AUTH=true|false` (`scripts/ttyd-entrypoint.sh`) para abrir o shell remoto sem pedir senha no celular a cada sessão.
- [x] **Seletor Multi-Host no Topo (`host_profiles` + `HostManagerModal`):**
  - Alternância dinâmica entre nós (`CachyCore` ↔ `Dell G15` ↔ `RPi` ↔ Windows) via `/api/hosts/{id}/activate` na barra superior da PWA. *(Pendente apenas integrar o seletor também ao `TerminalModal` / Cockpit).*
- [x] **Code Splitting / Lazy-Loading do `@xterm/xterm` e Modais + Busca Global `Ctrl+K`:**
  - Carregar `TerminalModal` (e o motor `xterm.js`), `GlobalSearchModal`, `EvolutionModal`, `AutomationsModal`, `OutboxModal`, `OutboxPreviewModal`, `SlashCommandsModal`, `ShareModal`, `ToolHubModal`, `DoctorModal`, `WorkspaceModal` e `HostManagerModal` sob demanda via `import()`, mais `manualChunks` (`xterm`, `markdown`, `ui-vendor`) no `vite.config.ts`.
  - Busca global `Ctrl+K` / `Cmd+K` no índice SQLite FTS5 (`GET /api/conversations?q=...`) com filtro por engine (`Todas`, `AGY`, `Ollama`).
- [x] **Whisper Push-to-Talk, Previews de Anexos (`/api/inbox`) & Retenção TTL (`AGYGATEWAY-16`):**
  - Captura Push-to-Talk via `MediaRecorder` integrada a `POST /api/transcribe` quando `WHISPER_URL`/`ENABLE_WHISPER` está ativo.
  - Rota `GET /api/inbox/{filename}` + persistência de anexos de entrada (`kind='inbox'` em `conversation_artifacts`) com previews inline nas bolhas do usuário.
  - Retenção TTL (`RETENTION_DAYS`, `BRAIN_BACKUP_MAX_MB`) cobrindo `DataDir`, `AGY_BRAIN_DIR` e `BRAIN_BACKUPS_DIR`.
- [x] **Timeline Visual de Tool Calls & Diffs no Chat:**
  - Adicionar um acordeão discreto e colapsável (`<details>`) nas respostas do agente exibindo as ferramentas executadas (`tool_timeline`), comandos rodados e duração sem poluir o texto principal.
- [x] **CI & CD Completo (GitHub Actions + Self-Hosted Runner no Homelab):**
  - **CI:** `.github/workflows/ci.yml` (`go vet` + `go test -race` em `backend-go` e `packages/cockpit`, `npx tsc --noEmit && npm run build`, Gitleaks e matriz cross-OS em todo PR/push).
  - **CD:** `.github/workflows/release.yml` (releases por tag `v*` com binários multi-OS + `SHA256SUMS.txt`) e `.github/workflows/deploy-rpi.yml` (deploy no RPi via Self-Hosted Runner na LAN com `scripts/deploy-rpi.sh` + `/api/health`; ativável com `ENABLE_RPI_AUTO_DEPLOY=true`).

---

## 6. Visibilidade de Cota, Troca Manual Oficial (ToS-Safe) & Fallback de Provedor
> **Guardrail de Compliance (Google Antigravity ToS):** Proibido implementar rotação automática de contas, replay automático em `429`, proxies OAuth ou armazenamento multi-conta em banco/SQLite (`accounts.db`). Tudo aqui opera estritamente no modelo **1 conta ativa por vez**, com ação manual do usuário pelo fluxo oficial do `agy`.

- [x] **Detecção Limpa de `429 / RESOURCE_EXHAUSTED` + Notificação na PWA/Bots:**
  - Reconhecer erro de cota esgotada no `manager.go` (`IsQuotaExceededError` + `error_code: "quota_exceeded"`), interromper o job sem retry/failover automático entre contas e exibir card de ação manual na interface.
- [x] **Painel/Atalhos de Cota (`/usage` e `/credits`):**
  - Expor atalho rápido para consultar uso de cota e AI Credits do `agy` na conta atualmente autenticada (atalho `/usage` e `GET /api/usage` implementados; veja [ROADMAP-V2-CORE-PLATFORM.md](ROADMAP-V2-CORE-PLATFORM.md)).
- [x] **Assistente Guiado de Troca Manual via *Remote SSH OAuth* (`TerminalModal`):**
  - Quando o usuário optar por trocar manualmente entre contas pagas legítimas, abrir sessão interativa no terminal do host para o próprio usuário rodar `/logout` + `agy` (modo Remote SSH OAuth), destacando a URL oficial de login clicável no celular e facilitando colar o *authorization code* descartável direto no `stdin` do `agy` (sem capturar/armazenar tokens no gateway).
- [x] **Fallback Explícito de Backend (Ollama Local ou `GEMINI_API_KEY`):**
  - Permitir ao usuário alternar manualmente a conversa/próximo turno para um provedor alternativo legítimo (**Ollama local** implementado no card de cota; `GEMINI_API_KEY` configurável no host) ao atingir o teto da janela de 5h.
