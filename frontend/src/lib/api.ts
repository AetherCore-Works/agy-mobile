export type PermissionMode = 'readonly' | 'copilot' | 'auto' | 'autonomous';
export type LaunchMode = 'panel' | 'silent';

export interface ModelInfo {
  id: string;
  name: string;
  type: 'cloud' | 'local';
  badge: string;
}

export interface ConversationSummary {
  id: string;
  title: string;
  updated_at: string;
  engine: 'agy' | 'ollama';
  model?: string;
  message_count?: number;
  pinned?: boolean;
  tag?: string;
  tag_color?: string;
  custom_title?: string;
}

export interface ConversationMetaPatch {
  pinned?: boolean;
  custom_title?: string;
  tag?: string;
  tag_color?: string;
}

export interface ToolTimelineEntry {
  name: string;
  preview?: string;
  state: string;
  duration_ms?: number;
}

export interface ACPCommandItem {
  name: string;
  description: string;
  category: 'native' | 'skill';
}

export interface AutoApprovedAction {
  tool: string;
  command?: string;
  files?: string[];
  diffs?: ApprovalDiffHunk[];
  reason?: string;
  timestamp: string;
}

export interface TurnUsageInfo {
  input_tokens?: number;
  output_tokens?: number;
  context_used_pct?: number;
  context_window_size?: number;
  tier_name?: string;
}

export interface SwarmThread {
  id: string;
  title: string;
  goal: string;
  tasks: string[];
}

export interface SwarmPlan {
  goal: {
    title: string;
    line: string;
  };
  tasks: Record<string, string>;
  threads: SwarmThread[];
}

export interface SwarmMember {
  name: string;
  conversation_id: string;
  role: string;
  phase: string;
  desired_state: string;
  model: string;
  workspace_mode: string;
  last_read_seq: number;
  killed: boolean;
}

export interface SwarmBoardPost {
  seq: number;
  agent: string;
  text: string;
  time?: string;
  kind?: string;
  request_id?: string;
  mentions?: string[];
  is_done?: boolean;
}

export interface SwarmState {
  has_swarm: boolean;
  conversation_id: string;
  swarm_id?: string;
  backend?: string;
  title?: string;
  created_at?: string;
  plan?: SwarmPlan;
  members: SwarmMember[];
  posts: SwarmBoardPost[];
  total_posts: number;
  latest_seq: number;
  active_count: number;
}

export interface ChatMessage {
  role: 'user' | 'agent';
  content: string;
  attached_files?: string[];
  outbox_files?: string[];
  tool_timeline?: ToolTimelineEntry[];
  auto_approved_actions?: AutoApprovedAction[];
  turn_usage?: TurnUsageInfo;
  job_id?: string;
  feedback?: 'up' | 'down' | null;
}

export interface SlashCommandItem {
  id: string;
  command: string;
  description: string;
  prompt_template: string;
  model: string;
  auto_submit: boolean;
  sort_order: number;
  created_at?: string;
  updated_at?: string;
}

export interface SlashCommandPayload {
  command: string;
  description: string;
  prompt_template: string;
  model?: string;
  auto_submit: boolean;
  sort_order?: number;
}

export interface GatewaySettings {
  default_permission_mode: PermissionMode;
  default_model: string;
  default_effort: string;
  theme_mode?: 'dark' | 'light';
  theme_palette?: 'sky' | 'emerald' | 'violet' | 'indigo' | 'amber' | 'rose';
  launch_mode?: LaunchMode;
  launch_mode_configured?: boolean;
  hitl_approval_timeout_sec?: number;
}

export interface OutboxFile {
  name: string;
  size: number;
  mtime: number;
}

export interface WatchdogState {
  online: boolean | null;
  last_checked: string | null;
  last_seen_online: string | null;
  uptime_checks: number;
  downtime_events: number;
}

export async function fetchStatus(): Promise<{ online: boolean; mode?: string; active_os?: string; active_host_id?: string; host_name?: string; target_host: string; target_user: string; wol_mac?: string; unread_alerts?: number; pending_evolution?: number }> {
  const res = await fetch('/api/status');
  return res.json();
}

export interface TelemetryData {
  enabled?: boolean;
  gpu: { name: string; vram_used_mb: number; vram_total_mb: number; temp_c: number } | null;
  cpu_temp: number | null;
  ram: { used_mb: number; total_mb: number } | null;
}

export async function fetchWatchdog(): Promise<WatchdogState> {
  const res = await fetch('/api/watchdog');
  return res.json();
}

export async function fetchTelemetry(): Promise<TelemetryData> {
  const res = await fetch('/api/telemetry');
  return res.json();
}

export async function fetchFeatures(): Promise<{
  version: string;
  mode?: string;
  host_name?: string;
  dirs?: { inbox: string; outbox: string };
  features: Record<string, any>;
}> {
  const res = await fetch('/api/features');
  return res.json();
}

export async function triggerWol(): Promise<{ ok: boolean; message: string }> {
  const res = await fetch('/api/wol', { method: 'POST' });
  return res.json();
}

export async function fetchModels(): Promise<ModelInfo[]> {
  const res = await fetch('/api/models');
  const data = await res.json();
  return data.models ?? [];
}

export async function fetchSettings(): Promise<GatewaySettings> {
  const res = await fetch('/api/settings');
  return res.json();
}

export async function updateSettings(patch: Partial<GatewaySettings>): Promise<GatewaySettings> {
  const res = await fetch('/api/settings', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(patch),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err?.detail || `Erro HTTP ${res.status}`);
  }
  return res.json();
}

export async function fetchConversations(
  q = '',
  limit = 40,
  offset = 0,
  engine: '' | 'agy' | 'ollama' = '',
  tag = ''
): Promise<{ conversations: ConversationSummary[]; total: number; has_more: boolean; tags?: string[] }> {
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset) });
  if (q.trim()) params.set('q', q.trim());
  if (engine) params.set('engine', engine);
  if (tag.trim()) params.set('tag', tag.trim());
  const res = await fetch(`/api/conversations?${params}`);
  return res.json();
}

