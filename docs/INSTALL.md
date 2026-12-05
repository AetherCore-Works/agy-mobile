# Guia de Instalação Multiplataforma

O **AGY Mobile Gateway** é escrito em **Go** (`backend-go/`, binário único estático com a interface Svelte embarcada e SQLite puro em Go via `modernc.org/sqlite`) — **não requer Python, Node.js ou Go instalados** para quem baixar os executáveis prontos.

Modos de operação suportados (`GATEWAY_MODE`):
- **`standalone`:** Roda diretamente no mesmo PC/notebook Windows, Linux ou macOS onde o `agy` CLI (e/ou Ollama) está instalado.
- **`gateway`:** Roda 24/7 via Docker em um servidor/Raspberry Pi e controla sua workstation principal via SSH, SCP, WebSocket (`ttyd`) e Wake-on-LAN.
- **`ide-bridge`:** Modo experimental de fila em arquivos (`.agy-bridge/inbox/<job_id>.json` -> `outbox/<job_id>.json`) para integração via agente/extensão dentro da IDE.

---

## 0. Download Direto (Binários Prontos — Recomendado)

Baixe o executável pronto na página oficial de **[GitHub Releases (`v1.0.0`)](https://github.com/AetherCore-Works/agy-mobile/releases/latest)**:

| Sistema Operacional | Arquivo na Release |
| :--- | :--- |
| **Windows (64-bit x86_64)** | [`agy-gateway-windows-amd64.exe`](https://github.com/AetherCore-Works/agy-mobile/releases/download/v1.0.0/agy-gateway-windows-amd64.exe) |
| **Linux (PC x86_64)** | [`agy-gateway-linux-amd64`](https://github.com/AetherCore-Works/agy-mobile/releases/download/v1.0.0/agy-gateway-linux-amd64) |
| **Linux (ARM64 / Raspberry Pi)** | [`agy-gateway-linux-arm64`](https://github.com/AetherCore-Works/agy-mobile/releases/download/v1.0.0/agy-gateway-linux-arm64) |
| **macOS (Apple Silicon M1/M2/M3/M4)** | [`agy-gateway-darwin-arm64`](https://github.com/AetherCore-Works/agy-mobile/releases/download/v1.0.0/agy-gateway-darwin-arm64) |

---

## 1. Windows (Executável Pronto ou WSL2)

### Opção A: Executável Nativo (`agy-gateway-windows-amd64.exe`)
1. Certifique-se de que o **`agy` CLI** esteja instalado e autenticado na máquina.
2. Baixe [`agy-gateway-windows-amd64.exe`](https://github.com/AetherCore-Works/agy-mobile/releases/download/v1.0.0/agy-gateway-windows-amd64.exe).
3. No PowerShell, dentro da pasta do seu projeto/workspace:
```powershell
$env:GATEWAY_MODE = "standalone"
.\agy-gateway-windows-amd64.exe
# (Nota: no Windows sem --daemon ou AGY_HEADLESS=1, abre o painel TUI interativo; use --daemon para modo headless.)
```
4. Acesse no navegador ou celular (mesma rede/Tailscale): `http://<IP-DO-WINDOWS>:8088` (ou `http://localhost:8088`).

- **Dados / SQLite:** `%LOCALAPPDATA%\agy-gateway\data\gateway.db`
- **Inbox / Outbox:** `%USERPROFILE%\Documents\AGY-Gateway\inbox` e `outbox`
- **Sem janelas piscando:** processos filhos do `agy` são iniciados com `CREATE_NO_WINDOW` (`0x08000000`), mantendo tudo invisível em segundo plano.

### Opção B: Via WSL2 (Ubuntu no Windows)
1. Abra seu terminal Ubuntu no WSL2 com o `agy` CLI autenticado dentro do WSL2.
2. Siga os passos da seção **Linux & macOS** abaixo.

---

## 2. Linux & macOS (Binário Pronto ou Compilando do Código)

### Pré-requisitos
- **Google Antigravity CLI (`agy`)** instalado e autenticado (`agy auth login` ou sessão ativa).

### Usando o binário pronto
```bash
# Exemplo Linux x86_64 (ajuste a URL se for linux-arm64 ou darwin-arm64)
curl -L -o agy-gateway https://github.com/AetherCore-Works/agy-mobile/releases/download/v1.0.0/agy-gateway-linux-amd64
chmod +x agy-gateway

GATEWAY_MODE=standalone ./agy-gateway
```

### Ou compilando a partir do código-fonte (requer Go 1.26+)
```bash
git clone https://github.com/AetherCore-Works/agy-mobile.git
cd agy-mobile-gateway/backend-go

go build -ldflags="-s -w" -o agy-gateway ./cmd/agy-gateway
GATEWAY_MODE=standalone ./agy-gateway
```

### Onde ficam os dados?
- **Linux:** `~/.local/share/agy-gateway/` (SQLite) | `~/agy-inbox` e `~/agy-outbox`
- **macOS:** `~/Library/Application Support/agy-gateway/` | `~/agy-inbox` e `~/agy-outbox`

### Acessando do celular em 10 segundos (Quick Tunnel ou Tailscale)
```bash
cloudflared tunnel --url http://localhost:8088
```
Abra o link `https://*.trycloudflare.com` gerado diretamente no navegador do celular (ou acesse direto via IP do Tailscale `http://<tailscale-ip>:8088`).

---

## 3. Para quem usa apenas a IDE Antigravity no Windows (sem usar IA no terminal)

> **Transparência técnica:** O código deste repositório é **100% open source** — qualquer pessoa pode auditar `backend-go/` e `frontend/` para confirmar que todas as conversas e arquivos ficam apenas no banco SQLite local da própria máquina.

Se um colega usa **apenas a interface gráfica da IDE Antigravity no Windows** e não costuma digitar prompts no terminal, há um detalhe arquitetural importante:

**Uma IDE gráfica ociosa na janela não possui um endpoint HTTP nativo esperando prompts externos.** Por isso existem duas formas reais de operar:

### Caminho 1 (Recomendado e pronto hoje): Baixar o `.exe` + ter o `agy` CLI no mesmo Windows da IDE
Mesmo que o colega nunca digite comandos no terminal para trabalhar no dia a dia:
1. Instale o **`agy` CLI** no Windows e faça login com a mesma conta Google usada na IDE Antigravity.
2. Baixe o [`agy-gateway-windows-amd64.exe`](https://github.com/AetherCore-Works/agy-mobile/releases/download/v1.0.0/agy-gateway-windows-amd64.exe) e execute-o com `$env:GATEWAY_MODE = "standalone"` na pasta do workspace aberto na IDE.
3. Pelo celular, o colega envia o pedido na interface web (`http://<IP>:8088`).
4. O gateway dispara o `agy` em segundo plano (`CREATE_NO_WINDOW`, sem abrir janela preta) editando os arquivos do projeto diretamente — **a IDE aberta no Windows reflete as alterações dos arquivos na hora**.

### Caminho 2 (Experimental / Extensível): Modo `GATEWAY_MODE=ide-bridge`
O backend Go também implementa o protocolo de fila local em `backend-go/internal/jobs/ide_bridge.go`:
```powershell
$env:GATEWAY_MODE = "ide-bridge"
$env:IDE_BRIDGE_DIR = "$PWD\.agy-bridge"
$env:IDE_BRIDGE_TIMEOUT_SEC = "300"
.\agy-gateway-windows-amd64.exe
# (Nota: no Windows sem --daemon ou AGY_HEADLESS=1, abre o painel TUI interativo; use --daemon para modo headless.)
```
Como funciona:
1. Ao enviar um prompt pelo celular, o gateway grava `.agy-bridge/inbox/<job_id>.json` contendo `{ "job_id", "conversation_id", "prompt", "model", "permission_mode", "created_at" }`.
2. Um agente, extensão ou watcher ativo **dentro da IDE** lê o arquivo em `inbox/`, processa no contexto da IDE e grava a resposta em `.agy-bridge/outbox/<job_id>.json` (`{ "response": "...", "conversation_id": "..." }` ou `"error"`).
3. O gateway detecta a resposta em `outbox/` e transmite via SSE para o celular em tempo real.

*(Observação: o Caminho 2 exige que exista um watcher/extensão rodando dentro da IDE para consumir `.agy-bridge/inbox/`; sem esse componente na IDE, o job atinge o timeout configurado.)*

---

## 4. Linux / Raspberry Pi 24/7 (Modo Gateway Docker)

Ideal para manter um servidor pequeno (Raspberry Pi `aarch64` ou `x86_64`) sempre online com Wake-on-LAN, Terminal Web (`ttyd`), Watchdog e Cloudflare Access / Tailscale:

```bash
git clone https://github.com/AetherCore-Works/agy-mobile.git /opt/stacks/agy-gateway
cd /opt/stacks/agy-gateway

mkdir -p ssh data
ssh-keygen -t ed25519 -f ssh/id_ed25519 -N "" -C "agy-gateway"
chmod 600 ssh/id_ed25519
cat ssh/id_ed25519.pub | ssh usuario@ip-do-pc "mkdir -p ~/.ssh && cat >> ~/.ssh/authorized_keys"

docker compose up -d --build
```
O `Dockerfile` padrão faz *multi-stage build* em Go (`golang:bookworm` -> `debian:bookworm-slim`) mantendo `./data:/data` e `./ssh:/root/.ssh:ro` persistentes fora do container.

---

## 5. Mods Opcionais (Whisper STT, ntfy, ai-memory, Ollama)

Variáveis de ambiente reconhecidas pelo `agy-gateway` (podem ser passadas via ambiente ou arquivo `.env` no mesmo diretório):
- **Whisper (`POST /api/transcribe`):** defina `ENABLE_WHISPER=true` e `WHISPER_URL=http://127.0.0.1:8000` (apontando para um servidor compatível com `/v1/audio/transcriptions`, como `faster-whisper-server` / `speaches`). Quando ativo, o botão de microfone na PWA entra em modo **Voz (PTT)** (*hold-to-talk* `>= 260ms`).
- **Retenção & Limpeza TTL:** `RETENTION_DAYS=30`, `BRAIN_BACKUP_MAX_MB=512`, `AGY_BRAIN_DIR` e `BRAIN_BACKUPS_DIR` controlam a limpeza automática de backups e logs antigos (também repassados pelo `compose.yaml`).
- **Ollama Local:** `ENABLE_OLLAMA=true` (padrão) e `OLLAMA_URL=http://127.0.0.1:11434`.
- **Loop de Evolução Contínua (`AGYGATEWAY-23`):** `ENABLE_EVOLUTION=true` (padrão), `EVOLUTION_CRON="0 3 * * *"`, `OLLAMA_WORKER_BIN=ollama-worker`, `EVOLUTION_FASTPATH_MIN_HITS=3` e `AI_MEMORY_SERVER_URL=http://192.0.2.10:49374/mcp` (MCP `ai-memory` opcional para `memory_consolidate` / `memory_auto_improve`).
- **Notificações Push (`ntfy`):** `ENABLE_NTFY=true` e `NTFY_TOPIC=<seu-topico>`.
- **Wake-on-LAN / Terminal / Watchdog:** `ENABLE_WOL`, `WOL_MAC`, `ENABLE_TERMINAL`, `ENABLE_WATCHDOG`, `ENABLE_TELEMETRY`.
- **Cockpit (`packages/cockpit`, opcional fora do Core):** painel vivo com gráficos SVG (VRAM, GPU Temp, CPU, RAM), top processos, controle Docker (`start/stop/logs`) e ações de energia protegidas. Rode `packages/cockpit/cmd/agy-cockpit` na workstation e habilite no Gateway com `ENABLE_COCKPIT=true` + `COCKPIT_URL=http://127.0.0.1:8099` (ou `--profile cockpit` no Docker Compose). Veja [packages/cockpit/README.md](../packages/cockpit/README.md).
- **Memória Persistente `ai-memory` (Sidecar Opt-In):** ative com `docker compose --profile memory up -d` (ou passe `--with-memory` no `scripts/install.sh` / `-WithMemory` no `scripts/install-windows.ps1`) e conecte com 1 clique pelo **Host Doctor** na PWA. Sem `ai-memory` externo, o Gateway ativa automaticamente o fallback leve em SQLite FTS5 (`gateway.db`) sem sobreposição.

---

## 6. Configuração de `.env`, Webhooks (Aegys Bot), Modos ao Abrir e Problemas Comuns

### 6.1 Como preencher o `.env`

1. **Onde fica o arquivo `.env`:**
   - **Windows (instalado via `scripts/install-windows.ps1`):** `%LOCALAPPDATA%\agy-gateway\.env`
   - **Linux:** `~/.config/agy-gateway/.env`
   - **macOS:** `~/Library/Application Support/agy-gateway/.env`
   - **Desenvolvimento local / Docker:** `.env` na raiz do repositório (nunca commite arquivos `.env` reais — o `.gitignore` já os ignora).

2. **Ordem de prioridade ao carregar (`backend-go/internal/config/config.go`):**
   Quando `DATA_DIR` não está forçado no ambiente, o Gateway carrega o primeiro valor definido na ordem abaixo (sem sobrescrever chaves já carregadas antes):
   1. `./.env` (pasta atual / `WorkingDirectory`)
   2. `../.env`
   3. `<pasta do executável>/.env`
   4. `%LOCALAPPDATA%\agy-gateway\.env` (ou `~/.config/agy-gateway/.env` / `~/Library/Application Support/agy-gateway/.env`)
   5. `<DataDir>/.env`

3. **Exemplo mínimo para Windows local + integração com Aegys Bot:**
   ```env
   GATEWAY_MODE=standalone
   PORT=8088
   ENABLE_TERMINAL=true
   ENABLE_TELEMETRY=true
   ENABLE_COCKPIT=true
   ENABLE_OLLAMA=true
   COCKPIT_ADDR=127.0.0.1:8099
   COCKPIT_URL=http://127.0.0.1:8099
   COCKPIT_ALLOW_POWER=false
   TTYD_WS_URL=ws://127.0.0.1:7681/terminal/ws
   AGY_BIN=agy
   AGY_WORKSPACE=C:\AGY-PROJECT\agy-mobile-gateway

   # Webhooks para o Aegys Bot chamar POST /api/webhook/prompt
   ENABLE_WEBHOOKS=true
   WEBHOOK_SECRET=<gere-um-token-aleatorio-forte>

   # Opcional: push de alertas do AGY Gateway -> Aegys Bot
   # AEGYS_NOTIFY_URL=http://127.0.0.1:8090/api/v1/notify
   # AEGYS_NOTIFY_TOKEN=<mesmo-AEGYS_API_SECRET-do-aegys-bot>
   # AEGYS_NOTIFY_TARGETS=discord:<id>,whatsapp:<numero>
   ```
   - Pelo instalador automático, você pode gerar isso diretamente com:
     - Windows: `.\scripts\install-windows.ps1 -WithWebhooks`
     - Linux/macOS: `./scripts/install.sh --with-webhooks`
   - **No `.env` do Aegys Bot**, aponte para o Gateway com exatamente o mesmo secret:
     ```env
     AI_BACKEND=agy-gateway
     AGY_GATEWAY_URL=http://127.0.0.1:8088
     AGY_GATEWAY_SECRET=<mesmo-valor-de-WEBHOOK_SECRET>
     ```
   - No Docker Compose / Raspberry Pi (`compose.yaml`), basta preencher `ENABLE_WEBHOOKS`, `WEBHOOK_SECRET` e (opcionalmente) `AEGYS_NOTIFY_*` no `.env` da stack e subir com `docker compose up -d --build`.

### 6.2 Painel no Terminal vs Modo Silencioso (`launch-mode.json`)

- **Na 1ª execução:** se `launch-mode.json` (`<DataDir>/launch-mode.json`) ainda não existir, o aplicativo abre o painel interativo no terminal com todas as opções (`[1]..[9]`, `[B]`, `[Q]`).
- **Para trocar pelo Terminal:**
  - Pressione **`[9]`** para alternar o modo ao abrir entre **`PAINEL TERMINAL`** e **`SILENCIOSO`** (já atualiza os atalhos `AGY.lnk` / `.desktop` / `.command`).
  - Pressione **`[B]`** para manter o gateway e os sidecars em segundo plano, abrir o navegador e fechar apenas a janela do terminal (`[Q]` desliga os serviços).
- **Para trocar pelo Painel Web:** acesse o menu lateral → aba **Configurações** → **Ao Abrir o AGY (Desktop)** e escolha **Painel no Terminal** ou **Modo Silencioso**.
- **Atalhos/flags úteis:** `--panel` força a abertura do painel no terminal mesmo quando configurado em modo silencioso; `--daemon` sobe apenas em segundo plano headless.

### 6.3 Rodar Produção (`:8088`) e Local Dev (`:8089`) ao mesmo tempo

Se você já mantém o AGY instalado rodando na porta `:8088` (produção local para celular + Aegys Bot) e quer testar alterações do repositório em paralelo:
```powershell
$devBase = Join-Path $env:LOCALAPPDATA "agy-gateway-local-dev"
New-Item -ItemType Directory -Force -Path (Join-Path $devBase "data"), (Join-Path $devBase "cache") | Out-Null
$env:PORT = "8089"
$env:ENABLE_TERMINAL = "false"
$env:ENABLE_COCKPIT = "false"
$env:DATA_DIR = Join-Path $devBase "data"
$env:CACHE_DIR = Join-Path $devBase "cache"
.\backend-go\agy-gateway.exe --daemon
```
Isso evita colisão de portas (`8088`, `8099`, `7681`) e evita que duas instâncias abram o mesmo `gateway.db` disparando crons/automações em duplicidade.

### 6.4 Problemas comuns e como resolver

| Sintoma | Causa | Solução |
| :--- | :--- | :--- |
| `401 Token Bearer inválido` em `POST /api/webhook/prompt` | `WEBHOOK_SECRET` vazio no AGY ou diferente de `AGY_GATEWAY_SECRET` no Aegys Bot (`VerifyBearer` bloqueia secret vazio). | Defina um `WEBHOOK_SECRET` não vazio no `.env` do AGY, copie o mesmo valor para `AGY_GATEWAY_SECRET` no `.env` do Aegys Bot e reinicie os dois. |
| `403 Webhooks desativados (ENABLE_WEBHOOKS=false)` | `ENABLE_WEBHOOKS=true` ausente ou outro `.env` com maior prioridade sobrescreveu. | Verifique `./.env` na pasta de trabalho e `%LOCALAPPDATA%\agy-gateway\.env`, garantindo `ENABLE_WEBHOOKS=true` em ambos e reinicie o Gateway. |
| Variáveis do `.env` ignoradas no Docker (`compose.yaml`) | O serviço `agy-gateway` precisa declarar as variáveis em `environment:`. | Use um `compose.yaml` atualizado com `ENABLE_WEBHOOKS`, `WEBHOOK_SECRET` e `AEGYS_NOTIFY_*` e rode `docker compose up -d --build`. |
| Mudou `PORT` ou vars no `AppData`, mas o atalho usa outro valor | O atalho inicia com `WorkingDirectory` no repositório, onde `./.env` tem prioridade sobre `%LOCALAPPDATA%\agy-gateway\.env`. | Mantenha `./.env` sincronizado com `%LOCALAPPDATA%\agy-gateway\.env` ou remova `./.env` se quiser usar só o `AppData`. |
| Atalho em `C:\ProgramData\Microsoft\Windows\Start Menu\AGY.lnk` não atualiza | Sem permissão de Administrador, o script atualiza apenas os atalhos do usuário (Desktop + Menu Iniciar do usuário). | Abra os atalhos da Área de Trabalho / Menu Iniciar do usuário, ou execute a sincronização como Administrador uma vez. |
| Duas instâncias locais falham na porta `:8088` ou duplicam crons | Mesma `PORT` (`8088`) ou mesmo `DATA_DIR` (`gateway.db`). | Use `PORT=8089`, `ENABLE_TERMINAL=false`, `ENABLE_COCKPIT=false` e `DATA_DIR`/`CACHE_DIR` separados para a instância de desenvolvimento. |
