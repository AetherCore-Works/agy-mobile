# Roadmap v1.1–v1.4 — Plataforma Modular de Agente Pessoal (`AGY Mobile Gateway`)

> **Evolução de Posicionamento:** de **`v1.0.0` Homelab Edge Gateway** para uma **Plataforma Modular de Agente Pessoal** — mantendo o Core Go zero-CGO enxuto, conformidade estrita com os Termos de Serviço do Google Antigravity (Seção 6) e experiência *plug-and-play* em máquinas novas ou em infraestruturas homelab completas.

Este documento consolida a especificação técnica aprovada para os próximos quatro ciclos de evolução, sincronizada com os Módulos de Fase do Plane (`AGYGATEWAY-33` a `AGYGATEWAY-49`).

---

## 1. Visão Geral dos Módulos de Fase (Plane `AGYGATEWAY`)

| Fase / Release | Módulo no Plane | Status | Escopo Principal | Tasks |
| :--- | :--- | :--- | :--- | :--- |
| **Fase 1 (`v1.1`)** | `Fase 1 (v1.1) — Upgrade de Core ACP (AGY v1.5.24+)` | `implemented` (`feat/phase1-acp-v1524-core`) | Aproveitamento nativo do `agy acp` v1.5.24+ (`systemPrompt.append`, multimodal, `fork`, `additionalDirectories`, `effort`/`mode`/`sandbox`, `agy usage --json`, `compact`, diffs HITL) | `AGYGATEWAY-33` a `AGYGATEWAY-37` |
| **Fase 2 (`v1.2`)** | `Fase 2 (v1.2) — Operador Central Tool Hub (REST / UTCP / OpenAPI → MCP)` | `planned` (`Backlog`) | Hub declarativo UTCP + OpenAPI exposto via MCP Streamable HTTP (`/mcp`, descoberta em 2 estágios), Registry MCP, guardrails (SSRF/HITL/redação), Ollama tool-calling e federação com `aegys-bot` | `AGYGATEWAY-38` a `AGYGATEWAY-42` |
| **Fase 3 (`v1.3`)** | `Fase 3 (v1.3) — Onboarding Core Kit, Host Doctor & ai-memory First-Class` | `planned` (`Backlog`) | Diagnóstico `/api/doctor` + Wizard na PWA, sidecar opt-in `ai-memory` (`compose.yaml` profile), fallback leve em SQLite FTS5 e Agent Plugin oficial sanitizado (`agy-gateway-kit`) | `AGYGATEWAY-43` a `AGYGATEWAY-46` |
| **Fase 4 (`v1.4`)** | `Fase 4 (v1.4) — Workspace Presets, Handoff Cross-Device & Governança Modular` | `backlog` (`Backlog`) | Perfis de Workspace (Host + diretórios + modelo/effort + Tool Hub), continuidade Desktop ↔ Mobile + Morning Briefing e isolamento do módulo `evolution` | `AGYGATEWAY-47` a `AGYGATEWAY-49` |

---

## 2. Fase 1 (`v1.1`) — Upgrade de Core ACP (`agy v1.5.24+`)

O handshake `initialize` do servidor `agy acp` (`v1.5.24`) anuncia capacidades que eliminam gambiarras de prompt e elevam a ergonomia mobile:

### 2.1 Matriz de Adoção de Capacidades ACP