export async function fetchConversation(
  id: string
): Promise<{
  id: string;
  title?: string;
  messages: ChatMessage[];
  active_job_id?: string | null;
  engine?: string;
  pinned?: boolean;
  tag?: string;
  tag_color?: string;
}> {
  const res = await fetch(`/api/conversations/${encodeURIComponent(id)}`);
  if (!res.ok) throw new Error('Conversa não encontrada');
  return res.json();
}

export async function updateConversationMeta(
  id: string,
  patch: ConversationMetaPatch
): Promise<{ conv_id: string; pinned: boolean; custom_title: string; tag: string; tag_color: string }> {
  const res = await fetch(`/api/conversations/${encodeURIComponent(id)}/meta`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(patch),
  });
  if (!res.ok) throw new Error('Falha ao atualizar sessão');
  return res.json();
}

export async function createSnapshot(payload: {
  title: string;
  content_md: string;
  theme_mode: 'dark' | 'light';
  theme_palette: string;
}): Promise<{ id: string; url: string; created_at: string }> {
  const res = await fetch('/api/snapshots', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) throw new Error('Falha ao criar link de snapshot');
  return res.json();
}

export async function deleteConversation(
  id: string
): Promise<{ ok: boolean; deleted_local: boolean; deleted_agy: boolean }> {
  const res = await fetch(`/api/conversations/${encodeURIComponent(id)}`, { method: 'DELETE' });
  if (!res.ok) throw new Error('Falha ao apagar conversa');
  return res.json();
}

export async function uploadFile(file: File): Promise<{ ok: boolean; filename: string; path: string; size: number }> {
  const form = new FormData();
  form.append('file', file);
  const res = await fetch('/api/upload', { method: 'POST', body: form });
  if (!res.ok) throw new Error('Falha no upload');
  return res.json();
}

export async function fetchOutbox(): Promise<OutboxFile[]> {
  const res = await fetch('/api/outbox');
  const data = await res.json();
  return data.files ?? [];
}

export function inboxFileUrl(name: string, inline = false): string {
  const base = `/api/inbox/${encodeURIComponent(name)}`;
  return inline ? `${base}?inline=1` : base;
}

const PREVIEW_IMAGE_EXTS = new Set(['.png', '.jpg', '.jpeg', '.webp', '.gif', '.svg']);

export function classifyAttachmentKind(name: string): 'image' | 'pdf' | 'other' {
  const idx = name.lastIndexOf('.');
  const ext = idx >= 0 ? name.slice(idx).toLowerCase() : '';
  if (PREVIEW_IMAGE_EXTS.has(ext)) return 'image';
  if (ext === '.pdf') return 'pdf';
  return 'other';
}

export function outboxFileUrl(name: string, inline = false): string {
  const base = `/api/outbox/${encodeURIComponent(name)}`;
  return inline ? `${base}?inline=1` : base;
}

export async function fetchSlashCommands(): Promise<SlashCommandItem[]> {
  const res = await fetch('/api/slash-commands');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao carregar comandos slash'));
  const data = (await res.json()) as { commands?: SlashCommandItem[] };
  return data.commands ?? [];
}

