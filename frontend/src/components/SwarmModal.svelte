<script lang="ts">
  import { fade, fly } from "svelte/transition";
  import { cubicOut } from "svelte/easing";
  import Icon from "./Icon.svelte";
  import { Button } from "../lib/components/ui/button/index.js";
  import { Card } from "../lib/components/ui/card/index.js";
  import { Badge } from "../lib/components/ui/badge/index.js";
  import { Input } from "../lib/components/ui/input/index.js";
  import {
    fetchSwarmState,
    type SwarmBoardPost,
    type SwarmMember,
    type SwarmState,
  } from "../lib/api";
  import { renderMarkdown } from "../lib/markdown";

  let {
    open = $bindable(false),
    conversationId = null,
    onClose,
    onOpenWorker,
  }: {
    open: boolean;
    conversationId: string | null;
    onClose: () => void;
    onOpenWorker: (workerConvId: string, label: string) => void;
  } = $props();

  let activeTab = $state<"overview" | "members" | "board">("board");
  let swarm = $state<SwarmState | null>(null);
  let loading = $state(false);
  let errorMsg = $state("");
  let liveFollow = $state(true);
  let memberFilter = $state<string>("all");
  let searchQuery = $state("");
  let lastConvLoaded = "";
  let pollTimer: ReturnType<typeof setInterval> | null = null;

  function stopPolling() {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  }

  function mergePosts(
    existing: SwarmBoardPost[],
    incoming: SwarmBoardPost[],
  ): SwarmBoardPost[] {
    if (incoming.length === 0) return existing;
    const bySeq = new Map<number, SwarmBoardPost>();
    for (const p of existing) bySeq.set(p.seq, p);
    for (const p of incoming) bySeq.set(p.seq, p);
    return Array.from(bySeq.values()).sort((a, b) => a.seq - b.seq);
  }

  async function refresh(incremental = false) {
    if (!conversationId) return;
    if (!incremental) loading = true;
    errorMsg = "";
    try {
      const afterSeq =
        incremental && swarm && lastConvLoaded === conversationId
          ? swarm.latest_seq
          : 0;
      const next = await fetchSwarmState(conversationId, afterSeq);
      if (incremental && swarm && lastConvLoaded === conversationId && next.has_swarm) {
        swarm = {
          ...next,
          posts: mergePosts(swarm.posts, next.posts),
        };
      } else {
        swarm = next;
      }
      lastConvLoaded = conversationId;
    } catch (err) {
      errorMsg = err instanceof Error ? err.message : "Falha ao carregar Swarm.";
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    if (open && conversationId) {
      const isNewConv = lastConvLoaded !== conversationId;
      if (isNewConv) {
        memberFilter = "all";
        searchQuery = "";
        swarm = null;
      }
      void refresh(!isNewConv);
    } else {
      stopPolling();
    }
  });

  $effect(() => {
    stopPolling();
    if (open && conversationId && liveFollow) {
      pollTimer = setInterval(() => {
        if (typeof document === "undefined" || document.visibilityState === "visible") {
          void refresh(true);
        }
      }, 2500);
    }
    return () => stopPolling();
  });

  function memberStatus(m: SwarmMember): {
    label: string;
    variant: "accent" | "outline" | "amber";
  } {
    if (m.killed) return { label: "Encerrado", variant: "outline" };
    const phase = (m.phase || "").toUpperCase();
    const desired = (m.desired_state || "").toUpperCase();
    if (phase === "WORKING" || phase === "RUNNING" || desired === "WORKING") {
      return { label: "Ativo", variant: "accent" };
    }
    return { label: "Aguardando", variant: "amber" };
  }

  let filteredPosts = $derived.by(() => {
    const posts = swarm?.posts ?? [];
    const q = searchQuery.trim().toLowerCase();
    return posts.filter((p) => {
      if (memberFilter !== "all") {
        const matchAuthor = p.agent.toLowerCase() === memberFilter.toLowerCase();
        const matchMention = (p.mentions ?? []).some(
          (m) => m.toLowerCase() === memberFilter.toLowerCase(),
        );
        if (!matchAuthor && !matchMention) return false;
      }
      if (q) {
        const hay = `${p.agent} ${p.text} ${p.kind || ""}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  });

  let memberCounts = $derived.by(() => {
    const list = swarm?.members ?? [];
    let active = 0;
    let waiting = 0;
    let killed = 0;
    for (const m of list) {
      if (m.killed) killed++;
      else if (memberStatus(m).label === "Ativo") active++;
      else waiting++;
    }
    return { active, waiting, killed, total: list.length };
  });

  function closeModal() {
    stopPolling();
    open = false;
    onClose();
  }
</script>

{#if open}
  <div
    class="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm p-0 sm:p-4"
    transition:fade={{ duration: 150 }}
    role="dialog"
    aria-modal="true"
    aria-label="Swarm Board"
    tabindex="-1"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeModal();
    }}
    onkeydown={(e) => {
      if (e.key === "Escape") closeModal();
    }}
  >
    <div
      class="w-full max-w-3xl max-h-[88dvh] sm:rounded-2xl rounded-t-2xl overflow-hidden flex flex-col max-w-[100vw]"
      transition:fly={{ y: 20, duration: 180, easing: cubicOut }}
    >
      <Card class="flex flex-col max-h-[88dvh] rounded-t-2xl sm:rounded-2xl border-border/80 bg-card/98 shadow-2xl overflow-hidden">
        <!-- Header -->
        <div class="px-3.5 py-2.5 border-b border-border/70 flex items-center justify-between gap-2 shrink-0">
          <div class="flex items-center gap-2 min-w-0">
            <Icon name="users" size={16} class="text-accent-foreground shrink-0" />
            <div class="min-w-0">
              <div class="text-sm font-semibold text-foreground truncate">
                {swarm?.title || "Swarm Board"}
              </div>
              <div class="text-[10px] text-muted-foreground font-mono truncate">
                {swarm?.total_posts ?? 0} posts · {memberCounts.active} ativos · {memberCounts.waiting} aguardando
              </div>
            </div>
          </div>
          <div class="flex items-center gap-1.5 shrink-0">
            <Button
              variant={liveFollow ? "default" : "outline"}
              size="xs"
              onclick={() => (liveFollow = !liveFollow)}
              title="Atualização automática a cada 2.5s"
            >
              <Icon name="activity" size={12} />
              <span class="hidden sm:inline">{liveFollow ? "Ao vivo" : "Pausado"}</span>
            </Button>
            <Button
              variant="outline"
              size="xs"
              disabled={loading}
              onclick={() => void refresh(false)}
              title="Atualizar agora"
            >
              <Icon name="refresh" size={12} />
            </Button>
            <button
              type="button"
              onclick={closeModal}
              class="p-1.5 rounded-lg text-muted-foreground hover:text-foreground hover:bg-muted/80"
              aria-label="Fechar Swarm Board"
            >
              <Icon name="close" size={15} />
            </button>
          </div>
        </div>

        <!-- Tabs -->
        <div class="px-3.5 py-1.5 border-b border-border/60 flex items-center gap-1.5 shrink-0 bg-muted/20">
          <Button
            variant={activeTab === "board" ? "default" : "ghost"}
            size="xs"
            onclick={() => (activeTab = "board")}
          >
            <Icon name="message-circle" size={12} />
            <span>Board ({swarm?.total_posts ?? 0})</span>
          </Button>
          <Button
            variant={activeTab === "members" ? "default" : "ghost"}
            size="xs"
            onclick={() => (activeTab = "members")}
          >
            <Icon name="users" size={12} />
            <span>Membros ({memberCounts.total})</span>
          </Button>
          <Button
            variant={activeTab === "overview" ? "default" : "ghost"}
            size="xs"
            onclick={() => (activeTab = "overview")}
          >
            <Icon name="layers" size={12} />
            <span>Visão Geral</span>
          </Button>
        </div>

        <!-- Body -->
        <div class="flex-1 overflow-y-auto overflow-x-hidden p-3.5 space-y-3 min-h-[240px]">
          {#if errorMsg}
            <div class="rounded-xl border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
              {errorMsg}
            </div>
          {/if}

          {#if loading && !swarm}
            <div class="py-10 text-center text-xs text-muted-foreground">
              Carregando estado do Swarm...
            </div>
          {:else if !swarm || !swarm.has_swarm}
            <div class="py-10 text-center space-y-2">
              <Icon name="users" size={24} class="mx-auto text-muted-foreground/70" />
              <p class="text-xs text-muted-foreground">
                Nenhum Swarm ativo encontrado para esta conversa.
              </p>
              <p class="text-[11px] text-muted-foreground/80">
                Inicie um usando <code>/swarm &lt;tarefa&gt;</code> no composer.
              </p>
            </div>
          {:else if activeTab === "overview"}
            <div class="space-y-3">
              {#if swarm.plan?.goal?.title}
                <div class="rounded-xl border border-border/70 bg-muted/30 p-3 space-y-1">
                  <div class="text-[10px] font-semibold uppercase tracking-wide text-muted-foreground">
                    Objetivo
                  </div>
                  <div class="text-sm font-semibold text-foreground break-words">
                    {swarm.plan.goal.title}
                  </div>
                  {#if swarm.plan.goal.line}
                    <p class="text-xs text-muted-foreground break-words">
                      {swarm.plan.goal.line}
                    </p>
                  {/if}
                </div>
              {/if}

              <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
                <div class="rounded-xl border border-border/70 bg-background/60 p-2.5">
                  <div class="text-[10px] text-muted-foreground">Ativos</div>
                  <div class="text-base font-bold text-foreground tabular-nums">{memberCounts.active}</div>
                </div>
                <div class="rounded-xl border border-border/70 bg-background/60 p-2.5">
                  <div class="text-[10px] text-muted-foreground">Aguardando</div>
                  <div class="text-base font-bold text-foreground tabular-nums">{memberCounts.waiting}</div>
                </div>
                <div class="rounded-xl border border-border/70 bg-background/60 p-2.5">
                  <div class="text-[10px] text-muted-foreground">Encerrados</div>
                  <div class="text-base font-bold text-foreground tabular-nums">{memberCounts.killed}</div>
                </div>
                <div class="rounded-xl border border-border/70 bg-background/60 p-2.5">
                  <div class="text-[10px] text-muted-foreground">Posts</div>
                  <div class="text-base font-bold text-foreground tabular-nums">{swarm.total_posts}</div>
                </div>
              </div>

              {#if swarm.plan?.threads && swarm.plan.threads.length > 0}
                <div class="space-y-2">
                  <div class="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                    Threads de trabalho
                  </div>
                  {#each swarm.plan.threads as th (th.id)}
                    <div class="rounded-xl border border-border/70 bg-muted/25 p-2.5 space-y-1">
                      <div class="text-xs font-semibold text-foreground break-words">{th.title}</div>
                      {#if th.goal}
                        <p class="text-[11px] text-muted-foreground break-words">{th.goal}</p>
                      {/if}
                      {#if th.tasks && th.tasks.length > 0}
                        <div class="flex flex-wrap gap-1 pt-1">
                          {#each th.tasks as taskName}
                            <Badge variant="outline" size="xs">@{taskName}</Badge>
                          {/each}
                        </div>
                      {/if}
                    </div>
                  {/each}
                </div>
              {/if}
            </div>
          {:else if activeTab === "members"}
            <div class="space-y-2">
              {#each swarm.members as m (m.name)}
                {@const st = memberStatus(m)}
                <div class="rounded-xl border border-border/70 bg-muted/25 p-2.5 flex flex-wrap items-center justify-between gap-2">
                  <div class="min-w-0 space-y-0.5">
                    <div class="flex items-center gap-1.5 flex-wrap">
                      <span class="text-xs font-semibold font-mono text-foreground">@{m.name}</span>
                      <Badge variant={st.variant} size="xs">{st.label}</Badge>
                      {#if m.role === "coordinator"}
                        <Badge variant="outline" size="xs">Coordenador</Badge>
                      {/if}
                    </div>
                    <div class="text-[10px] text-muted-foreground font-mono break-all">
                      {m.model || "modelo padrão"} · ws:{m.workspace_mode || "inherit"} · seq #{m.last_read_seq}
                    </div>
                    {#if swarm.plan?.tasks?.[m.name]}
                      <div class="text-[11px] text-muted-foreground break-words">
                        {swarm.plan.tasks[m.name]}
                      </div>
                    {/if}
                  </div>
                  {#if m.conversation_id && m.conversation_id !== conversationId}
                    <Button
                      variant="outline"
                      size="xs"
                      onclick={() => {
                        onOpenWorker(m.conversation_id, `@${m.name}`);
                        closeModal();
                      }}
                    >
                      <Icon name="link" size={11} />
                      <span>Abrir conversa</span>
                    </Button>
                  {/if}
                </div>
              {/each}
            </div>
          {:else}
            <div class="space-y-2.5">
              <div class="space-y-2">
                <Input
                  bind:value={searchQuery}
                  placeholder="Filtrar posts do board..."
                  class="h-8 text-xs"
                />
                <div class="flex flex-wrap gap-1">
                  <button
                    type="button"
                    onclick={() => (memberFilter = "all")}
                    class="px-2 py-0.5 rounded-full border text-[10px] font-mono transition {memberFilter === 'all'
                      ? 'bg-accent border-[var(--accent-border)] text-foreground font-semibold'
                      : 'bg-muted/40 border-border text-muted-foreground hover:text-foreground'}"
                  >
                    Todos
                  </button>
                  {#each swarm.members as m (m.name)}
                    <button
                      type="button"
                      onclick={() => (memberFilter = m.name)}
                      class="px-2 py-0.5 rounded-full border text-[10px] font-mono transition {memberFilter === m.name
                        ? 'bg-accent border-[var(--accent-border)] text-foreground font-semibold'
                        : 'bg-muted/40 border-border text-muted-foreground hover:text-foreground'}"
                    >
                      @{m.name}
                    </button>
                  {/each}
                </div>
              </div>

              {#if filteredPosts.length === 0}
                <div class="py-6 text-center text-xs text-muted-foreground">
                  Nenhum post encontrado para o filtro atual.
                </div>
              {:else}
                <div class="space-y-2">
                  {#each filteredPosts as post (post.seq)}
                    <div class="rounded-xl border border-border/70 bg-muted/20 p-2.5 space-y-1.5">
                      <div class="flex items-center justify-between gap-2 flex-wrap">
                        <div class="flex items-center gap-1.5 flex-wrap">
                          <span class="text-[10px] font-mono text-muted-foreground">#{post.seq}</span>
                          <span class="text-xs font-semibold font-mono text-foreground">@{post.agent}</span>
                          {#if post.is_done}
                            <Badge variant="accent" size="xs">done</Badge>
                          {/if}
                          {#if post.kind && post.kind !== "post"}
                            <Badge variant="outline" size="xs">{post.kind}</Badge>
                          {/if}
                        </div>
                        {#if post.time}
                          <span class="text-[10px] font-mono text-muted-foreground">{post.time}</span>
                        {/if}
                      </div>
                      {#if post.mentions && post.mentions.length > 0}
                        <div class="flex flex-wrap gap-1">
                          {#each post.mentions as mt}
                            <span class="text-[10px] font-mono px-1.5 py-0.5 rounded bg-accent/40 text-accent-foreground">
                              @{mt}
                            </span>
                          {/each}
                        </div>
                      {/if}
                      <div class="markdown-body text-xs break-words overflow-x-auto">
                        {@html renderMarkdown(post.text)}
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}
            </div>
          {/if}
        </div>
      </Card>
    </div>
  </div>
{/if}