| Capacidade (`agy` v1.5.22–v1.5.24) | Estado Atual (`acp.go` / `manager.go`) | Evolução Planejada | Task |
| :--- | :--- | :--- | :--- |
| `_meta.antigravity.systemPrompt.append` | Diretivas de Outbox e regras injetadas dentro da mensagem do usuário | Detectar capability no `initialize` e enviar instruções de sistema fora da bolha do usuário (fallback gracioso para `agy -p` e CLIs legados) | `AGYGATEWAY-33` |
| `promptCapabilities.image` & `embeddedContext` | Uploads e fotos do Telegram referenciados apenas como path em `~/agy-inbox/` | Enviar blocos nativos `image` / `embeddedContext` no `session/prompt` (com limite seguro de payload), preservando cópia em disco; fallback para path se indisponível | `AGYGATEWAY-34` |
| `sessionCapabilities.fork` (`v1.5.23`) | Sem ramificação de conversa no PWA | Endpoint `POST /api/conversations/{id}/fork` + ação "Bifurcar Conversa" na UI mobile | `AGYGATEWAY-35` |
| `sessionCapabilities.additionalDirectories` | Sessão presa a 1 diretório (`cwd`) | Lista opcional de diretórios adicionais por sessão (equivalente a `--add-dir`, ex.: gateway + bot juntos) | `AGYGATEWAY-35` |
| `session/set_config_option`, `--effort`, `--mode`, `--sandbox` | Apenas modelo e mapeamento básico de permissão | Controles rápidos no composer para reasoning effort (`low\|medium\|high\|xhigh\|max`), modo (`plan\|accept-edits\|auto`) e toggle `--sandbox` | `AGYGATEWAY-35` |
| `session/list`, `load`, `close` & `agy conversations compact` | Listagem/limpeza por varredura SSH | Retomada/listagem via protocolo oficial ACP e botão "Compactar Contexto" para sessões longas | `AGYGATEWAY-35` |
| `session/request_permission` com Diff Hunks (`v1.5.22`/`v1.5.24`) | Card HITL genérico sem diff estruturado por hunk | Renderização segura de diff colorido com scroll horizontal contido (`max-width: 100vw`) e distinção `allow_once` vs `allow_session` | `AGYGATEWAY-36` |
| `agy usage --json` (`v1.5.22`) | Sem leitura estruturada de cota/AI Credits | Endpoint `GET /api/usage` com cache curto + widget determinístico na PWA (estritamente 1 conta ativa) | `AGYGATEWAY-37` |
| `mcpServers` em `session/new` / `session/resume` | Gateway envia `"mcpServers": []` vazio | Spike técnico na Fase 2 (`AGYGATEWAY-39`) validando suporte real a `mcpServers` no ACP vs `agy --settings` / `agy mcp add` | `AGYGATEWAY-39` |

---

## 3. Fase 2 (`v1.2`) — Operador Central Tool Hub (`REST / UTCP / OpenAPI → MCP`)

### 3.1 Decisão Arquitetural: Centralizar no Gateway (com Federação Opcional)
Manter conectores REST e manuais UTCP apenas dentro do `aegys-bot` deixaria a PWA, o fallback Ollama local e outros clientes MCP sem acesso às integrações, além de duplicar lógica de autenticação e aprovação humana.

A arquitetura escolhida centraliza o catálogo declarativo no **Tool Hub** do Gateway (`packages/toolhub` com flag modular `ENABLE_TOOLHUB`), preservando compatibilidade de formato com o runtime UTCP já validado em `aegys-bot/internal/utcp/` (`${ENV_VAR}`, `admin_only`, `openapi_spec`).

### 3.2 Um Catálogo, Três Superfícies de Consumo

```text
                ┌──────────────────────────────────────────────┐
                │   PWA ToolHubModal / Importador OpenAPI      │
                │   (Cadastro visual + Templates prontos)      │
                └──────────────────────┬───────────────────────┘
                                       ▼
                ┌──────────────────────────────────────────────┐
                │       Tool Hub Core (SQLite + Guardrails)    │
                │  UTCP Manuals · OpenAPI Importer · Secrets   │
                │  SSRF Guard · RBAC · HITL Writes · Audit Log │
                └───┬──────────────────┬───────────────────┬───┘
                    │                  │                   │
       ┌────────────▼──────┐  ┌────────▼────────┐  ┌───────▼───────────┐
       │ MCP Streamable    │  │ REST / UTCP API │  │ Ollama Native /   │
       │ HTTP (/mcp)       │  │ (/api/tools/..) │  │ Progressive Loop  │
       │ hub_search        │  │                 │  │                   │
       │ hub_describe      │  │                 │  │                   │
       │ hub_call          │  │                 │  │                   │
       └────────┬──────────┘  └────────┬────────┘  └───────────────────┘
                │                      │
        AGY CLI / IDEs          Aegys Bot (UTCP_HUB_URL)
     (2-stage discovery)      (ou fallback local standalone)
```

