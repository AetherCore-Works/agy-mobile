<script lang="ts">
  import { fade, fly } from "svelte/transition";
  import { cubicOut } from "svelte/easing";
  import Icon from "./Icon.svelte";
  import { Button } from "../lib/components/ui/button/index.js";
  import { Card } from "../lib/components/ui/card/index.js";
  import { Badge } from "../lib/components/ui/badge/index.js";
  import { Input } from "../lib/components/ui/input/index.js";
  import {
    activateWorkspace,
    deleteWorkspace,
    fetchPendingHandoff,
    fetchWorkspaces,
    saveWorkspace,
    triggerMorningBriefing,
    type HostProfile,
    type PendingHandoffReport,
    type WorkspaceProfile,
  } from "../lib/api";

  let {
    open = $bindable(false),
    hosts = [],
    onActivated,
    onSelectConversation,
  }: {
    open: boolean;
    hosts?: HostProfile[];
    onActivated?: (ws: WorkspaceProfile) => void;
    onSelectConversation?: (id: string, title?: string) => void;
  } = $props();

  type TabId = "workspaces" | "handoff";
  let activeTab = $state<TabId>("workspaces");
  let loading = $state(false);
  let errorMsg = $state("");
  let statusMsg = $state("");

  let workspaces = $state<WorkspaceProfile[]>([]);
  let handoff = $state<PendingHandoffReport | null>(null);
  let briefingSummary = $state("");

  // Create form
  let wsName = $state("");
  let wsHostId = $state("");
  let wsCwd = $state("");
  let wsExtraDirs = $state("");
  let wsModel = $state("");
  let wsEffort = $state("");
  let wsMode = $state("");
  let wsSandbox = $state(false);

  async function loadAll() {
    loading = true;
    errorMsg = "";
    try {
      const [wsList, h] = await Promise.all([
        fetchWorkspaces(),
        fetchPendingHandoff(),
      ]);
      workspaces = wsList;
      handoff = h;
    } catch (e: any) {
      errorMsg = e?.message || "Erro ao carregar Workspaces";
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    if (open) {
      void loadAll();
    }
  });

  async function handleCreateWorkspace() {
    if (!wsName.trim()) return;
    errorMsg = "";
    statusMsg = "";
    try {
      const dirs = wsExtraDirs
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      await saveWorkspace({
        name: wsName.trim(),
        host_id: wsHostId,
        cwd: wsCwd.trim(),
        additional_dirs: dirs,
        default_model: wsModel.trim(),
        default_effort: wsEffort.trim(),
        default_mode: wsMode.trim(),
        sandbox: wsSandbox,
      });
      wsName = "";
      wsCwd = "";
      wsExtraDirs = "";
      statusMsg = "Workspace salvo.";
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao salvar workspace";
    }
  }

  async function handleActivate(id: string) {
    errorMsg = "";
    try {
      const res = await activateWorkspace(id);
      statusMsg = `Workspace "${res.workspace.name}" ativado.`;
      onActivated?.(res.workspace);
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao ativar workspace";
    }
  }

  async function handleDelete(id: string) {
    errorMsg = "";
    try {
      await deleteWorkspace(id);
      await loadAll();
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao excluir workspace";
    }
  }

  async function handleBriefing(sendNotify: boolean, scheduleCron: boolean) {
    errorMsg = "";
    statusMsg = "";
    try {
      const res = await triggerMorningBriefing(sendNotify, scheduleCron);
      briefingSummary = res.summary;
      if (res.dispatched) {
        statusMsg = "Morning Briefing enviado via Notifier / Aegys.";
      } else if (res.scheduled) {
        statusMsg = "Cron diário (08:00) do Morning Briefing garantido.";
      }
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao gerar Morning Briefing";
    }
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
      <div class="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 shrink-0">
        <div class="flex items-center gap-2 min-w-0">
          <Icon name="layers" size={18} class="text-[var(--accent-fg)] shrink-0" />
          <div class="min-w-0">
            <h2 class="text-sm font-bold text-[var(--text-primary)] truncate">
              Workspaces & Continuidade
            </h2>
            <p class="text-[11px] text-[var(--text-muted)] truncate">
              Perfis de projeto, sessões do desktop e Morning Briefing
            </p>
          </div>
        </div>
        <Button size="sm" variant="ghost" onclick={() => (open = false)}>
          <Icon name="close" size={16} />
        </Button>
      </div>

      <div class="px-3 pt-2 border-b border-[var(--border-subtle)] flex items-center gap-1 shrink-0">
        <button
          type="button"
          onclick={() => (activeTab = "workspaces")}
          class="px-3 py-1.5 text-xs font-semibold rounded-t-lg border-b-2 transition-colors {activeTab === 'workspaces'
            ? 'border-[var(--accent)] text-[var(--accent-fg)] bg-[var(--accent-soft)]'
            : 'border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
        >
          Workspaces ({workspaces.length})
        </button>
        <button
          type="button"
          onclick={() => (activeTab = "handoff")}
          class="px-3 py-1.5 text-xs font-semibold rounded-t-lg border-b-2 transition-colors {activeTab === 'handoff'
            ? 'border-[var(--accent)] text-[var(--accent-fg)] bg-[var(--accent-soft)]'
            : 'border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
        >
          Continuar & Briefing
        </button>
      </div>

      <div class="flex-1 overflow-y-auto p-4 space-y-3 text-xs">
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

        {#if activeTab === "workspaces"}
          <Card class="p-3 border-[var(--border-subtle)] space-y-2">
            <span class="font-semibold text-[var(--text-primary)] block">Novo Preset de Workspace</span>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <Input bind:value={wsName} placeholder="Nome (ex.: AGY Gateway Core)" class="text-xs" />
              <select bind:value={wsHostId} class="px-2 py-1.5 rounded-lg bg-[var(--bg-input)] border border-[var(--border-subtle)] text-xs">
                <option value="">Host atual (sem troca)</option>
                {#each hosts as h (h.id)}
                  <option value={h.id}>{h.name} ({h.host})</option>
                {/each}
              </select>
              <Input bind:value={wsCwd} placeholder="Diretório CWD (opcional)" class="text-xs font-mono" />
              <Input bind:value={wsExtraDirs} placeholder="Dirs extras (vírgula)" class="text-xs font-mono" />
              <Input bind:value={wsModel} placeholder="Modelo default (opcional)" class="text-xs font-mono" />
              <select bind:value={wsMode} class="px-2 py-1.5 rounded-lg bg-[var(--bg-input)] border border-[var(--border-subtle)] text-xs">
                <option value="">Modo padrão</option>
                <option value="copilot">copilot</option>
                <option value="auto">auto</option>
                <option value="plan">plan</option>
                <option value="readonly">readonly</option>
              </select>
            </div>
            <div class="flex items-center justify-between gap-2">
              <label class="flex items-center gap-1.5 text-[11px]">
                <input type="checkbox" bind:checked={wsSandbox} />
                <span>Ativar --sandbox</span>
              </label>
              <Button size="sm" onclick={handleCreateWorkspace}>Salvar Workspace</Button>
            </div>
          </Card>

          {#each workspaces as ws (ws.id)}
            <Card class="p-3 border-[var(--border-subtle)] flex items-start justify-between gap-2 {ws.is_active ? 'border-[var(--accent-border)] bg-[var(--accent-soft)]' : ''}">
              <div class="min-w-0 space-y-1">
                <div class="flex items-center gap-1.5 flex-wrap">
                  <span class="font-bold text-[var(--text-primary)]">{ws.name}</span>
                  {#if ws.is_active}
                    <Badge variant="accent" size="xs">Ativo</Badge>
                  {/if}
                  {#if ws.sandbox}
                    <Badge variant="outline" size="xs">sandbox</Badge>
                  {/if}
                </div>
                {#if ws.cwd}
                  <p class="text-[10px] font-mono text-[var(--text-muted)] truncate">{ws.cwd}</p>
                {/if}
              </div>
              <div class="flex items-center gap-1 shrink-0">
                {#if !ws.is_active}
                  <Button size="sm" variant="outline" onclick={() => handleActivate(ws.id)}>Ativar</Button>
                {/if}
                <Button size="sm" variant="ghost" onclick={() => handleDelete(ws.id)}>
                  <Icon name="trash" size={14} />
                </Button>
              </div>
            </Card>
          {/each}
        {:else if activeTab === "handoff"}
          <Card class="p-3 border-[var(--border-subtle)] space-y-2">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-semibold text-[var(--text-primary)]">Morning Briefing</span>
              <div class="flex flex-wrap gap-1.5">
                <Button size="sm" variant="outline" onclick={() => handleBriefing(false, false)}>Pré-visualizar</Button>
                <Button size="sm" onclick={() => handleBriefing(true, false)}>Disparar Push</Button>
                <Button size="sm" variant="outline" onclick={() => handleBriefing(false, true)}>Agendar 08:00</Button>
              </div>
            </div>
            {#if briefingSummary}
              <pre class="p-2.5 rounded-lg bg-black/40 border border-[var(--border-subtle)] text-[11px] font-mono whitespace-pre-wrap">{briefingSummary}</pre>
            {/if}
          </Card>

          {#if handoff}
            <div class="space-y-2">
              <div class="flex items-center justify-between">
                <span class="font-semibold text-[var(--text-primary)]">Continuar do Desktop ({handoff.host_name})</span>
                <Badge variant={handoff.host_online ? "emerald" : "outline"} size="xs">
                  {handoff.host_online ? "Online" : "Offline"}
                </Badge>
              </div>
              {#if handoff.recent_sessions.length === 0}
                <p class="text-[11px] text-[var(--text-muted)]">Nenhuma sessão recente listada neste host.</p>
              {:else}
                {#each handoff.recent_sessions as sess (sess.id)}
                  <button
                    type="button"
                    onclick={() => {
                      open = false;
                      onSelectConversation?.(sess.id, sess.title);
                    }}
                    class="w-full text-left p-2.5 rounded-xl bg-[var(--bg-input)] border border-[var(--border-subtle)] hover:border-[var(--border-strong)] flex items-center justify-between gap-2"
                  >
                    <span class="font-medium text-[var(--text-primary)] truncate">{sess.title || sess.id}</span>
                    <Badge variant="outline" size="xs">{sess.engine}</Badge>
                  </button>
                {/each}
              {/if}
            </div>
          {/if}
        {/if}
      </div>
    </div>
  </div>
{/if}
