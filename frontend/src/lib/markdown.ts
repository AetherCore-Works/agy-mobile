import DOMPurify from 'dompurify';
import { marked } from 'marked';
import { escapeHtml, formatLangLabel, highlightCode } from './highlight';

export const COPY_ICON_SVG =
  '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2"></path><rect x="8" y="2" width="8" height="4" rx="1" ry="1"></rect></svg>';

export const CHECK_ICON_SVG =
  '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="20 6 9 17 4 12"></polyline></svg>';

const mdRenderer = new marked.Renderer();
mdRenderer.code = ({ text, lang }: { text: string; lang?: string }) => {
  const isDiff = lang === 'diff' || (/^(---|\+\+\+|@@ )/m.test(text) && /^[+-]/m.test(text));
  if (isDiff) {
    const linesHtml = text
      .split('\n')
      .map((line) => {
        const esc = escapeHtml(line) || ' ';
        if (line.startsWith('+') && !line.startsWith('+++')) {
          return `<div class="diff-add px-3 whitespace-pre min-w-max">${esc}</div>`;
        }
        if (line.startsWith('-') && !line.startsWith('---')) {
          return `<div class="diff-del px-3 whitespace-pre min-w-max">${esc}</div>`;
        }
        if (line.startsWith('@@')) {
          return `<div class="diff-hunk px-3 font-semibold whitespace-pre min-w-max">${esc}</div>`;
        }
        return `<div class="diff-ctx px-3 whitespace-pre min-w-max">${esc}</div>`;
      })
      .join('');
    return `<details open class="code-block diff-box"><summary class="code-block-header cursor-pointer"><span class="code-lang">Diff Visual</span><button type="button" class="code-copy-btn" data-copy-code title="Copiar diff">${COPY_ICON_SVG}<span>Copiar</span></button></summary><div class="diff-lines overflow-x-auto text-[11.5px] font-mono py-2 leading-5">${linesHtml}</div></details>`;
  }
  const label = escapeHtml(formatLangLabel(lang));
  const highlighted = highlightCode(text, lang);
  return `<div class="code-block"><div class="code-block-header"><span class="code-lang">${label}</span><button type="button" class="code-copy-btn" data-copy-code title="Copiar código">${COPY_ICON_SVG}<span>Copiar</span></button></div><pre><code class="language-${escapeHtml(lang || '')}">${highlighted}</code></pre></div>`;
};

const INLINE_LATEX_SYMBOLS: Record<string, string> = {
  '\\rightarrow': '→',
  '\\to': '→',
  '\\leftarrow': '←',
  '\\leftrightarrow': '↔',
  '\\Rightarrow': '⇒',
  '\\Leftarrow': '⇐',
  '\\Leftrightarrow': '⇔',
  '\\uparrow': '↑',
  '\\downarrow': '↓',
  '\\times': '×',
  '\\approx': '≈',
  '\\neq': '≠',
  '\\le': '≤',
  '\\leq': '≤',
  '\\ge': '≥',
  '\\geq': '≥',
  '\\pm': '±',
  '\\cdot': '·',
  '\\infty': '∞',
  '\\checkmark': '✓',
  '\\bullet': '•',
};

/**
 * Normalizes plain-text user messages so pasted/reloaded multiline snippets
 * never display spurious leading blank lines or mismatched initial indentation
 * under `white-space: pre-wrap`.
 */
export function normalizeUserMessageText(raw: string): string {
  if (!raw) return '';
  const unified = raw.replace(/\r\n?/g, '\n');
  const lines = unified.split('\n');

  let start = 0;
  while (start < lines.length && lines[start].trim() === '') start++;
  let end = lines.length - 1;
  while (end >= start && lines[end].trim() === '') end--;
  if (start > end) return '';

  const sliced = lines.slice(start, end + 1);
  if (sliced.length === 1) {
    return sliced[0].trim();
  }

  let commonPrefix: string | null = null;
  for (const line of sliced) {
    if (line.trim() === '') continue;
    const match = line.match(/^[ \t]*/);
    const indent = match ? match[0] : '';
    if (commonPrefix === null) {
      commonPrefix = indent;
    } else {
      let k = 0;
      const limit = Math.min(commonPrefix.length, indent.length);
      while (k < limit && commonPrefix[k] === indent[k]) k++;
      commonPrefix = commonPrefix.slice(0, k);
    }
    if (commonPrefix === '') break;
  }

  const prefixLen = commonPrefix ? commonPrefix.length : 0;
  const dedented =
    prefixLen > 0
      ? sliced.map((line) => (line.trim() === '' ? '' : line.slice(prefixLen)))
      : [...sliced];

  dedented[0] = dedented[0].replace(/^[ \t]+/, '');
  dedented[dedented.length - 1] = dedented[dedented.length - 1].replace(/[ \t]+$/, '');
  return dedented.join('\n');
}

interface FenceState {
  char: '`' | '~';
  len: number;
  indent: string;
}