1. **MCP Streamable HTTP único (`/mcp`, spec `2025-03-26`):** expõe **3 meta-tools** (`hub_search`, `hub_describe`, `hub_call`) aplicando descoberta progressiva em 2 estágios — evitando inflar o contexto do LLM mesmo com dezenas de APIs conectadas — além de um **MCP Registry** para monitorar e alternar servidores MCP externos. (`AGYGATEWAY-39`)
2. **Backend Ollama com Tool-Calling:** quando o usuário alternar para Ollama local (ou em automações sem cota cloud), o runner local usa o mesmo catálogo do Tool Hub. (`AGYGATEWAY-41`)
3. **Federação com `aegys-bot`:** o bot mantém seu modo standalone (`config/utcp-*.json` e `--dev-cli`), mas ao definir `UTCP_HUB_URL` passa a consumir manuais, políticas RBAC e fluxos HITL diretamente do Gateway. (`AGYGATEWAY-42`)

### 3.3 Guardrails Obrigatórios do Tool Hub (`AGYGATEWAY-40`)
- **Política de Aprovação (HITL):** leituras idempotentes (`GET`) podem ser auto-aprovadas; operações mutantes (`POST`, `PUT`, `PATCH`, `DELETE` ou flags `requires_approval: true`) exigem card de confirmação no PWA ou botão inline no Aegys Bot antes da execução.
- **Proteção contra SSRF:** bloqueio padrão de endereços de metadados e link-local (`169.254.169.254`, interfaces loopback não permitidas), com *allowlist* explícita configurável para serviços da LAN.
- **Zero Segredos em Texto Puro:** manuais usam placeholders `${ENV_VAR}` ou segredos cifrados com AES-GCM (`GATEWAY_MASTER_KEY`); valores são resolvidos apenas na borda HTTP e sempre redigidos (*redacted*) em logs, auditoria e respostas ao LLM.

---

## 4. Fase 3 (`v1.3`) — Onboarding Core Kit, Host Doctor & `ai-memory` First-Class

### 4.1 Por que NÃO reimplementar o `ai-memory` dentro do binário Go
O `ai-memory` é uma engine dedicada (wiki Markdown versionada em Git, hooks de múltiplos harnesses, grafo/RRF, decaimento temporal e handoffs). Reimplementá-lo em Go quebraria a simplicidade do binário estático (`CGO_ENABLED=0`) e criaria divergência permanente.

### 4.2 Estratégia Progressiva em 3 Camadas (Ordem de Prioridade)

1. **Camada 1 — Host Doctor (`/api/doctor`) + Onboarding Guiado + `agy-gateway-kit` (`AGYGATEWAY-43`, `AGYGATEWAY-46`):**
   - Ao conectar num host Linux, macOS ou Windows, `GET /api/doctor` verifica `agy --version`, capacidades ACP, `agy mcp list`, plugins instalados, alcance de `ai-memory`, `ollama`, `whisper` e saúde de autenticação SSH.
   - Se `ai-memory` não estiver configurado, a PWA apresenta o cartão **"Recomendado: Memória Persistente"** com ações de 1 clique: conectar a um servidor `ai-memory` existente (executando `agy mcp add` + plugin de routing no host) ou ativar o sidecar do Gateway.
2. **Camada 2 — Sidecar Opt-In Oficial (`AGYGATEWAY-44`):**
   - Serviço opcional `ai-memory` em `compose.yaml` sob `profiles: ["memory"]` (mesmo padrão modular do `agy-cockpit`) + flag `--with-memory` em `scripts/install.sh` e `scripts/install-windows.ps1`.
