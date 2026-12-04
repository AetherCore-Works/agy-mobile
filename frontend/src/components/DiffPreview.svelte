<script lang="ts">
  import Icon from "./Icon.svelte";
  import type { ApprovalDiffHunk } from "../lib/api";

  let { diffs = [] }: { diffs: ApprovalDiffHunk[] } = $props();

  let collapsed = $state<Record<number, boolean>>({});

  function toggle(idx: number) {
    collapsed = { ...collapsed, [idx]: !collapsed[idx] };
  }

  function diffLines(hunk: ApprovalDiffHunk): string[] {
    if (hunk.unified && hunk.unified.trim() !== "") {
      return hunk.unified.split("\n");
    }
    const out: string[] = [];
    if (hunk.old_text) {
      for (const l of hunk.old_text.replace(/\r\n/g, "\n").split("\n")) {
        out.push("-" + l);
      }
    }
    if (hunk.new_text) {
      for (const l of hunk.new_text.replace(/\r\n/g, "\n").split("\n")) {
        out.push("+" + l);
      }
    }
    return out;
  }

  function lineClass(line: string): string {
    if (line.startsWith("+") && !line.startsWith("+++")) {
      return "bg-emerald-500/12 text-emerald-300";
    }
    if (line.startsWith("-") && !line.startsWith("---")) {
      return "bg-rose-500/12 text-rose-300";
    }
    if (line.startsWith("@@")) {
      return "bg-sky-500/10 text-sky-300";
    }
    return "text-muted-foreground";
  }
</script>

{#if diffs.length > 0}
  <div class="space-y-1.5 max-w-full">
    {#each diffs as hunk, idx (idx)}
      {@const isCollapsed = Boolean(collapsed[idx])}
      {@const lines = diffLines(hunk)}
      <div class="rounded-xl border border-border bg-background/85 overflow-hidden max-w-full">
        <button
          type="button"
          onclick={() => toggle(idx)}
          class="w-full px-2.5 py-1.5 bg-muted/70 hover:bg-muted flex items-center justify-between gap-2 text-left text-[11px] font-mono text-foreground transition-colors"
        >
          <span class="flex items-center gap-1.5 min-w-0">
            <Icon name="file" size={12} class="text-accent-foreground shrink-0" />
            <span class="truncate">{hunk.path || `Alteração #${idx + 1}`}</span>
          </span>
          <Icon
            name={isCollapsed ? "chevron-down" : "chevron-up"}
            size={12}
            class="text-muted-foreground shrink-0"
          />
        </button>

        {#if !isCollapsed && lines.length > 0}
          <div class="max-w-full overflow-x-auto max-h-56 overflow-y-auto py-1 font-mono text-[11px] leading-relaxed">
            {#each lines as line, lineIdx (lineIdx)}
              <div class="px-2.5 whitespace-pre min-w-max {lineClass(line)}">{line || " "}</div>
            {/each}
          </div>
        {/if}
      </div>
    {/each}
  </div>
{/if}