function parseOpeningFence(line: string): FenceState | null {
  const m = line.match(/^([ ]{0,3})(`{3,}|~{3,})([^\n]*)$/);
  if (!m) return null;
  const char = m[2][0] as '`' | '~';
  const info = m[3];
  // CommonMark: backtick fence info strings cannot contain backticks.
  if (char === '`' && info.includes('`')) return null;
  return { char, len: m[2].length, indent: m[1] };
}

function isClosingFence(line: string, fence: FenceState): boolean {
  const m = line.match(/^[ ]{0,3}(`{3,}|~{3,})[ \t]*$/);
  if (!m) return false;
  return m[1][0] === fence.char && m[1].length >= fence.len;
}

function isPartialClosingFence(line: string, fence: FenceState): boolean {
  const m = line.match(/^[ ]{0,3}(`+|~+)[ \t]*$/);
  if (!m) return false;
  return m[1][0] === fence.char && m[1].length < fence.len;
}

function findOpenFence(lines: string[]): FenceState | null {
  let openFence: FenceState | null = null;
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (!openFence) {
      const opened = parseOpeningFence(line);
      if (opened) {
        openFence = opened;
      }
    } else if (isClosingFence(line, openFence)) {
      openFence = null;
    }
  }
  return openFence;
}

/**
 * Ensures any still-open fenced code block is terminated before appending
 * trailing Markdown (such as an error blockquote on stream abort).
 */
export function closeOpenMarkdownFence(raw: string): string {
  if (!raw) return '';
  const unified = raw.replace(/\r\n?/g, '\n');
  const lines = unified.split('\n');
  const openFence = findOpenFence(lines);
  if (!openFence) return unified;
  const lastIdx = lines.length - 1;
  if (isPartialClosingFence(lines[lastIdx], openFence)) {
    lines[lastIdx] = openFence.indent + openFence.char.repeat(openFence.len);
  } else {
    lines.push(openFence.indent + openFence.char.repeat(openFence.len));
  }
  return lines.join('\n');
}

/**
 * Stabilizes Markdown while streaming:
 * - Normalizes CRLF and trims leading blank lines so no initial gap flashes.
 * - Auto-closes still-open fenced code blocks (``` / ~~~) so unclosed code
 *   never breaks layout or corrupts inline parsing.
 * - Suppresses trailing partial fence delimiters (e.g. `` or ~~) mid-stream.
 */
export function prepareStreamingMarkdown(raw: string, streaming = false): string {
  if (!raw) return '';
  const unified = raw.replace(/\r\n?/g, '\n').replace(/^(?:[ \t]*\n)+/, '');
  if (!unified || !streaming) return unified;

  const closed = closeOpenMarkdownFence(unified);
  if (closed !== unified) {
    return closed;
  }

  const lines = unified.split('\n');
  if (/^[ ]{0,3}(?:``|~~)[ \t]*$/.test(lines[lines.length - 1])) {
    lines.pop();
    return lines.join('\n');
  }

  return unified;
}

/**
 * Replaces standalone inline LaTeX symbol tokens (e.g. $\rightarrow$ -> →)
 * outside fenced code blocks (``` / ~~~) and inline code spans.
 */
function normalizeInlineLatexSymbols(text: string): string {
  const lines = text.split('\n');
  let openFence: FenceState | null = null;

  return lines
    .map((line) => {
      if (!openFence) {
        const opened = parseOpeningFence(line);
        if (opened) {
          openFence = opened;
          return line;
        }
      } else {
        if (isClosingFence(line, openFence)) {
          openFence = null;
        }
        return line;
      }

      if (!line.includes('$')) return line;
      return line
        .split(/(`+[^`]*?`+)/g)
        .map((segment, idx) =>
          idx % 2 === 1
            ? segment
            : segment.replace(
                /\$\s*(\\[a-zA-Z]+)\s*\$/g,
                (full, cmd) => INLINE_LATEX_SYMBOLS[cmd] ?? full,
              ),
        )
        .join('');
    })
    .join('\n');
}

const PURIFY_CONFIG = {
  ADD_TAGS: ['svg', 'path', 'rect', 'polyline'],
  ADD_ATTR: [
    'data-copy-code',
    'viewBox',
    'fill',
    'stroke',
    'stroke-width',
    'stroke-linecap',
    'stroke-linejoin',
    'aria-hidden',
    'open',
    'target',
    'rel',
  ],
  FORBID_TAGS: ['script', 'iframe', 'object', 'embed', 'form', 'input', 'textarea', 'base', 'meta', 'style'],
  FORBID_ATTR: ['onerror', 'onload', 'onclick', 'onmouseover', 'onfocus', 'onblur', 'srcdoc'],
};

export function renderMarkdown(text: string, opts?: { streaming?: boolean }): string {
  const prepared = prepareStreamingMarkdown(text || '', Boolean(opts?.streaming));
  const normalized = normalizeInlineLatexSymbols(prepared);
  const rawHtml = marked.parse(normalized, { async: false, gfm: true, renderer: mdRenderer }) as string;
  return DOMPurify.sanitize(rawHtml, PURIFY_CONFIG);
}

export async function copyTextSafe(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fallback below for non-HTTPS LAN origins
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

export function extractCodeFromCopyButton(btn: HTMLButtonElement): string {
  const block = btn.closest('.code-block');
  if (!block) return '';
  const codeEl = block.querySelector('pre code');
  if (codeEl) return codeEl.textContent ?? '';
  const diffEl = block.querySelector('.diff-lines');
  if (diffEl) {
    return Array.from(diffEl.children)
      .map((line) => line.textContent ?? '')
      .join('\n');
  }
  return '';
}
