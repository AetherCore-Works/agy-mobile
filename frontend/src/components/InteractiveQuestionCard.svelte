<script lang="ts">
  import { fly } from "svelte/transition";
  import { cubicOut } from "svelte/easing";
  import Icon from "./Icon.svelte";
  import { Button } from "../lib/components/ui/button/index.js";
  import { Card } from "../lib/components/ui/card/index.js";
  import { Badge } from "../lib/components/ui/badge/index.js";
  import type { QuestionItem, QuestionNeededState } from "../lib/api";

  let {
    question,
    submitting = false,
    errorText = "",
    roundNumber = 0,
    onSubmit,
    onSkip,
    onCancel,
  }: {
    question: QuestionNeededState;
    submitting?: boolean;
    errorText?: string;
    roundNumber?: number;
    onSubmit: (content: Record<string, string | string[]>) => void;
    onSkip: () => void;
    onCancel?: () => void;
  } = $props();

  function isRecommendedOption(opt: { title: string; recommended?: boolean }): boolean {
    return Boolean(opt.recommended) || /^\s*\(recommended\)/i.test(opt.title);
  }

  function cleanOptionTitle(title: string): string {
    return title.replace(/^\s*\(recommended\)\s*/i, "").trim() || title;
  }

  let singleAnswers = $state<Record<string, string>>({});
  let multiAnswers = $state<Record<string, string[]>>({});
  let otherAnswers = $state<Record<string, string>>({});
  let lastReqId = "";

  $effect(() => {
    if (question.request_id !== lastReqId) {
      lastReqId = question.request_id;
      singleAnswers = {};
      multiAnswers = {};
      otherAnswers = {};
    }
  });

  function selectSingle(q: QuestionItem, optConst: string) {
    singleAnswers = { ...singleAnswers, [q.key]: optConst };
    if (q.other_key && otherAnswers[q.other_key]) {
      otherAnswers = { ...otherAnswers, [q.other_key]: "" };
    }
  }

  function toggleMulti(q: QuestionItem, optConst: string) {
    const prev = multiAnswers[q.key] ?? [];
    const next = prev.includes(optConst)
      ? prev.filter((item) => item !== optConst)
      : [...prev, optConst];
    multiAnswers = { ...multiAnswers, [q.key]: next };
  }

  function handleOtherInput(q: QuestionItem, value: string) {
    if (!q.other_key) return;
    otherAnswers = { ...otherAnswers, [q.other_key]: value };
    if (!q.is_multi_select && value.trim() && singleAnswers[q.key]) {
      const next = { ...singleAnswers };
      delete next[q.key];
      singleAnswers = next;
    }
  }

  let hasAnyAnswer = $derived.by(() => {
    for (const q of question.questions) {
      if (q.is_multi_select) {
        if ((multiAnswers[q.key]?.length ?? 0) > 0) return true;
      } else if (singleAnswers[q.key]) {
        return true;
      }
      if (q.allow_other && q.other_key && otherAnswers[q.other_key]?.trim()) {
        return true;
      }
    }
    return false;
  });

  function handleSubmit() {
    const content: Record<string, string | string[]> = {};
    for (const q of question.questions) {
      if (q.is_multi_select) {
        const picked = multiAnswers[q.key] ?? [];
        if (picked.length > 0) content[q.key] = picked;
      } else if (singleAnswers[q.key]) {
        content[q.key] = singleAnswers[q.key];
      }
      if (q.allow_other && q.other_key) {
        const txt = (otherAnswers[q.other_key] ?? "").trim();
        if (txt) content[q.other_key] = txt;
      }
    }
    onSubmit(content);
  }
</script>

