<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { fade, fly } from "svelte/transition";
  import { cubicOut } from "svelte/easing";
  import Icon from "./Icon.svelte";
  import { Badge } from "../lib/components/ui/badge/index.js";
  import { Button } from "../lib/components/ui/button/index.js";
  import { Kbd } from "../lib/components/ui/kbd/index.js";
  import {
    fetchConversations,
    type ConversationSummary,
  } from "../lib/api";

  let {
    open = $bindable(false),
    activeConvId = null,
    onSelectConversation,
  }: {
    open: boolean;
    activeConvId?: string | null;
    onSelectConversation: (id: string, title: string) => void;
  } = $props();

  let query = $state("");
  let engineFilter = $state<"" | "agy" | "ollama">("");
  let results = $state<ConversationSummary[]>([]);
  let totalMatches = $state(0);
  let loading = $state(false);
  let errorMsg = $state("");
  let selectedIdx = $state(0);
  let inputEl = $state<HTMLInputElement | null>(null);
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let activeReqSeq = 0;

  async function runSearch(q: string, engine: "" | "agy" | "ollama") {
    const seq = ++activeReqSeq;
    loading = true;
    errorMsg = "";
    try {
      const data = await fetchConversations(q, 25, 0, engine, "");
      if (seq !== activeReqSeq) return;
      results = data.conversations;
      totalMatches = data.total;
      selectedIdx = 0;
    } catch (err: any) {
      if (seq !== activeReqSeq) return;
      errorMsg = err?.message || "Falha ao buscar sessões no FTS5.";
    } finally {
      if (seq === activeReqSeq) {
        loading = false;
      }
    }
  }

  function scheduleSearch() {
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => {
      void runSearch(query, engineFilter);
    }, 150);
  }

  function setEngine(next: "" | "agy" | "ollama") {
    engineFilter = next;
    void runSearch(query, next);
  }

  function chooseConversation(c: ConversationSummary) {
    onSelectConversation(c.id, c.title);
    open = false;
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      open = false;
      return;
    }
    if (e.key === "ArrowDown") {
      e.preventDefault();
      if (results.length > 0) {
        selectedIdx = (selectedIdx + 1) % results.length;
      }
      return;
    }
    if (e.key === "ArrowUp") {
      e.preventDefault();
      if (results.length > 0) {
        selectedIdx = (selectedIdx - 1 + results.length) % results.length;
      }
      return;
    }
    if (e.key === "Enter" && results[selectedIdx]) {
      e.preventDefault();
      chooseConversation(results[selectedIdx]);
    }
  }

  function formatShortDate(iso: string): string {
    try {
      const d = new Date(iso);
      if (Number.isNaN(d.getTime())) return "";
      return d.toLocaleDateString("pt-BR", {
        day: "2-digit",
        month: "2-digit",
      });
    } catch {
      return "";
    }
  }

  onMount(() => {
    void runSearch("", engineFilter);
    queueMicrotask(() => inputEl?.focus());
  });

  onDestroy(() => {
    if (debounceTimer) clearTimeout(debounceTimer);
  });
</script>