export async function createSlashCommand(payload: SlashCommandPayload): Promise<SlashCommandItem> {
  const res = await fetch('/api/slash-commands', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao criar comando slash'));
  const data = (await res.json()) as { command: SlashCommandItem };
  return data.command;
}

export async function updateSlashCommand(id: string, payload: Partial<SlashCommandPayload>): Promise<SlashCommandItem> {
  const res = await fetch(`/api/slash-commands/${encodeURIComponent(id)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao atualizar comando slash'));
  const data = (await res.json()) as { command: SlashCommandItem };
  return data.command;
}

export async function deleteSlashCommand(id: string): Promise<void> {
  const res = await fetch(`/api/slash-commands/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao apagar comando slash'));
}

export async function resetSlashCommands(): Promise<SlashCommandItem[]> {
  const res = await fetch('/api/slash-commands/reset', { method: 'POST' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao restaurar padrões'));
  const data = (await res.json()) as { commands?: SlashCommandItem[] };
  return data.commands ?? [];
}

export async function deleteOutboxFile(name: string): Promise<void> {
  await fetch(`/api/outbox/${encodeURIComponent(name)}`, { method: 'DELETE' });
}

export async function createJob(payload: {
  prompt: string;
  conversation_id: string | null;
  model: string;
  permission_mode: PermissionMode;
  effort?: string;
  sandbox?: boolean;
  additional_dirs?: string[];
  attached_files?: string[];
  slash_command?: string;
}): Promise<{ job_id: string; conversation_id: string | null; engine: string; model?: string; status: string }> {
  const res = await fetch('/api/jobs', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return res.json();
}

export async function cancelJob(jobId: string): Promise<void> {
  await fetch(`/api/jobs/${encodeURIComponent(jobId)}/cancel`, { method: 'POST' });
}

export interface QuestionOption {
  const: string;
  title: string;
  recommended?: boolean;
}

export interface QuestionItem {
  key: string;
  other_key?: string;
  title: string;
  is_multi_select: boolean;
  is_free_text?: boolean;
  options: QuestionOption[];
  allow_other: boolean;
}

export interface QuestionNeededState {
  request_id: string;
  message: string;
  questions: QuestionItem[];
}

export interface ApprovalOption {
  option_id: string;
  name: string;
  kind: string;
  scope?: 'once' | 'session' | 'reject';
}

export interface ApprovalDiffHunk {
  path: string;
  old_text?: string;
  new_text?: string;
  unified?: string;
}

export interface ApprovalNeededState {
  request_id?: string;
  tool: string;
  command: string;
  options?: ApprovalOption[];
  diffs?: ApprovalDiffHunk[];
  timeout_sec?: number;
  expires_at?: string;
}

export interface UsageBucket {
  id: string;
  name: string;
  description?: string;
  window: string;
  remaining_fraction: number;
  remaining_percent: number;
  reset_time?: string;
}

export interface UsageGroup {
  name: string;
  description?: string;
  buckets: UsageBucket[];
}

export interface UsageReport {
  available: boolean;
  fetched_at: string;
  description?: string;
  groups: UsageGroup[];
  raw_text?: string;
  error?: string;
}

export async function getAGYUsage(refresh = false): Promise<UsageReport> {
  const qs = refresh ? '?refresh=1' : '';
  const res = await fetch(`/api/usage${qs}`);
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao consultar cota'));
  return res.json();
}

export async function forkConversation(
  convId: string,
  additionalDirs?: string[],
): Promise<{ ok: boolean; conversation_id: string; source_conversation_id: string }> {
  const res = await fetch(`/api/conversations/${encodeURIComponent(convId)}/fork`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(
      additionalDirs && additionalDirs.length > 0
        ? { additional_dirs: additionalDirs }
        : {},
    ),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao bifurcar conversa'));
  return res.json();
}

export async function compactConversation(
  convId: string,
): Promise<{ ok: boolean; conversation_id: string; output: string }> {
  const res = await fetch(`/api/conversations/${encodeURIComponent(convId)}/compact`, {
    method: 'POST',
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao compactar sessão'));
  return res.json();
}

export async function fetchACPCommands(
  refresh = false,
): Promise<{ commands: ACPCommandItem[]; cached_at: string }> {
  const qs = refresh ? '?refresh=1' : '';
  const res = await fetch(`/api/acp/commands${qs}`);
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao listar comandos ACP'));
  return res.json();
}

export async function fetchSwarmState(
  convId: string,
  afterSeq = 0,
): Promise<SwarmState> {
  const qs = afterSeq > 0 ? `?after_seq=${encodeURIComponent(String(afterSeq))}` : '';
  const res = await fetch(`/api/conversations/${encodeURIComponent(convId)}/swarm${qs}`);
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao consultar board do Swarm'));
  return res.json();
}

export async function respondToJob(
  jobId: string,
  payload: {
    request_id: string;
    action?: 'accept' | 'decline' | 'cancel';
    content?: Record<string, string | string[]>;
    option_id?: string;
  },
): Promise<void> {
  const res = await fetch(`/api/jobs/${encodeURIComponent(jobId)}/respond`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao enviar resposta'));
}

export interface AutomationItem {
  id: string;
  name: string;
  cron_expr: string;
  kind: 'prompt' | 'check';
  prompt: string;
  model: string;
  permission_mode: PermissionMode;
  notify_ntfy: boolean;
  notify_push: boolean;
  notify_on: 'always' | 'error_only';
  enabled: boolean;
  last_run_at: string;
  last_status: string;
  last_summary: string;
  last_job_id: string;
  last_conv_id: string;
  next_run_at: string;
  created_at: string;
  updated_at: string;
}

export interface AlertConfig {
  notify_job_done: boolean;
  notify_long_job_sec: number;
  notify_docker_down: boolean;
  gpu_temp_threshold_c: number;
  disk_free_min_pct: number;
  ntfy_topic: string;
  ntfy_url: string;
  web_push_enabled: boolean;
  notify_desktop: boolean;
  notify_aegys: boolean;
}

export interface AlertEvent {
  id: number;
  source: string;
  severity: 'info' | 'ok' | 'warning' | 'error';
  title: string;
  message: string;
  conv_id?: string;
  job_id?: string;
  read: boolean;
  created_at: string;
}

export interface WebPushStatus {
  supported: boolean;
  pushSupported: boolean;
  subscribed: boolean;
  permission: NotificationPermission;
  isIOS: boolean;
  isAndroid: boolean;
  isStandalone: boolean;
  isSecure: boolean;
}

async function readErrorMessage(res: Response, fallback: string): Promise<string> {
  try {
    const body = await res.json();
    if (body && typeof body.detail === 'string' && body.detail.trim()) {
      return body.detail;
    }
  } catch {
    // ignore
  }
  return `${fallback} (HTTP ${res.status})`;
}

export async function fetchAutomations(): Promise<{ automations: AutomationItem[]; unread_alerts: number }> {
  const res = await fetch('/api/automations');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao carregar automações'));
  return res.json();
}

export async function createAutomation(payload: {
  name: string;
  cron_expr: string;
  kind: 'prompt' | 'check';
  prompt: string;
  model: string;
  permission_mode: PermissionMode;
  notify_ntfy: boolean;
  notify_push: boolean;
  notify_on: 'always' | 'error_only';
  enabled: boolean;
}): Promise<AutomationItem> {
  const res = await fetch('/api/automations', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao criar automação'));
  return res.json();
}

export async function updateAutomation(
  id: string,
  patch: Partial<{
    name: string;
    cron_expr: string;
    kind: 'prompt' | 'check';
    prompt: string;
    model: string;
    permission_mode: PermissionMode;
    notify_ntfy: boolean;
    notify_push: boolean;
    notify_on: 'always' | 'error_only';
    enabled: boolean;
  }>
): Promise<AutomationItem> {
  const res = await fetch(`/api/automations/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(patch),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao atualizar automação'));
  return res.json();
}

export async function deleteAutomation(id: string): Promise<void> {
  const res = await fetch(`/api/automations/${encodeURIComponent(id)}`, { method: 'DELETE' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao excluir automação'));
}

export async function runAutomationNow(id: string): Promise<void> {
  const res = await fetch(`/api/automations/${encodeURIComponent(id)}/run`, { method: 'POST' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao executar automação'));
}

export async function fetchAlerts(limit = 40): Promise<{
  alerts: AlertEvent[];
  unread_count: number;
  config: AlertConfig;
}> {
  const res = await fetch(`/api/alerts?limit=${limit}`);
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao carregar alertas'));
  return res.json();
}

export async function markAlertsRead(id = 0): Promise<{ unread_count: number }> {
  const res = await fetch('/api/alerts/read', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id }),
  });
  if (!res.ok) throw new Error('Falha ao marcar alertas');
  return res.json();
}

export async function clearAlerts(): Promise<void> {
  await fetch('/api/alerts', { method: 'DELETE' });
}

export async function saveAlertConfig(cfg: AlertConfig): Promise<AlertConfig> {
  const res = await fetch('/api/alerts/config', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(cfg),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao salvar regras'));
  return res.json();
}

export async function sendTestAlert(): Promise<{
  ntfy_sent: boolean;
  ntfy_error?: string;
  push_sent: number;
  push_failed: number;
  push_error?: string;
  desktop_sent: boolean;
  desktop_error?: string;
  browser_live_sent: number;
}> {
  const res = await fetch('/api/alerts/test', { method: 'POST' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha no alerta de teste'));
  return res.json();
}

function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64String.length % 4)) % 4);
  const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/');
  const rawData = window.atob(base64);
  const buffer = new ArrayBuffer(rawData.length);
  const outputArray = new Uint8Array(buffer);
  for (let i = 0; i < rawData.length; ++i) {
    outputArray[i] = rawData.charCodeAt(i);
  }
  return outputArray;
}

export function getMobilePlatformInfo() {
  if (typeof window === 'undefined' || typeof navigator === 'undefined') {
    return { isIOS: false, isAndroid: false, isStandalone: false, isSecure: false };
  }
  const ua = navigator.userAgent || '';
  const isIOS =
    /iPad|iPhone|iPod/.test(ua) ||
    (navigator.platform === 'MacIntel' && (navigator.maxTouchPoints || 0) > 1);
  const isAndroid = /Android/i.test(ua);
  const isStandalone =
    (window.navigator as { standalone?: boolean }).standalone === true ||
    window.matchMedia?.('(display-mode: standalone)').matches === true;
  return {
    isIOS,
    isAndroid,
    isStandalone,
    isSecure: Boolean(window.isSecureContext),
  };
}

export async function registerGatewayServiceWorker(): Promise<ServiceWorkerRegistration | null> {
  if (typeof window === 'undefined' || !window.isSecureContext || !('serviceWorker' in navigator)) {
    return null;
  }
  try {
    return await navigator.serviceWorker.register('/sw.js', { scope: '/' });
  } catch {
    return null;
  }
}

export async function getWebPushStatus(): Promise<WebPushStatus> {
  const plat = getMobilePlatformInfo();
  const supported = plat.isSecure && 'Notification' in window;
  const pushSupported = supported && 'serviceWorker' in navigator && 'PushManager' in window;
  if (!supported) {
    return {
      supported: false,
      pushSupported: false,
      subscribed: false,
      permission: 'default',
      ...plat,
    };
  }
  const permission = Notification.permission;
  let subscribed = false;
  if (pushSupported) {
    try {
      const reg = await navigator.serviceWorker.getRegistration('/sw.js');
      const sub = reg ? await reg.pushManager.getSubscription() : null;
      subscribed = Boolean(sub);
    } catch {
      subscribed = false;
    }
  }
  return { supported: true, pushSupported, subscribed, permission, ...plat };
}

export async function enableBrowserWebPush(): Promise<{ mode: 'push' | 'foreground'; note?: string }> {
  const plat = getMobilePlatformInfo();
  if (plat.isIOS && !plat.isStandalone) {
    throw new Error('No iPhone/iPad: toque em Compartilhar -> "Adicionar à Tela de Início" no Safari e abra pelo ícone instalado para ativar alertas.');
  }
  if (!window.isSecureContext) {
    throw new Error('Notificações do sistema no celular exigem rota segura HTTPS / domínio próprio (ou localhost no PC).');
  }
  if (!('Notification' in window)) {
    throw new Error('Este navegador não suporta a API Web Notification.');
  }
  const perm = await Notification.requestPermission();
  if (perm !== 'granted') {
    throw new Error('Permissão de notificação negada no navegador.');
  }

  if (!('serviceWorker' in navigator) || !('PushManager' in window)) {
    return { mode: 'foreground', note: 'Ativo enquanto a aba estiver aberta (Push em segundo plano indisponível).' };
  }

  try {
    const reg = await navigator.serviceWorker.register('/sw.js', { scope: '/' });
    await navigator.serviceWorker.ready;

    const keyRes = await fetch('/api/push/vapid-public-key');
    if (!keyRes.ok) throw new Error('Falha ao obter chave VAPID');
    const { public_key } = (await keyRes.json()) as { public_key: string };

    let sub = await reg.pushManager.getSubscription();
    if (!sub) {
      sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(public_key),
      });
    }
    const subRes = await fetch('/api/push/subscribe', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(sub.toJSON()),
    });
    if (!subRes.ok) throw new Error('Falha ao registrar inscrição push no servidor');
    return { mode: 'push' };
  } catch (err: any) {
    return {
      mode: 'foreground',
      note: err?.message || 'Notificações no navegador ativas com a aba aberta.',
    };
  }
}

export async function disableBrowserWebPush(): Promise<void> {
  if (!('serviceWorker' in navigator)) return;
  const reg = await navigator.serviceWorker.getRegistration('/sw.js');
  const sub = reg ? await reg.pushManager.getSubscription() : null;
  if (!sub) return;
  const endpoint = sub.endpoint;
  await sub.unsubscribe();
  await fetch('/api/push/unsubscribe', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ endpoint }),
  });
}

export function showBrowserNotification(ev: AlertEvent, onOpenConv?: (convId: string) => void): void {
  if (typeof window === 'undefined' || !('Notification' in window)) return;
  if (Notification.permission !== 'granted') return;
  const tag = `agy-alert-${ev.id}`;
  const icon = '/static/icon-192.png';
  try {
    const n = new Notification(ev.title, {
      body: ev.message,
      icon,
      badge: icon,
      tag,
    });
    n.onclick = () => {
      window.focus();
      if (ev.conv_id && onOpenConv) {
        onOpenConv(ev.conv_id);
      }
      n.close();
    };
  } catch {
    if ('serviceWorker' in navigator) {
      void navigator.serviceWorker
        .getRegistration('/sw.js')
        .then((reg) =>
          reg?.showNotification(ev.title, {
            body: ev.message,
            icon,
            badge: icon,
            tag,
            data: { url: ev.conv_id ? `/?conv=${ev.conv_id}` : '/' },
          }),
        )
        .catch(() => {});
    }
  }
}

export async function transcribeAudio(audioBlob: Blob, filename = 'voice.webm'): Promise<string> {
  const form = new FormData();
  form.append('file', audioBlob, filename);
  const res = await fetch('/api/transcribe', {
    method: 'POST',
    body: form,
  });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, 'Falha na transcrição de áudio'));
  }
  const data = (await res.json()) as { text?: string };
  return (data.text || '').trim();
}

// --- Security & PIN / Token / WebAuthn Auth ---

export interface WebAuthnCredItem {
  id: string;
  credential_id: string;
  label: string;
  created_at: string;
}

export interface AuthStatus {
  enabled: boolean;
  authenticated: boolean;
  has_pin: boolean;
  has_env_token: boolean;
  webauthn_count: number;
  credentials?: WebAuthnCredItem[];
}

function b64urlToBytes(b64url: string): Uint8Array {
  const pad = '='.repeat((4 - (b64url.length % 4)) % 4);
  const b64 = (b64url + pad).replace(/-/g, '+').replace(/_/g, '/');
  const raw = atob(b64);
  const out = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

function bytesToB64url(buf: ArrayBuffer | Uint8Array): string {
  const bytes = buf instanceof Uint8Array ? buf : new Uint8Array(buf);
  let bin = '';
  for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
}

export async function fetchAuthStatus(): Promise<AuthStatus> {
  const res = await fetch('/api/auth/status');
  return res.json();
}

export async function loginWithSecret(secret: string): Promise<void> {
  const res = await fetch('/api/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token: secret, pin: secret }),
  });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, 'PIN ou token inválido'));
  }
}

export async function logoutSession(): Promise<{ ok: boolean; authenticated: boolean }> {
  const res = await fetch('/api/auth/logout', { method: 'POST' });
  return res.json();
}

export async function saveAuthPIN(pin: string): Promise<{ ok: boolean; enabled: boolean; has_pin: boolean }> {
  const res = await fetch('/api/auth/pin', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ pin }),
  });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, 'Erro ao salvar PIN'));
  }
  return res.json();
}

export async function registerWebAuthnPasskey(label = 'Dispositivo'): Promise<WebAuthnCredItem> {
  if (!window.PublicKeyCredential) {
    throw new Error('WebAuthn indisponível neste navegador (requer HTTPS ou localhost)');
  }
  const optRes = await fetch('/api/auth/webauthn/register/options', { method: 'POST' });
  if (!optRes.ok) {
    throw new Error(await readErrorMessage(optRes, 'Falha ao gerar desafio WebAuthn'));
  }
  const opts = await optRes.json();
  const cred = (await navigator.credentials.create({
    publicKey: {
      challenge: b64urlToBytes(opts.challenge) as BufferSource,
      rp: opts.rp,
      user: {
        id: b64urlToBytes(opts.user.id) as BufferSource,
        name: opts.user.name,
        displayName: opts.user.displayName,
      },
      pubKeyCredParams: opts.pubKeyCredParams,
      authenticatorSelection: {
        userVerification: 'preferred',
      },
      timeout: 60000,
    },
  })) as PublicKeyCredential | null;

  if (!cred) {
    throw new Error('Registro biométrico cancelado');
  }
  const resp = cred.response as AuthenticatorAttestationResponse;
  const verRes = await fetch('/api/auth/webauthn/register/verify', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      clientDataJSON: bytesToB64url(resp.clientDataJSON),
      attestationObject: bytesToB64url(resp.attestationObject),
      label,
    }),
  });
  if (!verRes.ok) {
    throw new Error(await readErrorMessage(verRes, 'Falha ao validar passkey'));
  }
  const data = await verRes.json();
  return data.credential as WebAuthnCredItem;
}

export async function loginWithWebAuthn(): Promise<void> {
  if (!window.PublicKeyCredential) {
    throw new Error('WebAuthn indisponível neste navegador');
  }
  const optRes = await fetch('/api/auth/webauthn/login/options', { method: 'POST' });
  if (!optRes.ok) {
    throw new Error(await readErrorMessage(optRes, 'Nenhuma biometria registrada'));
  }
  const opts = await optRes.json();
  const assertion = (await navigator.credentials.get({
    publicKey: {
      challenge: b64urlToBytes(opts.challenge) as BufferSource,
      rpId: opts.rpId,
      allowCredentials: (opts.allowCredentials || []).map((c: { id: string; type: PublicKeyCredentialType }) => ({
        type: c.type,
        id: b64urlToBytes(c.id) as BufferSource,
      })),
      userVerification: 'preferred',
      timeout: 60000,
    },
  })) as PublicKeyCredential | null;

  if (!assertion) {
    throw new Error('Autenticação biométrica cancelada');
  }
  const resp = assertion.response as AuthenticatorAssertionResponse;
  const verRes = await fetch('/api/auth/webauthn/login/verify', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      id: bytesToB64url(assertion.rawId),
      clientDataJSON: bytesToB64url(resp.clientDataJSON),
      authenticatorData: bytesToB64url(resp.authenticatorData),
      signature: bytesToB64url(resp.signature),
    }),
  });
  if (!verRes.ok) {
    throw new Error(await readErrorMessage(verRes, 'Falha na autenticação biométrica'));
  }
}

export async function deleteWebAuthnCredential(id: string): Promise<void> {
  const res = await fetch(`/api/auth/webauthn/${encodeURIComponent(id)}`, { method: 'DELETE' });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, 'Erro ao remover biometria'));
  }
}

// --- Multi-PC Host Profiles ---

export interface HostProfile {
  id: string;
  name: string;
  host: string;
  ssh_user: string;
  ssh_port: string;
  wol_mac: string;
  os_hint: string;
  is_active: boolean;
  sort_order: number;
}

export interface HostProfilePayload {
  name: string;
  host: string;
  ssh_user: string;
  ssh_port?: string;
  wol_mac?: string;
  os_hint?: string;
}

export async function fetchHosts(): Promise<{ hosts: HostProfile[]; active_host_id: string }> {
  const res = await fetch('/api/hosts');
  if (!res.ok) return { hosts: [], active_host_id: '' };
  return res.json();
}

export async function createHost(payload: HostProfilePayload): Promise<{ ok: boolean; host: HostProfile }> {
  const res = await fetch('/api/hosts', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, 'Erro ao criar host'));
  }
  return res.json();
}

export async function updateHost(id: string, payload: HostProfilePayload): Promise<{ ok: boolean; host: HostProfile }> {
  const res = await fetch(`/api/hosts/${encodeURIComponent(id)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, 'Erro ao atualizar host'));
  }
  return res.json();
}

export async function deleteHost(id: string): Promise<{ ok: boolean; hosts: HostProfile[]; active_host_id: string }> {
  const res = await fetch(`/api/hosts/${encodeURIComponent(id)}`, { method: 'DELETE' });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, 'Erro ao remover host'));
  }
  return res.json();
}

export async function activateHost(id: string): Promise<{ ok: boolean; active_host: HostProfile; active_host_id: string; host_name: string; hosts: HostProfile[] }> {
  const res = await fetch(`/api/hosts/${encodeURIComponent(id)}/activate`, { method: 'POST' });
  if (!res.ok) {
    throw new Error(await readErrorMessage(res, 'Erro ao ativar host'));
  }
  return res.json();
}

export interface CommandUsageStat {
  name: string;
  count: number;
  error_count?: number;
  last_used_at?: string;
}

export interface RepeatedPromptStat {
  prompt_norm: string;
  prompt_preview: string;
  preferred_model?: string;
  count: number;
  last_used_at: string;
}

export interface TelemetryStats {
  total_jobs_ok: number;
  total_job_errors: number;
  total_feedback_up: number;
  total_feedback_down: number;
  total_corrections: number;
  unconsolidated_events: number;
  top_commands: CommandUsageStat[];
  top_models: CommandUsageStat[];
  repeated_prompts: RepeatedPromptStat[];
}

export interface EvolutionProposal {
  id: string;
  cycle_id: string;
  kind: 'fast_path_slash' | 'prompt_rule' | 'preference';
  fingerprint: string;
  title: string;
  rationale: string;
  payload: Record<string, any>;
  status: 'pending' | 'approved' | 'rejected';
  applied_ref?: string;
  created_at: string;
  decided_at?: string;
}

export interface EvolutionCycle {
  id: string;
  trigger: string;
  status: 'completed' | 'partial' | 'skipped' | 'error' | 'running';
  events_processed: number;
  proposals_created: number;
  analyzer_backend: string;
  ai_memory_status: string;
  summary: string;
  error?: string;
  started_at: string;
  finished_at?: string;
}

export interface AegysRule {
  id: string;
  kind: 'prompt_rule' | 'preference';
  title: string;
  content: string;
  enabled: boolean;
  source_proposal_id?: string;
  created_at: string;
  updated_at: string;
}

export interface EvolutionReport {
  enabled: boolean;
  cron_expr: string;
  ollama_enabled: boolean;
  ai_memory_enabled: boolean;
  pending_count: number;
  stats: TelemetryStats;
  proposals: EvolutionProposal[];
  rules: AegysRule[];
  cycles: EvolutionCycle[];
}

export async function submitFeedback(payload: {
  job_id?: string;
  conversation_id?: string | null;
  rating: 'up' | 'down';
  correction?: string;
  message_snippet?: string;
}): Promise<{ ok: boolean; kind: string }> {
  const res = await fetch('/api/feedback', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      ...payload,
      conversation_id: payload.conversation_id || '',
    }),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao enviar feedback'));
  return res.json();
}

export async function fetchEvolutionReport(): Promise<EvolutionReport> {
  const res = await fetch('/api/evolution/report');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao carregar relatório de evolução'));
  return res.json();
}

export async function runEvolutionCycle(force = true): Promise<{ ok: boolean; outcome: { skipped: boolean; reason?: string; cycle?: EvolutionCycle; proposals: EvolutionProposal[] }; report?: EvolutionReport }> {
  const res = await fetch('/api/evolution/run', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ force }),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao executar consolidação'));
  return res.json();
}

export async function approveEvolutionProposal(id: string): Promise<{ ok: boolean; proposal: EvolutionProposal; slash_command?: SlashCommandItem; rule?: AegysRule; pending_count: number }> {
  const res = await fetch(`/api/evolution/proposals/${encodeURIComponent(id)}/approve`, { method: 'POST' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao aprovar melhoria'));
  return res.json();
}

export async function rejectEvolutionProposal(id: string): Promise<{ ok: boolean; proposal: EvolutionProposal; pending_count: number }> {
  const res = await fetch(`/api/evolution/proposals/${encodeURIComponent(id)}/reject`, { method: 'POST' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao dispensar melhoria'));
  return res.json();
}

export async function updateAegysRule(id: string, enabled: boolean): Promise<{ ok: boolean; rule: AegysRule }> {
  const res = await fetch(`/api/evolution/rules/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ enabled }),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao atualizar regra'));
  return res.json();
}

export async function deleteAegysRule(id: string): Promise<void> {
  const res = await fetch(`/api/evolution/rules/${encodeURIComponent(id)}`, { method: 'DELETE' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao remover regra'));
}

// ---------- Central Tool Hub (UTCP / OpenAPI -> MCP) ----------

export interface ToolHubSummary {
  enabled: boolean;
  manual_count: number;
  tool_count: number;
  mcp_server_count: number;
  pending_approvals: number;
  vault_enabled: boolean;
  lan_allowlist: string[];
  mcp_endpoint_path: string;
}

export interface ToolHubToolDef {
  name: string;
  description: string;
  method: string;
  path: string;
  query_params?: string[];
  body_schema?: Record<string, any>;
  admin_only?: boolean;
  requires_approval?: boolean;
}

export interface ToolHubManual {
  id: string;
  name: string;
  description: string;
  enabled: boolean;
  source: string;
  configured: boolean;
  missing_env?: string[];
  tool_count: number;
  created_at: string;
  updated_at: string;
  manual: {
    manual_version: string;
    utcp_version: string;
    name: string;
    description: string;
    base_url: string;
    auth: { type: string; header?: string; token?: string; value?: string };
    headers?: Record<string, string>;
    tools: ToolHubToolDef[];
  };
}

export interface ToolHubTemplateSummary {
  name: string;
  description: string;
  tool_count: number;
  base_url: string;
}

export interface ToolHubToolSearchResult {
  name: string;
  manual: string;
  method: string;
  path: string;
  description: string;
  requires_approval: boolean;
  admin_only: boolean;
  configured: boolean;
}

export interface ToolHubSecretMeta {
  key_name: string;
  updated_at: string;
}

export interface ToolHubMCPServer {
  id: string;
  name: string;
  transport: 'http' | 'stdio';
  url?: string;
  command?: string;
  args?: string[];
  headers?: Record<string, string>;
  enabled: boolean;
  notes?: string;
  created_at?: string;
  updated_at?: string;
}

export interface ToolHubPendingApproval {
  id: string;
  tool_name: string;
  manual_name: string;
  method: string;
  target_url: string;
  actor: string;
  source: string;
  args?: Record<string, any>;
  created_at: string;
  expires_at: string;
  timeout_sec: number;
}

export interface ToolHubAuditEntry {
  id: number;
  tool_name: string;
  manual_name: string;
  method: string;
  target_url: string;
  actor: string;
  source: string;
  status: string;
  http_status: number;
  duration_ms: number;
  approved_by?: string;
  error_msg?: string;
  created_at: string;
}

export async function fetchToolHubSummary(): Promise<ToolHubSummary> {
  const res = await fetch('/api/toolhub/summary');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao carregar resumo do Tool Hub'));
  return res.json();
}

export async function fetchToolHubManuals(): Promise<ToolHubManual[]> {
  const res = await fetch('/api/toolhub/manuals');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao listar manuais'));
  return res.json();
}

export async function saveToolHubManual(payload: {
  id?: string;
  enabled?: boolean;
  source?: string;
  manual: ToolHubManual['manual'];
}): Promise<ToolHubManual> {
  const url = payload.id ? `/api/toolhub/manuals/${encodeURIComponent(payload.id)}` : '/api/toolhub/manuals';
  const res = await fetch(url, {
    method: payload.id ? 'PUT' : 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao salvar manual'));
  return res.json();
}

export async function deleteToolHubManual(id: string): Promise<void> {
  const res = await fetch(`/api/toolhub/manuals/${encodeURIComponent(id)}`, { method: 'DELETE' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao excluir manual'));
}

export async function importToolHubOpenAPI(name: string, baseUrl: string, spec: string): Promise<ToolHubManual> {
  const res = await fetch('/api/toolhub/import-openapi', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name, base_url: baseUrl, spec }),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao importar OpenAPI'));
  return res.json();
}

export async function fetchToolHubTemplates(): Promise<ToolHubTemplateSummary[]> {
  const res = await fetch('/api/toolhub/templates');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao carregar templates'));
  return res.json();
}

export async function installToolHubTemplate(name: string, baseUrl = ''): Promise<ToolHubManual> {
  const res = await fetch(`/api/toolhub/templates/${encodeURIComponent(name)}/install`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ base_url: baseUrl }),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao instalar template'));
  return res.json();
}

export async function searchToolHubTools(q = '', manual = ''): Promise<ToolHubToolSearchResult[]> {
  const params = new URLSearchParams();
  if (q) params.set('q', q);
  if (manual) params.set('manual', manual);
  const res = await fetch(`/api/toolhub/tools?${params.toString()}`);
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao buscar tools'));
  return res.json();
}

export async function callToolHubTool(
  toolName: string,
  args: Record<string, any>,
  preApproved = false,
): Promise<{ http_status: number; duration_ms: number; body: string; target_url: string; truncated?: boolean }> {
  const res = await fetch(`/api/toolhub/tools/${encodeURIComponent(toolName)}/call`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ args, source: 'ui', actor: 'pwa', pre_approved: preApproved }),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha na chamada da tool'));
  return res.json();
}

export async function fetchToolHubSecrets(): Promise<{ vault_enabled: boolean; keys: ToolHubSecretMeta[] }> {
  const res = await fetch('/api/toolhub/secrets');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao listar segredos'));
  return res.json();
}

export async function saveToolHubSecret(keyName: string, value: string): Promise<void> {
  const res = await fetch(`/api/toolhub/secrets/${encodeURIComponent(keyName)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ value }),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao salvar segredo'));
}

export async function deleteToolHubSecret(keyName: string): Promise<void> {
  const res = await fetch(`/api/toolhub/secrets/${encodeURIComponent(keyName)}`, { method: 'DELETE' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao remover segredo'));
}

export async function fetchToolHubMCPServers(): Promise<ToolHubMCPServer[]> {
  const res = await fetch('/api/toolhub/mcp-servers');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao listar servidores MCP'));
  return res.json();
}

export async function saveToolHubMCPServer(entry: Partial<ToolHubMCPServer>): Promise<ToolHubMCPServer> {
  const res = await fetch('/api/toolhub/mcp-servers', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(entry),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao salvar servidor MCP'));
  return res.json();
}

export async function deleteToolHubMCPServer(id: string): Promise<void> {
  const res = await fetch(`/api/toolhub/mcp-servers/${encodeURIComponent(id)}`, { method: 'DELETE' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao remover servidor MCP'));
}

export async function fetchToolHubApprovals(): Promise<ToolHubPendingApproval[]> {
  const res = await fetch('/api/toolhub/approvals');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao listar aprovações'));
  return res.json();
}

export async function respondToolHubApproval(id: string, approved: boolean): Promise<void> {
  const res = await fetch(`/api/toolhub/approvals/${encodeURIComponent(id)}/respond`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ approved, actor: 'pwa' }),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao responder aprovação'));
}

export async function fetchToolHubAudit(limit = 50): Promise<ToolHubAuditEntry[]> {
  const res = await fetch(`/api/toolhub/audit?limit=${limit}`);
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao carregar auditoria'));
  return res.json();
}

// ---------- Host Doctor & Zero-Setup Memory Fallback ----------

export interface DoctorRecommendation {
  id: string;
  title: string;
  description: string;
  action: 'connect_ai_memory' | 'install_gateway_kit' | 'connect_toolhub_mcp';
  default_url?: string;
  sidecar_cmd?: string;
  priority: string;
}

export interface DoctorReport {
  checked_at: string;
  host_name: string;
  host_os: string;
  host_online: boolean;
  agy_installed: boolean;
  agy_version?: string;
  mcp_servers: string[];
  installed_plugins: string[];
  ai_memory_mcp_configured: boolean;
  ai_memory_reachable: boolean;
  external_ai_memory_active: boolean;
  fallback_memory_active: boolean;
  fallback_memory_notes: number;
  toolhub_enabled: boolean;
  toolhub_mcp_configured: boolean;
  gateway_kit_installed: boolean;
  ollama_models_count: number;
  whisper_configured: boolean;
  recommendations: DoctorRecommendation[];
}

export interface MemoryNote {
  id: string;
  project: string;
  title: string;
  content: string;
  tags: string;
  pinned: boolean;
  created_at: string;
  updated_at: string;
}

export async function fetchDoctorReport(refresh = false): Promise<DoctorReport> {
  const res = await fetch(`/api/doctor${refresh ? '?refresh=1' : ''}`);
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao executar Host Doctor'));
  return res.json();
}

export async function runDoctorAction(payload: {
  action: string;
  url?: string;
  source?: string;
}): Promise<{ ok: boolean; action: string; command: string; output: string }> {
  const res = await fetch('/api/doctor/action', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha na ação do Host Doctor'));
  return res.json();
}

export async function fetchMemoryNotes(q = '', project = ''): Promise<{ fallback_active: boolean; notes: MemoryNote[] }> {
  const params = new URLSearchParams();
  if (q) params.set('q', q);
  if (project) params.set('project', project);
  const res = await fetch(`/api/memory/notes?${params.toString()}`);
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao buscar notas de memória'));
  return res.json();
}

export async function saveMemoryNote(note: {
  id?: string;
  project?: string;
  title: string;
  content: string;
  tags?: string;
  pinned?: boolean;
}): Promise<MemoryNote> {
  const res = await fetch('/api/memory/notes', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(note),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao salvar nota'));
  return res.json();
}

export async function deleteMemoryNote(id: string): Promise<void> {
  const res = await fetch(`/api/memory/notes/${encodeURIComponent(id)}`, { method: 'DELETE' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao remover nota'));
}

// ---------- Workspaces, Handoff & Morning Briefing ----------

export interface WorkspaceProfile {
  id: string;
  name: string;
  host_id: string;
  cwd: string;
  additional_dirs: string[];
  default_model: string;
  default_effort: string;
  default_mode: string;
  sandbox: boolean;
  toolhub_manuals: string[];
  is_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface PendingHandoffReport {
  host_name: string;
  host_online: boolean;
  ai_memory_active: boolean;
  recent_sessions: ConversationSummary[];
  pinned_notes: MemoryNote[];
}

export interface MorningBriefingResult {
  ok: boolean;
  summary: string;
  dispatched: boolean;
  scheduled: boolean;
  generated_at: string;
}

export async function fetchWorkspaces(): Promise<WorkspaceProfile[]> {
  const res = await fetch('/api/workspaces');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao listar workspaces'));
  return res.json();
}

export async function saveWorkspace(ws: Partial<WorkspaceProfile>): Promise<WorkspaceProfile> {
  const url = ws.id ? `/api/workspaces/${encodeURIComponent(ws.id)}` : '/api/workspaces';
  const res = await fetch(url, {
    method: ws.id ? 'PUT' : 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(ws),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao salvar workspace'));
  return res.json();
}

export async function deleteWorkspace(id: string): Promise<void> {
  const res = await fetch(`/api/workspaces/${encodeURIComponent(id)}`, { method: 'DELETE' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao remover workspace'));
}

export async function activateWorkspace(id: string): Promise<{ ok: boolean; workspace: WorkspaceProfile; active_host?: HostProfile }> {
  const res = await fetch(`/api/workspaces/${encodeURIComponent(id)}/activate`, { method: 'POST' });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao ativar workspace'));
  return res.json();
}

export async function fetchPendingHandoff(): Promise<PendingHandoffReport> {
  const res = await fetch('/api/handoff/pending');
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao carregar handoffs pendentes'));
  return res.json();
}

export async function triggerMorningBriefing(sendNotify: boolean, scheduleCron: boolean): Promise<MorningBriefingResult> {
  const res = await fetch('/api/briefing/morning', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ send_notify: sendNotify, schedule_cron: scheduleCron }),
  });
  if (!res.ok) throw new Error(await readErrorMessage(res, 'Falha ao gerar Morning Briefing'));
  return res.json();
}
