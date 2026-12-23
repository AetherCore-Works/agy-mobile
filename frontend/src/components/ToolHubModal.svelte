<script lang="ts">
  import { fade, fly } from "svelte/transition";
  import { cubicOut } from "svelte/easing";
  import Icon from "./Icon.svelte";
  import { Button } from "../lib/components/ui/button/index.js";
  import { Card } from "../lib/components/ui/card/index.js";
  import { Badge } from "../lib/components/ui/badge/index.js";
  import { Input } from "../lib/components/ui/input/index.js";
  import { Textarea } from "../lib/components/ui/textarea/index.js";
  import {
    callToolHubTool,
    deleteToolHubManual,
    deleteToolHubMCPServer,
    deleteToolHubSecret,
    fetchToolHubApprovals,
    fetchToolHubAudit,
    fetchToolHubManuals,
    fetchToolHubMCPServers,
    fetchToolHubSecrets,
    fetchToolHubSummary,
    fetchToolHubTemplates,
    importToolHubOpenAPI,
    installToolHubTemplate,
    respondToolHubApproval,
    saveToolHubManual,
    saveToolHubMCPServer,
    saveToolHubSecret,
    searchToolHubTools,
    type ToolHubAuditEntry,
    type ToolHubManual,
    type ToolHubMCPServer,
    type ToolHubPendingApproval,
    type ToolHubSecretMeta,
    type ToolHubSummary,
    type ToolHubTemplateSummary,
    type ToolHubToolDef,
    type ToolHubToolSearchResult,
  } from "../lib/api";

  let { open = $bindable(false) }: { open: boolean } = $props();

  type TabId = "manuals" | "test" | "mcp" | "audit";
  let activeTab = $state<TabId>("manuals");
  let loading = $state(false);
  let errorMsg = $state("");
  let statusMsg = $state("");

  let summary = $state<ToolHubSummary | null>(null);
  let manuals = $state<ToolHubManual[]>([]);
  let templates = $state<ToolHubTemplateSummary[]>([]);
  let tools = $state<ToolHubToolSearchResult[]>([]);
  let approvals = $state<ToolHubPendingApproval[]>([]);
  let secrets = $state<ToolHubSecretMeta[]>([]);
  let vaultEnabled = $state(false);
  let mcpServers = $state<ToolHubMCPServer[]>([]);
  let audit = $state<ToolHubAuditEntry[]>([]);

  // OpenAPI import & Manuals UX state
  let importOpen = $state(false);
  let importName = $state("");
  let importBaseURL = $state("");
  let importSpec = $state("");
  let guideOpen = $state(false);
  let manualFilter = $state<"all" | "ready" | "pending">("all");
  let expandedManualId = $state<string | null>(null);
  let editingBaseUrlId = $state<string | null>(null);
  let editingBaseUrlValue = $state("");
  let savingBaseUrl = $state(false);
  let installingBatch = $state(false);

  // Tool test state
  let toolQuery = $state("");
  let testManualFilter = $state("all");
  let selectedTool = $state<ToolHubToolSearchResult | null>(null);
  let toolArgsJSON = $state("{}");
  let toolOutput = $state("");
  let callingTool = $state(false);
  let confirmMutating = $state(false);

  // Audit filter state
  let auditFilter = $state<"all" | "ok" | "issues">("all");

  // Secret vault write-only state
  let secretKey = $state("");
  let secretValue = $state("");

  // MCP server registry state
  let mcpName = $state("");
  let mcpTransport = $state<"http" | "stdio">("http");
  let mcpTarget = $state("");
  let mcpNotes = $state("");

  let mcpEndpointURL = $derived(
    typeof window !== "undefined" ? `${window.location.origin}/mcp` : "/mcp",
  );
  let agyMCPCommand = $derived(`agy mcp add --type http agy-toolhub ${mcpEndpointURL}`);

  let installedTemplateNames = $derived(
    new Set(manuals.map((m) => m.name.toLowerCase())),
  );
  let pendingTemplates = $derived(
    templates.filter((t) => !installedTemplateNames.has(t.name.toLowerCase())),
  );
  let readyManualCount = $derived(manuals.filter((m) => m.configured).length);
  let pendingManualCount = $derived(manuals.filter((m) => !m.configured).length);
  let filteredManuals = $derived(
    manuals.filter((m) => {
      if (manualFilter === "ready") return m.configured;
      if (manualFilter === "pending") return !m.configured;
      return true;
    }),
  );
  let filteredTools = $derived(
    testManualFilter === "all"
      ? tools
      : tools.filter((t) => t.manual.toLowerCase() === testManualFilter.toLowerCase()),
  );
  let storedSecretNames = $derived(new Set(secrets.map((s) => s.key_name.toUpperCase())));
  let missingSecretKeys = $derived.by(() => {
    const found = new Set<string>();
    for (const m of manuals) {
      for (const item of m.missing_env ?? []) {
        if (item.startsWith("SECRET:")) {
          const key = item.slice("SECRET:".length).trim();
          if (key && !storedSecretNames.has(key.toUpperCase())) {
            found.add(key);
          }
        }
      }
    }
    return Array.from(found).sort();
  });
  let filteredAudit = $derived(
    audit.filter((a) => {
      if (auditFilter === "ok") return a.status === "ok";
      if (auditFilter === "issues") return a.status !== "ok";
      return true;
    }),
  );

  async function loadAll() {
    loading = true;
    errorMsg = "";
    try {
      const [s, m, t, ts, ap, sec, mcps, au] = await Promise.all([
        fetchToolHubSummary(),
        fetchToolHubManuals(),
        fetchToolHubTemplates(),
        searchToolHubTools(toolQuery),
        fetchToolHubApprovals(),
        fetchToolHubSecrets(),
        fetchToolHubMCPServers(),
        fetchToolHubAudit(40),
      ]);
      summary = s;
      manuals = m;
      templates = t;
      tools = ts;
      approvals = ap;
      vaultEnabled = sec.vault_enabled;
      secrets = sec.keys;
      mcpServers = mcps;
      audit = au;
    } catch (e: any) {
      errorMsg = e?.message || "Erro ao carregar Tool Hub";
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    if (!open) return;
    void loadAll();
    const timer = setInterval(() => {
      void fetchToolHubApprovals()
        .then((ap) => {
          approvals = ap;
        })
        .catch(() => {});
    }, 2500);
    return () => clearInterval(timer);
  });

  async function handleInstallTemplate(name: string) {
    errorMsg = "";
    statusMsg = "";
    try {
      await installToolHubTemplate(name);
      statusMsg = `Template "${name}" instalado.`;
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao instalar template";
    }
  }

  async function handleInstallPendingTemplates() {
    if (pendingTemplates.length === 0) return;
    installingBatch = true;
    errorMsg = "";
    statusMsg = "";
    try {
      const names = pendingTemplates.map((t) => t.name);
      for (const name of names) {
        await installToolHubTemplate(name);
      }
      statusMsg = `${names.length} template(s) instalado(s): ${names.join(", ")}.`;
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao instalar templates pendentes";
    } finally {
      installingBatch = false;
    }
  }

  function startEditBaseUrl(m: ToolHubManual) {
    editingBaseUrlId = m.id;
    const current = m.manual?.base_url || "";
    editingBaseUrlValue = current.startsWith("${") ? "https://" : current;
  }

  async function saveEditBaseUrl(m: ToolHubManual) {
    const nextUrl = editingBaseUrlValue.trim();
    if (!nextUrl) {
      errorMsg = "Informe uma Base URL válida (http:// ou https://).";
      return;
    }
    savingBaseUrl = true;
    errorMsg = "";
    statusMsg = "";
    try {
      await saveToolHubManual({
        id: m.id,
        enabled: m.enabled,
        source: m.source,
        manual: { ...m.manual, base_url: nextUrl },
      });
      editingBaseUrlId = null;
      editingBaseUrlValue = "";
      statusMsg = `Base URL de "${m.name}" atualizada.`;
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao atualizar Base URL";
    } finally {
      savingBaseUrl = false;
    }
  }

  function jumpToSecret(keyName: string) {
    secretKey = keyName;
    activeTab = "mcp";
    errorMsg = "";
    statusMsg = `Chave "${keyName}" preenchida no cofre. Cole o valor secreto e salve.`;
  }

  function findToolDef(tool: ToolHubToolSearchResult): ToolHubToolDef | undefined {
    const m = manuals.find((item) => item.name.toLowerCase() === tool.manual.toLowerCase());
    return m?.manual?.tools?.find((t) => t.name === tool.name);
  }

  function buildToolArgsSkeleton(tool: ToolHubToolSearchResult): string {
    const def = findToolDef(tool);
    const skeleton: Record<string, any> = {};
    const pathMatches = tool.path.matchAll(/\{([^}]+)\}/g);
    for (const match of pathMatches) {
      if (match[1]) skeleton[match[1]] = "";
    }
    if (def?.query_params) {
      for (const qp of def.query_params) {
        if (!(qp in skeleton)) skeleton[qp] = "";
      }
    }
    const props = def?.body_schema?.properties;
    if (props && typeof props === "object") {
      for (const [key, schema] of Object.entries(props)) {
        if (key in skeleton) continue;
        const propType = (schema as Record<string, any>)?.type;
        if (propType === "integer" || propType === "number") skeleton[key] = 0;
        else if (propType === "boolean") skeleton[key] = false;
        else if (propType === "array") skeleton[key] = [];
        else if (propType === "object") skeleton[key] = {};
        else skeleton[key] = "";
      }
    }
    return Object.keys(skeleton).length > 0 ? JSON.stringify(skeleton, null, 2) : "{}";
  }

  function formatToolArgsJSON() {
    errorMsg = "";
    try {
      const parsed = toolArgsJSON.trim() ? JSON.parse(toolArgsJSON) : {};
      toolArgsJSON = JSON.stringify(parsed, null, 2);
    } catch {
      errorMsg = "JSON de argumentos inválido para formatar.";
    }
  }

  async function handleDeleteManual(id: string) {
    errorMsg = "";
    try {
      await deleteToolHubManual(id);
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao excluir manual";
    }
  }

  async function handleImportOpenAPI() {
    errorMsg = "";
    statusMsg = "";
    try {
      const saved = await importToolHubOpenAPI(importName, importBaseURL, importSpec);
      statusMsg = `OpenAPI "${saved.name}" importado (${saved.tool_count} tools).`;
      importOpen = false;
      importName = "";
      importBaseURL = "";
      importSpec = "";
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao importar OpenAPI";
    }
  }

  async function handleRunTool(preApproved = false) {
    if (!selectedTool) return;
    if (selectedTool.requires_approval && !preApproved) {
      confirmMutating = true;
      return;
    }
    confirmMutating = false;
    callingTool = true;
    errorMsg = "";
    toolOutput = "";
    try {
      const parsed = toolArgsJSON.trim() ? JSON.parse(toolArgsJSON) : {};
      const res = await callToolHubTool(selectedTool.name, parsed, true);
      toolOutput = `HTTP ${res.http_status} (${res.duration_ms}ms) -> ${res.target_url}\n\n${res.body}`;
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao executar tool";
    } finally {
      callingTool = false;
    }
  }

  async function handleApproval(id: string, approved: boolean) {
    errorMsg = "";
    try {
      await respondToolHubApproval(id, approved);
      statusMsg = approved ? "Aprovação enviada." : "Ação recusada.";
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao responder aprovação";
    }
  }

  async function handleSaveSecret() {
    if (!secretKey.trim() || !secretValue.trim()) return;
    errorMsg = "";
    statusMsg = "";
    try {
      await saveToolHubSecret(secretKey.trim(), secretValue);
      statusMsg = `Segredo "${secretKey.trim()}" criptografado no cofre.`;
      secretKey = "";
      secretValue = "";
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao salvar segredo";
    }
  }

  async function handleDeleteSecret(k: string) {
    errorMsg = "";
    try {
      await deleteToolHubSecret(k);
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao remover segredo";
    }
  }

  async function handleSaveMCPServer() {
    if (!mcpName.trim() || !mcpTarget.trim()) return;
    errorMsg = "";
    try {
      await saveToolHubMCPServer({
        name: mcpName.trim(),
        transport: mcpTransport,
        url: mcpTransport === "http" ? mcpTarget.trim() : "",
        command: mcpTransport === "stdio" ? mcpTarget.trim() : "",
        enabled: true,
        notes: mcpNotes.trim(),
      });
      mcpName = "";
      mcpTarget = "";
      mcpNotes = "";
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao salvar servidor MCP";
    }
  }

  async function handleDeleteMCPServer(id: string) {
    errorMsg = "";
    try {
      await deleteToolHubMCPServer(id);
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao remover servidor MCP";
    }
  }

  async function copyMCPCmd() {
    await navigator.clipboard.writeText(agyMCPCommand).catch(() => {});
    statusMsg = "Comando agy mcp add copiado.";
  }
