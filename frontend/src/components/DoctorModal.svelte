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
    deleteMemoryNote,
    fetchDoctorReport,
    fetchMemoryNotes,
    runDoctorAction,
    saveMemoryNote,
    type DoctorReport,
    type MemoryNote,
  } from "../lib/api";

  let { open = $bindable(false) }: { open: boolean } = $props();

  type TabId = "doctor" | "memory";
  let activeTab = $state<TabId>("doctor");
  let loading = $state(false);
  let runningAction = $state("");
  let errorMsg = $state("");
  let statusMsg = $state("");

  let report = $state<DoctorReport | null>(null);
  let urlInputs = $state<Record<string, string>>({});

  // Fallback Memory FTS5
  let fallbackActive = $state(true);
  let notes = $state<MemoryNote[]>([]);
  let noteQuery = $state("");
  let noteTitle = $state("");
  let noteContent = $state("");
  let noteTags = $state("");
  let notePinned = $state(true);

  async function loadDoctor(refresh = false) {
    loading = true;
    errorMsg = "";
    try {
      const [rep, mem] = await Promise.all([
        fetchDoctorReport(refresh),
        fetchMemoryNotes(noteQuery),
      ]);
      report = rep;
      fallbackActive = mem.fallback_active;
      notes = mem.notes;
      for (const rec of rep.recommendations) {
        if (rec.default_url && !urlInputs[rec.action]) {
          urlInputs[rec.action] = rec.default_url;
        }
      }
    } catch (e: any) {
      errorMsg = e?.message || "Erro ao carregar Host Doctor";
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    if (open) {
      void loadDoctor(false);
    }
  });

  async function handleAction(action: string) {
    runningAction = action;
    errorMsg = "";
    statusMsg = "";
    try {
      const res = await runDoctorAction({
        action,
        url: urlInputs[action] || "",
      });
      statusMsg = `Executado: ${res.command}`;
      await loadDoctor(true);
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao executar ação";
    } finally {
      runningAction = "";
    }
  }

  async function handleCopySidecar(cmd: string) {
    await navigator.clipboard.writeText(cmd).catch(() => {});
    statusMsg = "Comando do sidecar copiado.";
  }

  async function handleSaveNote() {
    if (!noteTitle.trim() || !noteContent.trim()) return;
    errorMsg = "";
    try {
      await saveMemoryNote({
        project: "default",
        title: noteTitle.trim(),
        content: noteContent.trim(),
        tags: noteTags.trim(),
        pinned: notePinned,
      });
      noteTitle = "";
      noteContent = "";
      noteTags = "";
      await loadDoctor(false);
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao salvar nota";
    }
  }

  async function handleDeleteNote(id: string) {
    errorMsg = "";
    try {
      await deleteMemoryNote(id);
      await loadDoctor(false);
    } catch (e: any) {
      errorMsg = e?.message || "Falha ao remover nota";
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
          <Icon name="activity" size={18} class="text-[var(--accent-fg)] shrink-0" />
          <div class="min-w-0">
            <h2 class="text-sm font-bold text-[var(--text-primary)] truncate">
              Host Doctor & Onboarding Kit
            </h2>
            {#if report}
              <p class="text-[11px] text-[var(--text-muted)] truncate">
                {report.host_name} ({report.host_os}) • {report.host_online ? "Online" : "Offline"}
              </p>
            {/if}
          </div>
        </div>
        <div class="flex items-center gap-1">
          <Button size="sm" variant="outline" disabled={loading} onclick={() => loadDoctor(true)}>
            {loading ? "Escaneando..." : "Reescanear"}
          </Button>
          <Button size="sm" variant="ghost" onclick={() => (open = false)}>
            <Icon name="close" size={16} />
          </Button>
        </div>
      </div>

      <div class="px-3 pt-2 border-b border-[var(--border-subtle)] flex items-center gap-1 shrink-0">
        <button
          type="button"
          onclick={() => (activeTab = "doctor")}
          class="px-3 py-1.5 text-xs font-semibold rounded-t-lg border-b-2 transition-colors {activeTab === 'doctor'
            ? 'border-[var(--accent)] text-[var(--accent-fg)] bg-[var(--accent-soft)]'
            : 'border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
        >
          Diagnóstico & Onboarding
        </button>
        <button
          type="button"
          onclick={() => (activeTab = "memory")}
          class="px-3 py-1.5 text-xs font-semibold rounded-t-lg border-b-2 transition-colors {activeTab === 'memory'
            ? 'border-[var(--accent)] text-[var(--accent-fg)] bg-[var(--accent-soft)]'
            : 'border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
        >
          Memória Leve ({notes.length})
        </button>
      </div>

      <div class="flex-1 overflow-y-auto p-4 space-y-3 text-xs">
        {#if errorMsg}
          <div class="p-2.5 rounded-xl bg-destructive/15 border border-destructive/40 text-destructive text-[11px]">
            {errorMsg}
          </div>
        {/if}
        {#if statusMsg}
          <div class="p-2.5 rounded-xl bg-emerald-500/15 border border-emerald-500/40 text-emerald-400 text-[11px] font-mono break-all">
            {statusMsg}
          </div>
        {/if}

        {#if activeTab === "doctor" && report}
          <div class="grid grid-cols-2 sm:grid-cols-3 gap-2">
            <Card class="p-2.5 border-[var(--border-subtle)]">
              <p class="text-[10px] text-[var(--text-muted)]">AGY CLI</p>
              <p class="font-bold text-[var(--text-primary)] truncate">
                {report.agy_installed ? `v${report.agy_version || "ok"}` : "Não detectado"}
              </p>
            </Card>
            <Card class="p-2.5 border-[var(--border-subtle)]">
              <p class="text-[10px] text-[var(--text-muted)]">ai-memory</p>
              <p class="font-bold {report.external_ai_memory_active ? 'text-emerald-400' : 'text-amber-400'}">
                {report.external_ai_memory_active ? "Ativo (MCP/HTTP)" : "Ausente (Fallback SQLite)"}
              </p>
            </Card>
            <Card class="p-2.5 border-[var(--border-subtle)]">
              <p class="text-[10px] text-[var(--text-muted)]">Plugin agy-gateway-kit</p>
              <p class="font-bold {report.gateway_kit_installed ? 'text-emerald-400' : 'text-amber-400'}">
                {report.gateway_kit_installed ? "Instalado" : "Pendente"}
              </p>
            </Card>
            <Card class="p-2.5 border-[var(--border-subtle)]">
              <p class="text-[10px] text-[var(--text-muted)]">Tool Hub (/mcp)</p>
              <p class="font-bold text-[var(--text-primary)]">
                {report.toolhub_mcp_configured ? "Conectado no AGY" : report.toolhub_enabled ? "Disponível" : "Desativado"}
              </p>
            </Card>
            <Card class="p-2.5 border-[var(--border-subtle)]">
              <p class="text-[10px] text-[var(--text-muted)]">Ollama Local</p>
              <p class="font-bold text-[var(--text-primary)]">{report.ollama_models_count} modelos</p>
            </Card>
            <Card class="p-2.5 border-[var(--border-subtle)]">
              <p class="text-[10px] text-[var(--text-muted)]">Whisper STT</p>
              <p class="font-bold text-[var(--text-primary)]">{report.whisper_configured ? "Configurado" : "Desativado"}</p>
            </Card>
          </div>

          {#if report.recommendations.length === 0}
            <Card class="p-3 bg-emerald-500/10 border-emerald-500/40 text-emerald-400">
              Host completo: AGY CLI, memória persistente, Tool Hub e plugin oficial estão configurados.
            </Card>
          {:else}
            <div class="space-y-2">
              <span class="font-semibold text-[var(--text-primary)] block">Recomendações de Onboarding</span>
              {#each report.recommendations as rec (rec.id)}
                <Card class="p-3 border-[var(--border-subtle)] space-y-2">
                  <div class="flex items-center justify-between gap-2">
                    <span class="font-bold text-[var(--text-primary)]">{rec.title}</span>
                    <Badge variant={rec.priority === "recommended" ? "amber" : "outline"} size="xs">
                      {rec.priority === "recommended" ? "Recomendado" : "Opcional"}
                    </Badge>
                  </div>
                  <p class="text-[11px] text-[var(--text-muted)]">{rec.description}</p>
                  {#if rec.default_url}
                    <Input bind:value={urlInputs[rec.action]} placeholder={rec.default_url} class="text-xs font-mono" />
                  {/if}
                  <div class="flex flex-wrap items-center gap-2">
                    <Button
                      size="sm"
                      disabled={runningAction !== ""}
                      onclick={() => handleAction(rec.action)}
                    >
                      {runningAction === rec.action ? "Aplicando..." : "Aplicar com 1 Clique"}
                    </Button>
                    {#if rec.sidecar_cmd}
                      <Button size="sm" variant="outline" onclick={() => handleCopySidecar(rec.sidecar_cmd || "")}>
                        <Icon name="copy" size={13} />
                        <span>Copiar Sidecar ({rec.sidecar_cmd})</span>
                      </Button>
                    {/if}
                  </div>
                </Card>
              {/each}
            </div>
          {/if}
        {:else if activeTab === "memory"}
          <Card class="p-2.5 border-[var(--border-subtle)] flex items-center justify-between gap-2">
            <span class="text-[11px] text-[var(--text-muted)]">
              Status no AGY: {fallbackActive
                ? "Ativa (Zero-Setup SQLite FTS5)"
                : "Em espera (cedendo prioridade ao ai-memory externo; ativa no Ollama local)"}
            </span>
            <Badge variant={fallbackActive ? "emerald" : "outline"} size="xs">
              {fallbackActive ? "Ativa" : "Standby"}
            </Badge>
          </Card>

          <Card class="p-3 border-[var(--border-subtle)] space-y-2">
            <Input bind:value={noteTitle} placeholder="Título curto da nota" class="text-xs" />
            <Textarea bind:value={noteContent} rows={2} placeholder="Decisão, preferência ou contexto do projeto..." class="text-xs" />
            <div class="flex flex-wrap items-center gap-2">
              <Input bind:value={noteTags} placeholder="tags (ex.: build,ssh)" class="text-xs flex-1" />
              <label class="flex items-center gap-1.5 text-[11px]">
                <input type="checkbox" bind:checked={notePinned} />
                <span>Fixar no prompt</span>
              </label>
              <Button size="sm" onclick={handleSaveNote}>Salvar Nota</Button>
            </div>
          </Card>

          <div class="flex gap-2">
            <Input
              bind:value={noteQuery}
              placeholder="Buscar com FTS5..."
              class="text-xs flex-1"
              onkeydown={(e: KeyboardEvent) => e.key === "Enter" && void loadDoctor(false)}
            />
            <Button size="sm" variant="outline" onclick={() => loadDoctor(false)}>Buscar</Button>
          </div>

          <div class="space-y-1.5">
            {#each notes as n (n.id)}
              <Card class="p-2.5 border-[var(--border-subtle)] flex items-start justify-between gap-2">
                <div class="min-w-0 space-y-0.5">
                  <div class="flex items-center gap-1.5">
                    <span class="font-bold text-[var(--text-primary)]">{n.title}</span>
                    {#if n.pinned}
                      <Badge variant="accent" size="xs">Fixada</Badge>
                    {/if}
                  </div>
                  <p class="text-[11px] text-[var(--text-muted)]">{n.content}</p>
                </div>
                <Button size="sm" variant="ghost" onclick={() => handleDeleteNote(n.id)}>
                  <Icon name="trash" size={13} />
                </Button>
              </Card>
            {/each}
          </div>
        {/if}
      </div>
    </div>
  </div>
{/if}