3. **Camada 3 — Fallback Embarcado Zero-Setup em `gateway.db` (`AGYGATEWAY-45`):**
   - Tabelas `memory_notes` + `memory_notes_fts` (SQLite WAL + FTS5) expostas como `memory_search` / `memory_save` no `/mcp` e injetadas via `systemPrompt.append` para máquinas standalone sem Docker ou conversas no Ollama local.
   - **Regra de Não-Sobreposição:** quando um servidor `ai-memory` externo (ou sidecar ativo) é detectado no host, a memória leve embarcada cede prioridade automaticamente para evitar duplicidade ou conflito de contexto.

### 4.3 Fronteira de Privacidade: Plugin Público vs. Overlay Privado (`AGYGATEWAY-46`)
O Agent Plugin oficial `plugins/agy-gateway-kit/` (compatível com `agy plugin install` e `agy plugin validate --strict`, spec 1.1.0) contém **exclusivamente padrões genéricos e reutilizáveis**, sem qualquer dado pessoal do operador:

| Camada | Localização | Conteúdo Permitido |
| :--- | :--- | :--- |
| **Pública (Distribuível)** | `plugins/agy-gateway-kit/` no repositório | `plugin.json`, `mcp_config.json` com `${AGY_GATEWAY_URL}/mcp`, `hooks.json` 1.1.0 sanitizado (proteção genérica de `.env`/chaves e conservação de tokens), `rules/AGENTS.md` com YAML frontmatter `description:` (contrato de Outbox `${AGY_OUTBOX_DIR}`, grounding e HITL) e skills genéricas (`outbox-deliver`, `host-health`, `api-toolhub`). Validado no CI com Gitleaks + regex anti-vazamento. |
| **Privada (Local da Máquina)** | `~/.gemini/`, `AGENTS.md` pessoal e kit privado do operador | IPs da LAN, domínios pessoais, topologia específica do homelab, contas, regras acadêmicas/pessoais e chaves/ambientes privados. |

---

## 5. Fase 4 (`v1.4`) — Workspace Presets, Continuidade & Governança Modular

- **Perfis de Workspace (`AGYGATEWAY-47`):** tabela `workspace_profiles` em `gateway.db` + CRUD `/api/workspaces` unificando `host_id`, `cwd`, `additional_directories`, defaults de `model`/`effort`/`mode`/`sandbox` e manuais do Tool Hub ativos, integrando também o seletor Multi-Host ao `TerminalModal` / Cockpit.
- **Continuidade Cross-Device & Morning Briefing (`AGYGATEWAY-48`):** banner de handoffs pendentes (`ai-memory` quando presente ou `session/load` do ACP no mesmo host) para continuar no celular exatamente de onde parou no desktop, além do cron agendado *Morning Briefing* via Notifier / Aegys Bot.
- **Desacoplamento do Evolution Loop (`AGYGATEWAY-49`):** mudança de `ENABLE_EVOLUTION=false` por padrão e extração de `internal/evolution/` para `packages/evolution/`, eliminando sobreposição de memória durável com `ai-memory` e focando o módulo apenas em telemetria acionável (latência, erros recorrentes e sugestão de slash commands).

---

## 6. Invariantes de Segurança & Conformidade (Google Antigravity ToS)
1. **Execução Exclusiva via Binário Oficial (`agy`):** todas as melhorias de ACP, `agy usage --json`, `agy conversations compact` e `agy plugin` usam o CLI oficial instalado no host, sem extração de tokens OAuth nem proxy de modelo bruto.
2. **Modelo Estritamente Single-Account:** zero rotação automática de contas ou replay automático em `429 RESOURCE_EXHAUSTED`.
3. **Higiene de Segredos e Logs:** nenhum token, IP privado de produção ou credencial pode ser persistido em docs públicos, presets do plugin `agy-gateway-kit` ou prompts do LLM.