{#if open}
  <div
    transition:fade={{ duration: 130 }}
    class="fixed inset-0 z-50 bg-[var(--bg-backdrop)] backdrop-blur-sm flex items-start justify-center p-3 sm:pt-16"
    role="dialog"
    aria-modal="true"
    aria-label="Busca global de sessões FTS5"
  >
    <button
      type="button"
      aria-label="Fechar busca global"
      onclick={() => (open = false)}
      class="absolute inset-0 cursor-default"
    ></button>

    <div
      transition:fly={{ y: -12, duration: 170, easing: cubicOut }}
      class="relative w-full max-w-lg rounded-2xl bg-[var(--bg-elevated)] border border-[var(--border-subtle)] shadow-2xl overflow-hidden flex flex-col max-h-[82vh] theme-surface"
    >
      <!-- Search input header -->
      <div class="p-3 border-b border-border space-y-2.5">
        <div class="flex items-center gap-2">
          <Icon
            name="search"
            size={16}
            class="text-[var(--accent-fg)] shrink-0"
          />
          <input
            bind:this={inputEl}
            type="text"
            bind:value={query}
            oninput={scheduleSearch}
            onkeydown={handleKeydown}
            placeholder="Buscar conversas, títulos, tags ou conteúdo (FTS5)..."
            aria-label="Buscar conversas no FTS5"
            class="flex-1 min-w-0 bg-transparent text-sm text-foreground placeholder:text-muted-foreground focus:outline-none"
          />
          {#if query}
            <Button
              variant="ghost"
              size="icon-xs"
              onclick={() => {
                query = "";
                void runSearch("", engineFilter);
                inputEl?.focus();
              }}
              aria-label="Limpar busca"
            >
              <Icon name="close" size={14} />
            </Button>
          {/if}
          <Kbd class="hidden sm:inline-flex">Esc</Kbd>
        </div>

        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-1">
            {#each [
              { id: "", label: "Todas" },
              { id: "agy", label: "AGY" },
              { id: "ollama", label: "Ollama" },
            ] as tab (tab.id)}
              <button
                type="button"
                onclick={() => setEngine(tab.id as "" | "agy" | "ollama")}
                class="px-2.5 py-1 rounded-full text-[11px] font-semibold border transition-colors {engineFilter ===
                tab.id
                  ? 'bg-[var(--accent-soft)] border-[var(--accent-border)] text-[var(--accent-fg)]'
                  : 'bg-muted/60 border-border text-muted-foreground hover:text-foreground'}"
              >
                {tab.label}
              </button>
            {/each}
          </div>

          <span class="text-[10px] font-mono text-muted-foreground">
            {loading ? "Buscando..." : `${totalMatches} resultado(s)`}
          </span>
        </div>
      </div>

      <!-- Results list -->
      <div class="flex-1 overflow-y-auto p-2 space-y-1">
        {#if errorMsg}
          <div
            class="p-3 rounded-xl bg-rose-500/10 border border-rose-500/30 text-xs text-rose-400"
          >
            {errorMsg}
          </div>
        {:else if !loading && results.length === 0}
          <div class="py-10 text-center text-xs text-muted-foreground">
            {query.trim()
              ? `Nenhuma sessão encontrada para "${query.trim()}".`
              : "Nenhuma conversa indexada ainda."}
          </div>
        {:else}
          {#each results as conv, idx (conv.id)}
            {@const isSelected = idx === selectedIdx}
            {@const isActive = conv.id === activeConvId}
            <button
              type="button"
              onclick={() => chooseConversation(conv)}
              onmouseenter={() => (selectedIdx = idx)}
              class="w-full text-left px-3 py-2.5 rounded-xl border transition-all flex items-center justify-between gap-2 {isSelected
                ? 'bg-[var(--accent-soft)] border-[var(--accent-border)] text-foreground'
                : 'bg-transparent border-transparent hover:bg-muted/60 text-foreground'}"
            >
              <div class="min-w-0 flex-1 space-y-0.5">
                <div class="flex items-center gap-1.5 min-w-0">
                  {#if conv.pinned}
                    <Icon
                      name="pin"
                      size={11}
                      class="text-[var(--accent-fg)] shrink-0"
                    />
                  {/if}
                  <span class="text-xs font-semibold truncate">
                    {conv.title || conv.id}
                  </span>
                  {#if isActive}
                    <Badge variant="emerald" size="xs" class="shrink-0">
                      Aberta
                    </Badge>
                  {/if}
                </div>
                <div
                  class="flex items-center gap-2 text-[10px] text-muted-foreground"
                >
                  <span class="uppercase font-mono">{conv.engine}</span>
                  {#if conv.tag}
                    <span class="truncate">#{conv.tag}</span>
                  {/if}
                  {#if conv.updated_at}
                    <span>{formatShortDate(conv.updated_at)}</span>
                  {/if}
                </div>
              </div>
              <Icon
                name="chevron-down"
                size={14}
                class="-rotate-90 text-muted-foreground shrink-0"
              />
            </button>
          {/each}
        {/if}
      </div>

      <!-- Footer hints -->
      <div
        class="px-3 py-2 border-t border-border bg-muted/30 flex items-center justify-between text-[10px] text-muted-foreground"
      >
        <div class="hidden sm:flex items-center gap-2">
          <span class="inline-flex items-center gap-1"
            ><Kbd>↑</Kbd><Kbd>↓</Kbd> navegar</span
          >
          <span class="inline-flex items-center gap-1"
            ><Kbd>Enter</Kbd> abrir</span
          >
        </div>
        <span class="font-mono">SQLite FTS5 Search</span>
      </div>
    </div>
  </div>
{/if}