<div transition:fly={{ y: 12, duration: 180, easing: cubicOut }}>
  <Card class="p-3 bg-accent/35 border-[var(--accent-border)] space-y-2.5">
    <div class="flex items-center justify-between gap-2 text-xs font-semibold text-foreground">
      <div class="flex items-center gap-1.5 min-w-0">
        <Icon name="sparkles" size={14} class="text-accent-foreground shrink-0" />
        <span class="truncate">{question.message || "Pergunta interativa do AGY"}</span>
      </div>
      <div class="flex items-center gap-1.5 shrink-0">
        <Badge variant="accent" size="xs">
          {roundNumber > 0 ? `Entrevista #${roundNumber}` : "Interativo"}
        </Badge>
        {#if onCancel}
          <button
            type="button"
            disabled={submitting}
            onclick={onCancel}
            title="Encerrar entrevista (cancel)"
            aria-label="Encerrar entrevista"
            class="p-1 rounded-md text-muted-foreground hover:text-foreground hover:bg-muted/80 transition"
          >
            <Icon name="close" size={13} />
          </button>
        {/if}
      </div>
    </div>

    <div class="space-y-3 max-h-[46vh] overflow-y-auto pr-0.5">
      {#each question.questions as q, idx (q.key)}
        <div class="space-y-1.5 rounded-xl bg-background/60 border border-border/70 p-2.5">
          <div class="flex items-start justify-between gap-2">
            <p class="text-xs font-medium text-foreground leading-snug break-words">
              {idx + 1}. {q.title}
            </p>
            {#if q.is_multi_select}
              <span class="text-[10px] text-muted-foreground shrink-0">Múltipla</span>
            {/if}
          </div>

          {#if q.options.length > 0}
            <div class="space-y-1.5">
              {#each q.options as opt (opt.const)}
                {@const isSelected = q.is_multi_select
                  ? (multiAnswers[q.key] ?? []).includes(opt.const)
                  : singleAnswers[q.key] === opt.const}
                {@const isRec = isRecommendedOption(opt)}
                <button
                  type="button"
                  disabled={submitting}
                  onclick={() =>
                    q.is_multi_select
                      ? toggleMulti(q, opt.const)
                      : selectSingle(q, opt.const)}
                  class="w-full text-left px-2.5 py-2 rounded-lg border text-xs transition flex items-start gap-2 min-h-[36px] {isSelected
                    ? 'bg-accent/70 border-[var(--accent-border)] text-foreground font-medium'
                    : isRec
                      ? 'bg-accent/25 border-[var(--accent-border)]/70 text-foreground hover:bg-accent/40'
                      : 'bg-muted/40 border-border/70 text-muted-foreground hover:text-foreground hover:bg-muted/70'}"
                >
                  <span
                    class="mt-0.5 w-4 h-4 shrink-0 border flex items-center justify-center {q.is_multi_select
                      ? 'rounded'
                      : 'rounded-full'} {isSelected
                      ? 'border-[var(--accent-border)] bg-primary text-primary-foreground'
                      : 'border-border bg-background'}"
                  >
                    {#if isSelected}
                      <Icon name="check" size={11} />
                    {/if}
                  </span>
                  <span class="flex-1 break-words leading-snug">{cleanOptionTitle(opt.title)}</span>
                  {#if isRec}
                    <Badge variant="accent" size="xs" class="shrink-0 mt-0.5">Recomendado</Badge>
                  {/if}
                </button>
              {/each}
            </div>
          {/if}

          {#if q.is_free_text || (q.options.length === 0 && q.allow_other)}
            <input
              type="text"
              disabled={submitting}
              value={otherAnswers[q.other_key || q.key] ?? ""}
              oninput={(e) =>
                handleOtherInput(
                  { ...q, other_key: q.other_key || q.key, allow_other: true },
                  (e.currentTarget as HTMLInputElement).value,
                )}
              placeholder="Digite sua resposta..."
              class="w-full rounded-lg border border-border bg-background/80 px-2.5 py-1.5 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            />
          {:else if q.allow_other && q.other_key}
            <input
              type="text"
              disabled={submitting}
              value={otherAnswers[q.other_key] ?? ""}
              oninput={(e) =>
                handleOtherInput(q, (e.currentTarget as HTMLInputElement).value)}
              placeholder="Ou digite uma resposta personalizada..."
              class="w-full rounded-lg border border-border bg-background/80 px-2.5 py-1.5 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            />
          {/if}
        </div>
      {/each}
    </div>

    {#if errorText}
      <p class="text-[11px] text-destructive">{errorText}</p>
    {/if}

    <div class="flex items-center justify-end gap-2 pt-0.5">
      <Button
        variant="outline"
        size="sm"
        disabled={submitting}
        onclick={onSkip}
      >
        Pular
      </Button>
      <Button
        variant="default"
        size="sm"
        disabled={submitting || !hasAnyAnswer}
        onclick={handleSubmit}
      >
        <Icon name="send" size={13} />
        <span>{submitting ? "Enviando..." : "Enviar respostas"}</span>
      </Button>
    </div>
  </Card>
</div>