</script>

{#if open}
  <div
    transition:fade={{ duration: 150 }}
    class="fixed inset-0 z-50 bg-black/75 backdrop-blur-sm flex items-end sm:items-center justify-center p-0 sm:p-4 max-w-full overflow-x-hidden"
    role="dialog"
    aria-modal="true"
  >
    <div
      transition:fly={{ y: 24, duration: 200, easing: cubicOut }}
      class="w-full sm:max-w-2xl max-h-[92dvh] bg-[var(--bg-elevated)] border border-[var(--border-subtle)] rounded-t-2xl sm:rounded-2xl flex flex-col overflow-hidden shadow-2xl"
    >
      <!-- Header -->
      <div class="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 shrink-0">
        <div class="flex items-center gap-2 min-w-0">
          <Icon name="plug" size={18} class="text-[var(--accent-fg)] shrink-0" />
          <div class="min-w-0">
            <h2 class="text-sm font-bold text-[var(--text-primary)] truncate">
              Tool Hub Central (UTCP / MCP)
            </h2>
            {#if summary}
              <p class="text-[11px] text-[var(--text-muted)] truncate">
                {summary.manual_count} manuais • {summary.tool_count} tools • {summary.pending_approvals} pendentes
              </p>
            {/if}
          </div>
        </div>
        <Button size="sm" variant="ghost" onclick={() => (open = false)}>
          <Icon name="close" size={16} />
        </Button>
      </div>

      <!-- Tabs -->
      <div class="px-3 pt-2 border-b border-[var(--border-subtle)] flex items-center gap-1 overflow-x-auto shrink-0">
        {#each [
          { id: "manuals", label: "Manuais" },
          { id: "test", label: `Testar${approvals.length ? ` (${approvals.length})` : ""}` },
          { id: "mcp", label: "MCP & Cofre" },
          { id: "audit", label: "Auditoria" },
        ] as tab (tab.id)}
          <button
            type="button"
            onclick={() => (activeTab = tab.id as TabId)}
            class="px-3 py-1.5 text-xs font-semibold rounded-t-lg border-b-2 whitespace-nowrap transition-colors {activeTab === tab.id
              ? 'border-[var(--accent)] text-[var(--accent-fg)] bg-[var(--accent-soft)]'
              : 'border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
          >
            {tab.label}
          </button>
        {/each}
      </div>

      <!-- Body -->
      <div class="flex-1 overflow-y-auto p-4 space-y-3 text-xs">
        {#if approvals.length > 0 && activeTab !== "test"}
          <div class="p-2.5 rounded-xl bg-amber-500/15 border border-amber-500/40 flex items-center justify-between gap-2">
            <span class="text-amber-400 font-semibold text-[11px]">
              {approvals.length} aprovação(ões) HITL aguardando decisão
            </span>
            <Button size="xs" variant="outline" onclick={() => (activeTab = "test")}>
              Revisar agora
            </Button>
          </div>
        {/if}
        {#if errorMsg}
          <div class="p-2.5 rounded-xl bg-destructive/15 border border-destructive/40 text-destructive text-[11px]">
            {errorMsg}
          </div>
        {/if}
        {#if statusMsg}
          <div class="p-2.5 rounded-xl bg-emerald-500/15 border border-emerald-500/40 text-emerald-400 text-[11px]">
            {statusMsg}
          </div>
        {/if}

        {#if activeTab === "manuals"}
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-semibold text-[var(--text-primary)]">Manuais Registrados</span>
            <div class="flex items-center gap-1.5 flex-wrap">
              <Button size="sm" variant="ghost" onclick={() => (guideOpen = !guideOpen)}>
                <Icon name={guideOpen ? "chevron-up" : "chevron-down"} size={14} />
                <span>Como configurar</span>
              </Button>
              <Button size="sm" variant="outline" onclick={() => (importOpen = !importOpen)}>
                <Icon name="file-code" size={14} />
                <span>Importar OpenAPI</span>
              </Button>
            </div>
          </div>

          {#if guideOpen}
            <Card class="p-3 space-y-2 border-[var(--border-subtle)] bg-[var(--bg-input)]/60">
              <div class="flex items-center justify-between gap-2">
                <span class="font-semibold text-[var(--text-primary)]">Guia rápido (3 passos)</span>
                <button type="button" onclick={() => (guideOpen = false)} class="text-[10px] text-[var(--text-muted)] hover:text-[var(--text-primary)]">Fechar</button>
              </div>
              <ol class="list-decimal list-inside space-y-1 text-[11px] text-[var(--text-muted)]">
                <li>
                  <strong class="text-[var(--text-primary)]">Instalar template</strong> abaixo (todos usam lazy-loading via 3 meta-tools MCP: sem inflar o contexto).
                </li>
                <li>
                  <strong class="text-[var(--text-primary)]">Definir Base URL</strong> direto no card (botão <em>Base URL</em>) ou via variável <code class="font-mono text-[10px]">*_BASE_URL</code>. Para IPs da LAN, libere em <code class="font-mono text-[10px]">TOOLHUB_LAN_ALLOWLIST</code>.
                </li>
                <li>
                  <strong class="text-[var(--text-primary)]">Salvar segredos</strong> <code class="font-mono text-[10px]">$&#123;SECRET:...&#125;</code> na aba <em>MCP &amp; Cofre</em> (AES-256-GCM write-only) e validar na aba <em>Testar</em>.
                </li>
              </ol>
              {#if summary?.lan_allowlist && summary.lan_allowlist.length > 0}
                <p class="text-[10px] text-[var(--text-muted)] font-mono truncate">
                  LAN allowlist ativa: {summary.lan_allowlist.join(", ")}
                </p>
              {/if}
            </Card>
          {/if}

          {#if importOpen}
            <Card class="p-3 space-y-2 border-[var(--border-subtle)]">
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <Input bind:value={importName} placeholder="Nome do serviço (opcional)" class="text-xs" />
                <Input bind:value={importBaseURL} placeholder="Base URL override (opcional)" class="text-xs" />
              </div>
              <Textarea bind:value={importSpec} rows={4} placeholder="Cole aqui o JSON OpenAPI 3.x / Swagger 2.0..." class="text-xs font-mono" />
              <div class="flex justify-end gap-2">
                <Button size="sm" variant="ghost" onclick={() => (importOpen = false)}>Cancelar</Button>
                <Button size="sm" onclick={handleImportOpenAPI}>Importar JSON</Button>
              </div>
            </Card>
          {/if}

          {#if manuals.length > 0}
            <div class="flex items-center gap-1.5 flex-wrap">
              {#each [
                { id: "all", label: `Todos (${manuals.length})` },
                { id: "ready", label: `Prontos (${readyManualCount})` },
                { id: "pending", label: `Pendentes (${pendingManualCount})` },
              ] as f (f.id)}
                <button
                  type="button"
                  onclick={() => (manualFilter = f.id as "all" | "ready" | "pending")}
                  class="px-2.5 py-1 rounded-lg border text-[11px] font-medium transition-colors {manualFilter === f.id
                    ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--accent-fg)]'
                    : 'border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
                >
                  {f.label}
                </button>
              {/each}
            </div>
          {/if}

          {#if manuals.length === 0}
            <p class="text-[var(--text-muted)] py-2">Nenhum manual instalado ainda. Use um template abaixo.</p>
          {:else if filteredManuals.length === 0}
            <p class="text-[var(--text-muted)] py-2">Nenhum manual neste filtro.</p>
          {:else}
            <div class="space-y-2">
              {#each filteredManuals as m (m.id)}
                <Card class="p-3 border-[var(--border-subtle)] space-y-2">
                  <div class="flex items-start justify-between gap-2">
                    <div class="min-w-0 space-y-1 flex-1">
                      <div class="flex items-center gap-1.5 flex-wrap">
                        <span class="font-bold text-[var(--text-primary)]">{m.name}</span>
                        <Badge variant="outline" size="xs">{m.tool_count} tools</Badge>
                        <Badge variant={m.configured ? "emerald" : "amber"} size="xs">
                          {m.configured ? "Pronto" : "Falta ENV/Segredo"}
                        </Badge>
                      </div>
                      <p class="text-[11px] text-[var(--text-muted)] truncate">{m.description || m.manual.base_url}</p>
                      <p class="text-[10px] text-[var(--text-muted)] font-mono truncate">{m.manual.base_url}</p>
                      {#if m.missing_env && m.missing_env.length > 0}
                        <div class="flex items-center gap-1 flex-wrap pt-0.5">
                          <span class="text-[10px] text-amber-400">Ausentes:</span>
                          {#each m.missing_env as miss (miss)}
                            {#if miss.startsWith("SECRET:")}
                              <button
                                type="button"
                                onclick={() => jumpToSecret(miss.slice("SECRET:".length))}
                                class="px-1.5 py-0.5 rounded border border-amber-500/40 bg-amber-500/10 text-amber-400 font-mono text-[10px] hover:bg-amber-500/20"
                                title="Clique para preencher no cofre"
                              >
                                {miss}
                              </button>
                            {:else if m.source !== "file"}
                              <button
                                type="button"
                                onclick={() => startEditBaseUrl(m)}
                                class="px-1.5 py-0.5 rounded border border-amber-500/40 bg-amber-500/10 text-amber-400 font-mono text-[10px] hover:bg-amber-500/20"
                                title="Definir Base URL inline ou via variável de ambiente"
                              >
                                {miss}
                              </button>
                            {:else}
                              <span class="px-1.5 py-0.5 rounded border border-amber-500/30 text-amber-400 font-mono text-[10px]">
                                {miss}
                              </span>
                            {/if}
                          {/each}
                        </div>
                      {/if}
                    </div>
                    <div class="flex items-center gap-1 shrink-0">
                      <Button
                        size="sm"
                        variant="ghost"
                        onclick={() => (expandedManualId = expandedManualId === m.id ? null : m.id)}
                        title="Ver tools"
                      >
                        <Icon name={expandedManualId === m.id ? "chevron-up" : "chevron-down"} size={14} />
                      </Button>
                      {#if m.source !== "file"}
                        <Button size="sm" variant="ghost" onclick={() => startEditBaseUrl(m)} title="Editar Base URL">
                          <Icon name="edit" size={14} />
                        </Button>
                        <Button size="sm" variant="ghost" onclick={() => handleDeleteManual(m.id)} title="Excluir">
                          <Icon name="trash" size={14} />
                        </Button>
                      {/if}
                    </div>
                  </div>

                  {#if editingBaseUrlId === m.id}
                    <div class="pt-2 border-t border-[var(--border-subtle)] flex flex-col sm:flex-row gap-2">
                      <Input
                        bind:value={editingBaseUrlValue}
                        placeholder="https://api.example.com ou http://192.0.2.10:8080"
                        class="text-xs font-mono flex-1"
                      />
                      <div class="flex gap-1.5 shrink-0">
                        <Button size="sm" variant="ghost" onclick={() => (editingBaseUrlId = null)}>Cancelar</Button>
                        <Button size="sm" disabled={savingBaseUrl} onclick={() => saveEditBaseUrl(m)}>
                          {savingBaseUrl ? "Salvando..." : "Salvar URL"}
                        </Button>
                      </div>
                    </div>
                  {/if}

                  {#if expandedManualId === m.id && m.manual?.tools?.length}
                    <div class="pt-2 border-t border-[var(--border-subtle)] space-y-1 max-h-40 overflow-y-auto">
                      {#each m.manual.tools as td (td.name)}
                        <div class="flex items-center justify-between gap-2 text-[10px] px-1.5 py-1 rounded bg-[var(--bg-input)]/60">
                          <span class="font-mono text-[var(--text-primary)] truncate">{td.name}</span>
                          <div class="flex items-center gap-1 shrink-0">
                            <Badge variant={td.method === "GET" ? "outline" : "amber"} size="xs">{td.method}</Badge>
                            <span class="font-mono text-[var(--text-muted)] hidden sm:inline truncate max-w-40">{td.path}</span>
                          </div>
                        </div>
                      {/each}
                    </div>
                  {/if}
                </Card>
              {/each}
            </div>
          {/if}

          <div class="pt-2 space-y-2">
            <div class="flex items-center justify-between gap-2 flex-wrap">
              <span class="font-semibold text-[var(--text-primary)]">Starter Templates Sanitizados</span>
              {#if pendingTemplates.length > 0}
                <Button size="sm" variant="outline" disabled={installingBatch} onclick={handleInstallPendingTemplates}>
                  <Icon name="plus" size={13} />
                  <span>{installingBatch ? "Instalando..." : `Instalar pendentes (${pendingTemplates.length})`}</span>
                </Button>
              {/if}
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              {#each templates as tpl (tpl.name)}
                {@const isInstalled = installedTemplateNames.has(tpl.name.toLowerCase())}
                <Card class="p-2.5 border-[var(--border-subtle)] flex items-center justify-between gap-2">
                  <div class="min-w-0">
                    <div class="flex items-center gap-1.5">
                      <p class="font-semibold text-[var(--text-primary)] truncate">{tpl.name}</p>
                      <Badge variant={isInstalled ? "emerald" : "outline"} size="xs">
                        {isInstalled ? "Instalado" : `${tpl.tool_count} tools`}
                      </Badge>
                    </div>
                    <p class="text-[10px] text-[var(--text-muted)] truncate">{tpl.description}</p>
                  </div>
                  <Button size="sm" variant={isInstalled ? "ghost" : "outline"} onclick={() => handleInstallTemplate(tpl.name)}>
                    <Icon name={isInstalled ? "refresh" : "plus"} size={13} />
                    <span>{isInstalled ? "Reinstalar" : "Instalar"}</span>
                  </Button>
                </Card>
              {/each}
            </div>
          </div>
        {:else if activeTab === "test"}
          {#if approvals.length > 0}
            <div class="space-y-2">
              <span class="font-semibold text-amber-400 block">Aprovações HITL Pendentes (MCP / Ollama)</span>
              {#each approvals as apr (apr.id)}
                <Card class="p-3 bg-amber-500/10 border-amber-500/40 space-y-2">
                  <div class="flex items-center justify-between gap-2">
                    <span class="font-bold text-amber-400">{apr.method} {apr.tool_name}</span>
                    <Badge variant="amber" size="xs">{apr.source}</Badge>
                  </div>
                  <p class="text-[11px] font-mono break-all text-[var(--text-muted)]">{apr.target_url}</p>
                  <div class="flex gap-2">
                    <Button size="sm" class="bg-emerald-600 text-white" onclick={() => handleApproval(apr.id, true)}>
                      <Icon name="check" size={13} />
                      <span>Aprovar</span>
                    </Button>
                    <Button size="sm" variant="destructive" onclick={() => handleApproval(apr.id, false)}>
                      Recusar
                    </Button>
                  </div>
                </Card>
              {/each}
            </div>
          {/if}

          <div class="flex gap-2">
            <Input
              bind:value={toolQuery}
              placeholder="Buscar tool por nome ou descrição..."
              class="text-xs flex-1"
              onkeydown={(e: KeyboardEvent) => e.key === "Enter" && void loadAll()}
            />
            <Button size="sm" variant="outline" onclick={() => void loadAll()}>Buscar</Button>
          </div>

          {#if manuals.length > 1}
            <div class="flex items-center gap-1.5 flex-wrap">
              <button
                type="button"
                onclick={() => (testManualFilter = "all")}
                class="px-2 py-0.5 rounded-lg border text-[10px] font-medium transition-colors {testManualFilter === 'all'
                  ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--accent-fg)]'
                  : 'border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
              >
                Todos ({tools.length})
              </button>
              {#each manuals as m (m.id)}
                <button
                  type="button"
                  onclick={() => (testManualFilter = m.name)}
                  class="px-2 py-0.5 rounded-lg border text-[10px] font-medium transition-colors {testManualFilter === m.name
                    ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--accent-fg)]'
                    : 'border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
                >
                  {m.name} ({m.tool_count})
                </button>
              {/each}
            </div>
          {/if}

          <div class="grid grid-cols-1 gap-1.5 max-h-44 overflow-y-auto">
            {#each filteredTools as t (t.name)}
              <button
                type="button"
                onclick={() => {
                  selectedTool = t;
                  toolArgsJSON = buildToolArgsSkeleton(t);
                  confirmMutating = false;
                  toolOutput = "";
                }}
                class="text-left p-2 rounded-xl border transition-colors {selectedTool?.name === t.name
                  ? 'border-[var(--accent)] bg-[var(--accent-soft)]'
                  : 'border-[var(--border-subtle)] bg-[var(--bg-input)]'}"
              >
                <div class="flex items-center justify-between gap-2">
                  <span class="font-mono font-semibold text-[var(--text-primary)]">{t.name}</span>
                  <div class="flex items-center gap-1 flex-wrap justify-end">
                    <Badge variant={t.configured ? "emerald" : "amber"} size="xs">
                      {t.configured ? "Pronto" : "Falta config"}
                    </Badge>
                    <Badge variant={t.requires_approval ? "amber" : "outline"} size="xs">{t.method}</Badge>
                    <Badge variant="outline" size="xs">{t.manual}</Badge>
                  </div>
                </div>
                <p class="text-[10px] text-[var(--text-muted)] truncate">{t.description}</p>
              </button>
            {/each}
          </div>

          {#if selectedTool}
            <Card class="p-3 border-[var(--border-subtle)] space-y-2">
              <div class="flex items-center justify-between gap-2">
                <span class="font-mono font-bold text-[var(--text-primary)]">{selectedTool.name}</span>
                <span class="text-[10px] text-[var(--text-muted)] font-mono">{selectedTool.path}</span>
              </div>
              <Textarea bind:value={toolArgsJSON} rows={4} placeholder={'{"id":"123"}'} class="text-xs font-mono" />
              {#if confirmMutating}
                <div class="p-2 rounded-lg bg-amber-500/15 border border-amber-500/40 flex items-center justify-between gap-2">
                  <span class="text-[11px] text-amber-400">Operação mutante ({selectedTool.method}). Confirmar?</span>
                  <div class="flex gap-1.5">
                    <Button size="sm" variant="ghost" onclick={() => (confirmMutating = false)}>Cancelar</Button>
                    <Button size="sm" class="bg-amber-600 text-white" onclick={() => handleRunTool(true)}>Confirmar</Button>
                  </div>
                </div>
              {:else}
                <div class="flex items-center gap-2 flex-wrap">
                  <Button size="sm" disabled={callingTool} onclick={() => handleRunTool(false)}>
                    {callingTool ? "Executando..." : "Executar Tool"}
                  </Button>
                  <Button size="sm" variant="outline" onclick={formatToolArgsJSON}>
                    Formatar JSON
                  </Button>
                </div>
              {/if}
              {#if toolOutput}
                <pre class="p-2 rounded-lg bg-black/40 border border-[var(--border-subtle)] text-[10px] font-mono overflow-x-auto max-h-44">{toolOutput}</pre>
              {/if}
            </Card>
          {/if}
        {:else if activeTab === "mcp"}
          <Card class="p-3 border-[var(--border-subtle)] space-y-2">
            <div class="flex items-center justify-between gap-2">
              <span class="font-semibold text-[var(--text-primary)]">Endpoint MCP Streamable HTTP</span>
              <Button size="sm" variant="outline" onclick={copyMCPCmd}>
                <Icon name="copy" size={13} />
                <span>Copiar agy mcp add</span>
              </Button>
            </div>
            <pre class="p-2 rounded-lg bg-black/40 text-[10px] font-mono overflow-x-auto">{agyMCPCommand}</pre>
            <div class="flex items-center gap-1.5 flex-wrap text-[10px] text-[var(--text-muted)]">
              <span>TOOLHUB_LAN_ALLOWLIST:</span>
              <span class="font-mono text-[var(--text-primary)]">
                {summary?.lan_allowlist?.length ? summary.lan_allowlist.join(", ") : "(vazia — apenas hosts públicos/allowlist)"}
              </span>
            </div>
          </Card>

          <Card class="p-3 border-[var(--border-subtle)] space-y-2">
            <div class="flex items-center justify-between gap-2">
              <div class="flex items-center gap-1.5">
                <Icon name="key" size={14} class="text-[var(--accent-fg)]" />
                <span class="font-semibold text-[var(--text-primary)]">Cofre AES-256-GCM (Write-Only)</span>
              </div>
              <Badge variant={vaultEnabled ? "emerald" : "amber"} size="xs">
                {vaultEnabled ? "Ativo" : "Defina GATEWAY_MASTER_KEY"}
              </Badge>
            </div>
            {#if missingSecretKeys.length > 0}
              <div class="p-2 rounded-lg bg-amber-500/10 border border-amber-500/30 space-y-1.5">
                <span class="text-[10px] font-semibold text-amber-400 block">
                  Segredos pendentes detectados (1 clique para preencher a chave)
                </span>
                <div class="flex items-center gap-1.5 flex-wrap">
                  {#each missingSecretKeys as key (key)}
                    <button
                      type="button"
                      onclick={() => {
                        secretKey = key;
                        statusMsg = `Chave "${key}" selecionada. Cole o valor e salve.`;
                      }}
                      class="px-2 py-0.5 rounded border border-amber-500/40 bg-amber-500/10 text-amber-400 font-mono text-[10px] hover:bg-amber-500/20"
                    >
                      {key}
                    </button>
                  {/each}
                </div>
              </div>
            {/if}
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <Input bind:value={secretKey} placeholder="Chave (ex.: HA_TOKEN)" class="text-xs font-mono" />
              <Input bind:value={secretValue} type="password" placeholder="Valor secreto" class="text-xs font-mono" />
            </div>
            <Button size="sm" disabled={!vaultEnabled} onclick={handleSaveSecret}>Salvar Segredo</Button>
            {#if secrets.length > 0}
              <div class="space-y-1 pt-1">
                {#each secrets as s (s.key_name)}
                  <div class="flex items-center justify-between px-2 py-1 rounded bg-[var(--bg-input)] font-mono text-[11px]">
                    <span>${`{SECRET:${s.key_name}}`}</span>
                    <button type="button" onclick={() => handleDeleteSecret(s.key_name)} class="text-destructive text-[10px]">Remover</button>
                  </div>
                {/each}
              </div>
            {/if}
          </Card>

          <Card class="p-3 border-[var(--border-subtle)] space-y-2">
            <span class="font-semibold text-[var(--text-primary)] block">MCP Registry</span>
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <Input bind:value={mcpName} placeholder="Nome" class="text-xs" />
              <select bind:value={mcpTransport} class="px-2 py-1.5 rounded-lg bg-[var(--bg-input)] border border-[var(--border-subtle)] text-xs">
                <option value="http">HTTP</option>
                <option value="stdio">stdio</option>
              </select>
              <Input bind:value={mcpTarget} placeholder="URL ou comando" class="text-xs" />
            </div>
            <Button size="sm" variant="outline" onclick={handleSaveMCPServer}>Adicionar MCP</Button>
            {#each mcpServers as ms (ms.id)}
              <div class="flex items-center justify-between px-2 py-1.5 rounded bg-[var(--bg-input)] text-[11px]">
                <span class="truncate font-mono">{ms.name} ({ms.transport}) {ms.url || ms.command}</span>
                <button type="button" onclick={() => handleDeleteMCPServer(ms.id)} class="text-destructive text-[10px]">Remover</button>
              </div>
            {/each}
          </Card>
        {:else if activeTab === "audit"}
          <div class="flex items-center justify-between gap-2 flex-wrap">
            <div class="flex items-center gap-1.5 flex-wrap">
              {#each [
                { id: "all", label: `Todos (${audit.length})` },
                { id: "ok", label: "OK" },
                { id: "issues", label: "Erros/Bloqueios" },
              ] as af (af.id)}
                <button
                  type="button"
                  onclick={() => (auditFilter = af.id as "all" | "ok" | "issues")}
                  class="px-2.5 py-1 rounded-lg border text-[11px] font-medium transition-colors {auditFilter === af.id
                    ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--accent-fg)]'
                    : 'border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
                >
                  {af.label}
                </button>
              {/each}
            </div>
            <Button size="sm" variant="outline" onclick={() => void loadAll()}>
              <Icon name="refresh" size={13} />
              <span>Atualizar</span>
            </Button>
          </div>
          {#if filteredAudit.length === 0}
            <p class="text-[var(--text-muted)] py-2">Nenhum evento de auditoria registrado.</p>
          {:else}
            <div class="space-y-1.5">
              {#each filteredAudit as a (a.id)}
                <Card class="p-2.5 border-[var(--border-subtle)] space-y-0.5">
                  <div class="flex items-center justify-between gap-2">
                    <span class="font-mono font-semibold text-[var(--text-primary)]">{a.method} {a.tool_name}</span>
                    <div class="flex items-center gap-1">
                      <Badge variant={a.status === "ok" ? "emerald" : "amber"} size="xs">{a.status}</Badge>
                      <span class="text-[10px] text-[var(--text-muted)]">{a.duration_ms}ms</span>
                    </div>
                  </div>
                  <p class="text-[10px] text-[var(--text-muted)] font-mono truncate">{a.source} • {a.target_url || a.error_msg}</p>
                </Card>
              {/each}
            </div>
          {/if}
        {/if}
      </div>
    </div>
  </div>
{/if}
