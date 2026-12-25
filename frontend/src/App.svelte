<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { fade, fly } from "svelte/transition";
  import { cubicOut } from "svelte/easing";
  import Icon from "./components/Icon.svelte";
  import AiSpinner from "./components/AiSpinner.svelte";
  import ChatPane from "./components/ChatPane.svelte";
  import Sidebar from "./components/Sidebar.svelte";
  import type { PreviewTarget } from "./components/OutboxPreviewModal.svelte";
  import AuthLockScreen from "./components/AuthLockScreen.svelte";
  import { Button } from "./lib/components/ui/button/index.js";
  import { Card } from "./lib/components/ui/card/index.js";
  import { Badge } from "./lib/components/ui/badge/index.js";
  import { Input } from "./lib/components/ui/input/index.js";
  import { Kbd } from "./lib/components/ui/kbd/index.js";
  import {
    activateHost,
    approveEvolutionProposal,
    deleteConversation,
    enableBrowserWebPush,
    fetchACPCommands,
    fetchAuthStatus,
    fetchEvolutionReport,
    fetchFeatures,
    fetchHosts,
    fetchModels,
    fetchOutbox,
    fetchSettings,
    fetchSlashCommands,
    fetchStatus,
    fetchToolHubApprovals,
    getAGYUsage,
    logoutSession,
    registerGatewayServiceWorker,
    rejectEvolutionProposal,
    respondToolHubApproval,
    showBrowserNotification,
    triggerWol,
    updateSettings,
    type ACPCommandItem,
    type AlertEvent,
    type ChatMessage,
    type EvolutionReport,
    type GatewaySettings,
    type HostProfile,
    type ModelInfo,
    type OutboxFile,
    type PermissionMode,
    type SlashCommandItem,
    type ToolHubPendingApproval,
    type UsageReport,
  } from "./lib/api";
  import {
    THEME_PALETTES,
    applyTheme,
    hasStoredTheme,
    normalizeThemeMode,
    normalizeThemePalette,
    readStoredTheme,
    type ThemeMode,
    type ThemePalette,
  } from "./lib/theme";

  interface TabEntry {
    id: string;
    storageKeyPrefix: string;
    title: string;
    convId: string | null;
    isGenerating: boolean;
  }

  // Theme State (applied immediately to avoid FOUC)
  const initialTheme = readStoredTheme();
  let themeMode = $state<ThemeMode>(initialTheme.mode);
  let themePalette = $state<ThemePalette>(initialTheme.palette);
  let themeMenuOpen = $state(false);
  applyTheme(initialTheme.mode, initialTheme.palette, false);

  let activeSwatch = $derived(
    THEME_PALETTES.find((p) => p.id === themePalette)?.swatch ?? "#0ea5e9",
  );

  function setTheme(mode: ThemeMode, palette: ThemePalette) {
    themeMode = mode;
    themePalette = palette;
    applyTheme(mode, palette, true);
    updateSettings({ theme_mode: mode, theme_palette: palette })
      .then((updated) => {
        settings = updated;
      })
      .catch(() => {});
  }

  // Gateway Shared State
  let targetOnline = $state<boolean | null>(null);
  let activeOS = $state<string>("linux");
  let shellEl: HTMLDivElement | undefined = $state();
  let gatewayMode = $state<"gateway" | "standalone" | "ide-bridge">("gateway");
  let outboxDir = $state("");
  let features = $state<Record<string, any>>({
    terminal: true,
    wol: true,
    watchdog: true,
    ollama: true,
    inbox_outbox: true,
  });
  let models = $state<ModelInfo[]>([
    {
      id: "gemini-4-hydrogen-high",
      name: "Gemini 4 Hydrogen (High)",
      type: "cloud",
      badge: "Hydrogen",
    },
    {
      id: "gemini-4-hydrogen-xhigh",
      name: "Gemini 4 Hydrogen (Extra)",
      type: "cloud",
      badge: "Extra",
    },
    {
      id: "gemini-4-hydrogen-medium",
      name: "Gemini 4 Hydrogen (Medium)",
      type: "cloud",
      badge: "Hydrogen",
    },
  ]);
  let settings = $state<GatewaySettings>({
    default_permission_mode: "copilot",
    default_model: "gemini-4-hydrogen-high",
    default_effort: "",
    theme_mode: initialTheme.mode,
    theme_palette: initialTheme.palette,
    launch_mode: "panel",
  });
  let defaultModel = $state("gemini-4-hydrogen-high");
  let defaultPermission = $state<PermissionMode>("copilot");
  let targetHostName = $state("");
  let acpCommands = $state<ACPCommandItem[]>([]);
  let swarmOpen = $state(false);
  let swarmConvId = $state<string | null>(null);

  let hostLabel = $derived(
    targetHostName
      ? targetHostName
      : gatewayMode === "standalone"
        ? "AGY Local"
        : gatewayMode === "ide-bridge"
          ? "IDE Bridge"
          : "Remote Host",
  );

  // Tabs & Desktop Split View State
  let tabCounter = 1;
  let tabs = $state<TabEntry[]>([
    {
      id: "tab-1",
      storageKeyPrefix: "agy_",
      title: "",
      convId: localStorage.getItem("agy_conv_id"),
      isGenerating: false,
    },
  ]);
  let leftTabId = $state("tab-1");
  let rightTabId = $state("tab-1");
  let splitOpen = $state(false);
  let focusedSide = $state<"left" | "right">("left");
  let compareOpen = $state(false);
  let comparePrompt = $state("");
  let paneRefs: Record<string, ChatPane | undefined> = {};

  let focusedTabId = $derived(
    splitOpen && focusedSide === "right" ? rightTabId : leftTabId,
  );
  let focusedConvId = $derived(
    tabs.find((t) => t.id === focusedTabId)?.convId ?? null,
  );
  let anyGenerating = $derived(tabs.some((t) => t.isGenerating));

  function clearTabStorage(storageKeyPrefix: string) {
    try {
      localStorage.removeItem(`${storageKeyPrefix}conv_id`);
      localStorage.removeItem(`${storageKeyPrefix}active_job_id`);
      localStorage.removeItem(`${storageKeyPrefix}active_job_seq`);
    } catch {
      // ignore storage errors
    }
  }

  function createTab(activate = true): TabEntry {
    if (tabs.length >= 6) {
      return tabs[tabs.length - 1];
    }
    tabCounter += 1;
    const newId = `tab-${tabCounter}`;
    const storageKeyPrefix = `agy_${newId}_`;
    clearTabStorage(storageKeyPrefix);
    const entry: TabEntry = {
      id: newId,
      storageKeyPrefix,
      title: "",
      convId: null,
      isGenerating: false,
    };
    tabs = [...tabs, entry];
    if (activate) {
      if (splitOpen && focusedSide === "right") {
        rightTabId = newId;
      } else {
        leftTabId = newId;
      }
    }
    return entry;
  }

  function handleHeaderNewAction() {
    const curTab = tabs.find((t) => t.id === focusedTabId);
    const snap = paneRefs[focusedTabId]?.getSnapshotContext();
    if (curTab && snap && (snap.messages.length > 0 || curTab.convId)) {
      createTab(true);
    } else {
      paneRefs[focusedTabId]?.newConversation();
    }
  }

  function selectTab(tabId: string) {
    if (!splitOpen) {
      leftTabId = tabId;
      focusedSide = "left";
      return;
    }
    if (focusedSide === "left") {
      if (rightTabId === tabId) {
        rightTabId = leftTabId;
      }
      leftTabId = tabId;
    } else {
      if (leftTabId === tabId) {
        leftTabId = rightTabId;
      }
      rightTabId = tabId;
    }
  }

  function closeTab(e: MouseEvent, tabId: string) {
    e.stopPropagation();
    if (tabs.length <= 1) return;
    const closed = tabs.find((t) => t.id === tabId);
    if (closed && closed.storageKeyPrefix !== "agy_") {
      clearTabStorage(closed.storageKeyPrefix);
    }
    const remaining = tabs.filter((t) => t.id !== tabId);
    tabs = remaining;
    if (leftTabId === tabId) {
      leftTabId = remaining[0].id;
    }
    if (rightTabId === tabId) {
      rightTabId =
        remaining.find((t) => t.id !== leftTabId)?.id ?? remaining[0].id;
    }
    if (remaining.length < 2) {
      splitOpen = false;
      compareOpen = false;
      focusedSide = "left";
    }
  }

  function toggleSplitView() {
    if (!splitOpen) {
      if (tabs.length < 2) {
        const second = createTab(false);
        rightTabId = second.id;
      } else if (rightTabId === leftTabId) {
        rightTabId = tabs.find((t) => t.id !== leftTabId)?.id ?? leftTabId;
      }
      splitOpen = true;
    } else {
      splitOpen = false;
      compareOpen = false;
      leftTabId = focusedTabId;
      focusedSide = "left";
    }
  }

  async function handleCompareSubmit(e?: Event) {
    if (e) e.preventDefault();
    const prompt = comparePrompt.trim();
    if (!prompt || !splitOpen) return;
    comparePrompt = "";
    const left = paneRefs[leftTabId];
    const right = paneRefs[rightTabId];
    await Promise.all([
      left?.submitExternalPrompt(prompt),
      right && rightTabId !== leftTabId
        ? right.submitExternalPrompt(prompt)
        : Promise.resolve(),
    ]);
  }

  function handlePaneMetaChange(
    tabId: string,
    title: string,
    convId: string | null,
  ) {
    tabs = tabs.map((t) => (t.id === tabId ? { ...t, title, convId } : t));
  }

  function handlePaneGeneratingChange(tabId: string, generating: boolean) {
    const cur = tabs.find((t) => t.id === tabId);
    if (!cur || cur.isGenerating === generating) return;
    tabs = tabs.map((t) =>
      t.id === tabId ? { ...t, isGenerating: generating } : t,
    );
  }

  function visibilityForTab(
    tabId: string,
  ): "active" | "split-hidden-mobile" | "hidden" {
    if (!splitOpen) {
      return tabId === leftTabId ? "active" : "hidden";
    }
    if (tabId === leftTabId && tabId === rightTabId) {
      return "active";
    }
    if (tabId === leftTabId) {
      return focusedSide === "left" ? "active" : "split-hidden-mobile";
    }
    if (tabId === rightTabId) {
      return focusedSide === "right" ? "active" : "split-hidden-mobile";
    }
    return "hidden";
  }

  function orderForTab(tabId: string): string {
    if (!splitOpen) return "";
    if (tabId === leftTabId) return "md:order-1";
    if (tabId === rightTabId) return "md:order-2";
    return "";
  }

  // Modals & Drawers
  let sidebarOpen = $state(false);
  let globalSearchOpen = $state(false);
  let terminalOpen = $state(false);
  let outboxOpen = $state(false);
  let outboxFiles = $state<OutboxFile[]>([]);
  let outboxLoaded = $state(false);
  let mediaPreviewTarget = $state<PreviewTarget | null>(null);
  let automationsOpen = $state(false);
  let evolutionOpen = $state(false);
  let evolutionReport = $state<EvolutionReport | null>(null);
  let pendingEvolutionProposals = $derived(
    (evolutionReport?.proposals ?? []).filter((p) => p.status === "pending"),
  );
  let pendingEvolutionCount = $derived(pendingEvolutionProposals.length);
  let slashModalOpen = $state(false);
  let slashCommands = $state<SlashCommandItem[]>([]);
  let toolHubOpen = $state(false);
  let doctorOpen = $state(false);
  let workspaceModalOpen = $state(false);
  let unreadAlerts = $state(0);
  let hostManagerOpen = $state(false);
  let hostMenuOpen = $state(false);
  let hosts = $state<HostProfile[]>([]);
  let activeHostId = $state("");
  let authEnabled = $state(false);
  let authAuthenticated = $state(true);
  let authWebAuthnCount = $state(0);
  let appBootstrapped = false;

  // AGY Quota Usage Widget State
  let usageReport = $state<UsageReport | null>(null);
  let usageLoading = $state(false);
  let usageOpen = $state(false);

  let primaryUsagePct = $derived.by(() => {
    const groups = usageReport?.available ? usageReport.groups : [];
    const gemini =
      groups.find((g) => g.name.toLowerCase().includes("gemini")) ?? groups[0];
    if (!gemini || gemini.buckets.length === 0) return null;
    const b5h = gemini.buckets.find((b) => b.window === "5h");
    if (b5h) return b5h.remaining_percent;
    return Math.min(...gemini.buckets.map((b) => b.remaining_percent));
  });

  async function refreshUsage(force = false) {
    if (usageLoading) return;
    usageLoading = true;
    try {
      usageReport = await getAGYUsage(force);
    } catch (err) {
      usageReport = {
        available: false,
        fetched_at: new Date().toISOString(),
        groups: [],
        error: err instanceof Error ? err.message : "Erro ao consultar cota",
      };
    } finally {
      usageLoading = false;
    }
  }

  // Share Snapshot Modal
  let shareOpen = $state(false);
  let shareTitle = $state("Snapshot AGY");
  let shareSingleMD = $state("");
  let shareMessages = $state<ChatMessage[]>([]);

  function openShareModal(
    title: string,
    singleMarkdown: string,
    msgs: ChatMessage[],
  ) {
    shareTitle = title || "Snapshot AGY";
    shareSingleMD = singleMarkdown;
    shareMessages = msgs;
    shareOpen = true;
  }

  // Delete Chat Confirmation State
  let pendingDelete = $state<{ id: string; title: string } | null>(null);
  let deletingChat = $state(false);
  let deleteChatError = $state("");

  function requestDeleteConversation(convId: string, title: string) {
    deleteChatError = "";
    pendingDelete = { id: convId, title: title || "Conversa atual" };
  }

  function handleConversationDeleted(deletedId: string) {
    for (const tab of tabs) {
      if (tab.convId === deletedId) {
        paneRefs[tab.id]?.newConversation();
      }
    }
  }

  async function confirmDeleteChat() {
    if (!pendingDelete || deletingChat) return;
    const targetId = pendingDelete.id;
    deletingChat = true;
    deleteChatError = "";
    try {
      await deleteConversation(targetId);
      pendingDelete = null;
      handleConversationDeleted(targetId);
    } catch (err: any) {
      deleteChatError = err?.message || "Erro ao apagar chat";
    } finally {
      deletingChat = false;
    }
  }

  async function refreshEvolutionReport() {
    try {
      evolutionReport = await fetchEvolutionReport();
    } catch {
      // ignore if disabled or unavailable
    }
  }

  async function handleApproveEvolutionProposal(id: string) {
    const res = await approveEvolutionProposal(id);
    if (res.slash_command) {
      slashCommands = await fetchSlashCommands().catch(() => slashCommands);
    }
    await refreshEvolutionReport();
  }

  async function handleRejectEvolutionProposal(id: string) {
    await rejectEvolutionProposal(id);
    await refreshEvolutionReport();
  }

  async function refreshStatusAndOutbox() {
    try {
      const st = await fetchStatus();
      targetOnline = st.online;
      if (typeof st.unread_alerts === "number") {
        unreadAlerts = st.unread_alerts;
      }
      if (st.active_os) activeOS = st.active_os;
      if (st.host_name) targetHostName = st.host_name;
      if (st.active_host_id) activeHostId = st.active_host_id;
    } catch {
      targetOnline = false;
    }
    try {
      outboxFiles = await fetchOutbox();
      outboxLoaded = true;
    } catch {
      // ignore
    }
    void refreshToolHubApprovals();
  }

  async function refreshHosts() {
    try {
      const hRes = await fetchHosts();
      hosts = hRes.hosts;
      if (hRes.active_host_id) activeHostId = hRes.active_host_id;
    } catch {
      // ignore
    }
  }

  async function switchActiveHost(id: string) {
    hostMenuOpen = false;
    try {
      const res = await activateHost(id);
      hosts = res.hosts;
      activeHostId = res.active_host_id;
      if (res.host_name) targetHostName = res.host_name;
      await refreshStatusAndOutbox();
      const loadedModels = await fetchModels().catch(() => models);
      if (loadedModels.length > 0) models = loadedModels;
      usageReport = null;
      void refreshUsage(false);
      void fetchACPCommands(true)
        .then((res) => {
          acpCommands = res.commands || [];
        })
        .catch(() => {});
    } catch {
      // ignore
    }
  }

  async function refreshAuthState() {
    try {
      const st = await fetchAuthStatus();
      authEnabled = st.enabled;
      authAuthenticated = st.authenticated;
      authWebAuthnCount = st.webauthn_count;
      return st;
    } catch {
      return null;
    }
  }

  async function handleLockSession() {
    await logoutSession().catch(() => {});
    if (statusInterval) {
      clearInterval(statusInterval);
      statusInterval = null;
    }
    if (toolhubApprovalPollTimer) {
      clearInterval(toolhubApprovalPollTimer);
      toolhubApprovalPollTimer = null;
    }
    toolhubApprovals = [];
    if (alertEventSource) {
      alertEventSource.close();
      alertEventSource = null;
    }
    appBootstrapped = false;
    await refreshAuthState();
  }

  async function handleWakeOnLan() {
    await triggerWol();
    setTimeout(refreshStatusAndOutbox, 3000);
  }

  interface BeforeInstallPromptEvent extends Event {
    prompt: () => Promise<void>;
    userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
  }

  let statusInterval: ReturnType<typeof setInterval> | null = null;
  let toolhubApprovalPollTimer: ReturnType<typeof setInterval> | null = null;
  let alertEventSource: EventSource | null = null;
  let liveAlertToast = $state<AlertEvent | null>(null);
  let alertToastTimer: ReturnType<typeof setTimeout> | null = null;
  let toolhubApprovals = $state<ToolHubPendingApproval[]>([]);
  let toolhubApprovalBusyId = $state<string | null>(null);
  let toolhubApprovalError = $state("");
  let deferredInstallPrompt = $state<BeforeInstallPromptEvent | null>(null);
  let browserNotifPerm = $state<NotificationPermission>(
    typeof window !== "undefined" && "Notification" in window
      ? Notification.permission
      : "denied",
  );

  async function handleInstallPWA(): Promise<boolean> {
    if (!deferredInstallPrompt) return false;
    try {
      await deferredInstallPrompt.prompt();
      const choice = await deferredInstallPrompt.userChoice;
      if (choice.outcome === "accepted") {
        deferredInstallPrompt = null;
        return true;
      }
      return false;
    } catch {
      return false;
    }
  }

  function refreshBrowserNotifPerm() {
    if (typeof window !== "undefined" && "Notification" in window) {
      browserNotifPerm = Notification.permission;
    }
  }

  async function handleEnableBrowserFromToast() {
    const current = liveAlertToast;
    try {
      await enableBrowserWebPush();
      refreshBrowserNotifPerm();
      if (current) {
        showBrowserNotification(current, (convId) => {
          paneRefs[focusedTabId]?.loadConversation(convId, current.title);
        });
      }
    } catch {
      refreshBrowserNotifPerm();
    }
  }

  function syncToolHubApprovalPolling(hasPending: boolean) {
    if (hasPending && !toolhubApprovalPollTimer) {
      toolhubApprovalPollTimer = setInterval(() => {
        void refreshToolHubApprovals();
      }, 2000);
    } else if (!hasPending && toolhubApprovalPollTimer) {
      clearInterval(toolhubApprovalPollTimer);
      toolhubApprovalPollTimer = null;
    }
  }

  async function refreshToolHubApprovals() {
    if (features.toolhub === false) {
      toolhubApprovals = [];
      syncToolHubApprovalPolling(false);
      return;
    }
    try {
      const items = await fetchToolHubApprovals();
      toolhubApprovals = items;
      if (items.length === 0) toolhubApprovalError = "";
      syncToolHubApprovalPolling(items.length > 0);
    } catch {
      // ignore transient poll failures
    }
  }

  async function handleToolHubApprovalDecision(id: string, approved: boolean) {
    toolhubApprovalBusyId = id;
    toolhubApprovalError = "";
    try {
      await respondToolHubApproval(id, approved);
      if (liveAlertToast?.source === "toolhub") {
        liveAlertToast = null;
      }
      await refreshToolHubApprovals();
    } catch (e: any) {
      toolhubApprovalError = e?.message || "Falha ao responder aprovação";
      await refreshToolHubApprovals();
    } finally {
      toolhubApprovalBusyId = null;
    }
  }

  function formatToolHubArgs(args?: Record<string, any>): string {
    if (!args || Object.keys(args).length === 0) return "";
    try {
      const raw = JSON.stringify(args);
      return raw.length > 220 ? raw.slice(0, 220) + "…" : raw;
    } catch {
      return "";
    }
  }

  function showLiveAlertToast(ev: AlertEvent) {
    liveAlertToast = ev;
    refreshBrowserNotifPerm();
    if (alertToastTimer) clearTimeout(alertToastTimer);
    alertToastTimer = setTimeout(() => {
      if (liveAlertToast?.id === ev.id) liveAlertToast = null;
    }, 7000);
  }

  function startAlertStream() {
    if (typeof EventSource === "undefined") return;
    if (alertEventSource) alertEventSource.close();
    const es = new EventSource("/api/alerts/stream");
    es.addEventListener("init", (msg) => {
      try {
        const d = JSON.parse((msg as MessageEvent).data);
        if (typeof d.unread_count === "number") unreadAlerts = d.unread_count;
      } catch {
        // ignore
      }
    });
    es.addEventListener("alert", (msg) => {
      try {
        const ev = JSON.parse((msg as MessageEvent).data) as AlertEvent;
        unreadAlerts += 1;
        if (ev.source === "evolution") {
          void refreshEvolutionReport();
        }
        if (ev.source === "toolhub") {
          void refreshToolHubApprovals();
        }
        showLiveAlertToast(ev);
        showBrowserNotification(ev, (convId) => {
          paneRefs[focusedTabId]?.loadConversation(convId, ev.title);
        });
      } catch {
        // ignore
      }
    });
    alertEventSource = es;
  }

  function handleBeforeInstall(e: Event) {
    e.preventDefault();
    deferredInstallPrompt = e as BeforeInstallPromptEvent;
  }

  function handleAppInstalled() {
    deferredInstallPrompt = null;
  }

  async function bootstrapApp() {
    if (appBootstrapped) return;
    appBootstrapped = true;

    void fetchSlashCommands()
      .then((cmds) => {
        slashCommands = cmds;
      })
      .catch(() => {});

    const [loadedSettings, loadedModels, loadedFeatures] = await Promise.all([
      fetchSettings().catch(() => settings),
      fetchModels().catch(() => models),
      fetchFeatures().catch(() => null),
      refreshStatusAndOutbox(),
      refreshHosts(),
    ]);

    settings = loadedSettings;
    if (
      !hasStoredTheme() &&
      (loadedSettings.theme_mode || loadedSettings.theme_palette)
    ) {
      const m = normalizeThemeMode(loadedSettings.theme_mode);
      const p = normalizeThemePalette(loadedSettings.theme_palette);
      themeMode = m;
      themePalette = p;
      applyTheme(m, p, true);
    }

    if (loadedModels.length > 0) models = loadedModels;
    if (loadedFeatures?.features) {
      features = loadedFeatures.features;
      if (
        loadedFeatures.mode === "standalone" ||
        loadedFeatures.mode === "gateway" ||
        loadedFeatures.mode === "ide-bridge"
      ) {
        gatewayMode = loadedFeatures.mode;
      }
      if (loadedFeatures.dirs?.outbox) {
        outboxDir = loadedFeatures.dirs.outbox;
      }
      if (loadedFeatures.host_name) {
        targetHostName = loadedFeatures.host_name;
      }
    }

    defaultModel = loadedSettings.default_model || "gemini-4-hydrogen-high";
    defaultPermission = loadedSettings.default_permission_mode || "copilot";

    if (targetOnline) {
      void refreshUsage(false);
      void fetchACPCommands(false)
        .then((res) => {
          acpCommands = res.commands || [];
        })
        .catch(() => {});
    }

    const convParam = new URLSearchParams(window.location.search).get("conv");
    if (convParam) {
      paneRefs[focusedTabId]?.loadConversation(convParam);
      window.history.replaceState({}, "", "/");
    }

    startAlertStream();
    void refreshToolHubApprovals();
    if (statusInterval) clearInterval(statusInterval);
    statusInterval = setInterval(refreshStatusAndOutbox, 15000);
  }

  onMount(() => {
    applyTheme(themeMode, themePalette, false);
    window.addEventListener("beforeinstallprompt", handleBeforeInstall);
    window.addEventListener("appinstalled", handleAppInstalled);
    void registerGatewayServiceWorker();

    const syncViewport = () => {
      if (!shellEl) return;
      const vv = window.visualViewport;
      const isKbOpen = Boolean(vv && vv.height < window.innerHeight - 80);
      document.documentElement.dataset.kbOpen = isKbOpen ? "true" : "false";
      if (vv && isKbOpen) {
        shellEl.style.bottom = 'auto';
        shellEl.style.height = `${vv.height}px`;
        shellEl.style.top = `${vv.offsetTop}px`;
      } else {
        shellEl.style.top = '0px';
        shellEl.style.bottom = '0px';
        shellEl.style.height = '';
      }
    };
    syncViewport();
    window.visualViewport?.addEventListener("resize", syncViewport);
    window.visualViewport?.addEventListener("scroll", syncViewport);

    void fetchSlashCommands()
      .then((cmds) => {
        slashCommands = cmds;
      })
      .catch(() => {});

    void refreshEvolutionReport();

    void (async () => {
      const authSt = await refreshAuthState();
      if (!authSt || !authSt.enabled || authSt.authenticated) {
        await bootstrapApp();
      }
    })();

    return () => {
      window.visualViewport?.removeEventListener("resize", syncViewport);
      window.visualViewport?.removeEventListener("scroll", syncViewport);
    };
  });

  onDestroy(() => {
    if (statusInterval) clearInterval(statusInterval);
    if (toolhubApprovalPollTimer) clearInterval(toolhubApprovalPollTimer);
    if (alertToastTimer) clearTimeout(alertToastTimer);
    if (alertEventSource) alertEventSource.close();
    if (typeof window !== "undefined") {
      window.removeEventListener("beforeinstallprompt", handleBeforeInstall);
      window.removeEventListener("appinstalled", handleAppInstalled);
    }
  });
</script>

<svelte:window
  onkeydown={(e) => {
    if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === "k") {
      if (authEnabled && !authAuthenticated) return;
      e.preventDefault();
      globalSearchOpen = !globalSearchOpen;
      return;
    }
    if (e.key === "Escape") {
      if (globalSearchOpen) globalSearchOpen = false;
      if (themeMenuOpen) themeMenuOpen = false;
      if (hostMenuOpen) hostMenuOpen = false;
      if (pendingDelete && !deletingChat) pendingDelete = null;
      if (automationsOpen) automationsOpen = false;
      if (evolutionOpen) evolutionOpen = false;
    }
  }}
/>

<div
  bind:this={shellEl}
  style="will-change: transform, height;"
  class="fixed inset-0 w-full max-w-[100vw] overflow-x-hidden flex flex-col bg-[var(--bg-app)] text-[var(--text-primary)] theme-surface"
>
  <!-- Header -->
  <header
    class="relative h-[calc(3.25rem+env(safe-area-inset-top))] pt-[env(safe-area-inset-top)] bg-background/85 backdrop-blur-xl border-b border-border px-2.5 sm:px-5 flex items-center justify-between gap-1.5 shrink-0 select-none z-30 theme-surface"
  >
    <div class="flex items-center gap-2 min-w-0">
      <Button
        variant="ghost"
        size="icon-sm"
        onclick={() => (sidebarOpen = true)}
        aria-label="Menu"
      >
        <Icon name="menu" size={19} />
      </Button>

      <div class="relative flex items-center gap-1.5 min-w-0">
        {#if anyGenerating}
          <AiSpinner size={14} class="text-accent-foreground" />
        {:else}
          <span
            class="w-2 h-2 rounded-full shrink-0 transition-colors {targetOnline ===
            true
              ? 'bg-emerald-500 shadow-[0_0_8px_rgba(16,185,129,0.5)]'
              : targetOnline === false
                ? 'bg-rose-500'
                : 'bg-amber-500'}"
          ></span>
        {/if}
        {#if gatewayMode === "gateway" || hosts.length > 0}
          <button
            type="button"
            onclick={() => (hostMenuOpen = !hostMenuOpen)}
            class="flex items-center gap-1 min-w-0 px-1.5 py-0.5 rounded-lg hover:bg-secondary/80 transition-colors text-left"
            title="Alternar ou gerenciar hosts"
          >
            <span class="text-xs font-bold tracking-tight truncate text-foreground"
              >{hostLabel}</span
            >
            <Icon name="chevron-down" size={12} class="text-muted-foreground shrink-0" />
          </button>
        {:else}
          <span class="text-xs font-bold tracking-tight truncate text-foreground"
            >{hostLabel}</span
          >
        {/if}
        {#if targetOnline === true && features.dual_boot}
          <Badge variant="accent" size="xs" class="font-mono shrink-0">
            {activeOS === "windows" ? "Win" : "Linux"}
          </Badge>
        {/if}
        {#if targetOnline === false && features.wol}
          <Button
            variant="outline"
            size="xs"
            onclick={handleWakeOnLan}
            class="border-amber-500/35 bg-amber-500/12 text-amber-500 hover:bg-amber-500/20"
          >
            <Icon name="power" size={11} />
            <span>Acordar</span>
          </Button>
        {/if}

        {#if hostMenuOpen}
          <button
            type="button"
            aria-label="Fechar menu de hosts"
            onclick={() => (hostMenuOpen = false)}
            class="fixed inset-0 z-40 cursor-default"
          ></button>
          <div
            transition:fly={{ y: -6, duration: 140, easing: cubicOut }}
            class="absolute left-0 top-full mt-2 w-64 z-50 rounded-2xl bg-[var(--bg-elevated)] border border-[var(--border-subtle)] shadow-2xl p-2 space-y-1.5 theme-surface"
          >
            <div class="px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
              Hosts Cadastrados
            </div>
            {#each hosts as h (h.id)}
              <button
                type="button"
                onclick={() => switchActiveHost(h.id)}
                class="w-full text-left px-2.5 py-2 rounded-xl flex items-center justify-between gap-2 text-xs transition-colors {h.id === activeHostId || h.is_active
                  ? 'bg-[var(--accent-soft)] border border-[var(--accent-border)] text-foreground'
                  : 'hover:bg-secondary/70 text-muted-foreground'}"
              >
                <div class="min-w-0">
                  <div class="font-semibold text-foreground truncate">{h.name}</div>
                  <div class="text-[10px] font-mono text-muted-foreground truncate">
                    {h.ssh_user}@{h.host}
                  </div>
                </div>
                {#if h.id === activeHostId || h.is_active}
                  <Icon name="check" size={14} class="text-accent-foreground shrink-0" />
                {/if}
              </button>
            {/each}
            <div class="pt-1 border-t border-border/70">
              <button
                type="button"
                onclick={() => {
                  hostMenuOpen = false;
                  hostManagerOpen = true;
                }}
                class="w-full px-2.5 py-1.5 rounded-xl text-xs font-semibold text-accent-foreground hover:bg-secondary/70 flex items-center gap-1.5"
              >
                <Icon name="settings" size={13} />
                <span>Gerenciar Hosts...</span>
              </button>
            </div>
          </div>
        {/if}
      </div>
    </div>

    <div class="flex items-center gap-1 sm:gap-1.5 shrink-0">
      <!-- Global FTS5 Search (Ctrl+K) -->
      <Button
        variant="ghost"
        size="icon-sm"
        onclick={() => (globalSearchOpen = true)}
        class="md:w-auto md:px-2 md:gap-1.5"
        title="Buscar sessões no FTS5 (Ctrl+K)"
        aria-label="Buscar sessões (Ctrl+K)"
      >
        <Icon name="search" size={15} />
        <Kbd class="hidden md:inline-flex">Ctrl+K</Kbd>
      </Button>

      <!-- AGY Deterministic Usage Pill -->
      <div class="relative">
        <button
          type="button"
          onclick={() => {
            usageOpen = !usageOpen;
            if (usageOpen && (!usageReport || !usageReport.available)) {
              void refreshUsage(false);
            }
          }}
          class="flex items-center gap-1 px-2 py-1 rounded-full border border-border bg-muted/70 hover:bg-muted text-[11px] font-mono transition-colors {primaryUsagePct === null
            ? 'text-muted-foreground'
            : primaryUsagePct >= 40
              ? 'text-emerald-400 border-emerald-500/35'
              : primaryUsagePct >= 15
                ? 'text-amber-400 border-amber-500/40'
                : 'text-rose-400 border-rose-500/45'}"
          title="Cota oficial AGY (agy usage --json)"
          aria-label="Cota de uso AGY"
        >
          <Icon name="gauge" size={13} />
          <span>{primaryUsagePct !== null ? `${primaryUsagePct}%` : "Cota"}</span>
        </button>
      </div>

      <!-- Fork & Compact Active AGY Session -->
      {#if focusedConvId && !focusedConvId.startsWith("local-")}
        <Button
          variant="ghost"
          size="icon-sm"
          onclick={() => void paneRefs[focusedTabId]?.triggerFork()}
          class="hidden sm:inline-flex"
          title="Bifurcar sessão (session/fork)"
          aria-label="Bifurcar sessão"
        >
          <Icon name="git-branch" size={16} />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          onclick={() => void paneRefs[focusedTabId]?.triggerCompact()}
          class="hidden sm:inline-flex"
          title="Compactar sessão (agy conversations compact)"
          aria-label="Compactar sessão"
        >
          <Icon name="minimize" size={16} />
        </Button>
      {/if}

      <!-- Desktop Split View Toggle -->
      <Button
        variant={splitOpen ? "outline" : "ghost"}
        size="icon-sm"
        onclick={toggleSplitView}
        class="hidden md:inline-flex {splitOpen
          ? 'bg-accent border-[var(--accent-border)] text-accent-foreground'
          : ''}"
        title={splitOpen
          ? "Sair do Split View"
          : "Split View (2 sessões lado a lado)"}
        aria-label="Alternar Split View"
      >
        <Icon name="columns" size={16} />
      </Button>

      <!-- Share Active Conversation -->
      <Button
        variant="ghost"
        size="icon-sm"
        onclick={() => {
          const ctx = paneRefs[focusedTabId]?.getSnapshotContext();
          if (ctx && ctx.messages.length > 0) {
            openShareModal(ctx.title, "", ctx.messages);
          }
        }}
        class="hidden sm:inline-flex"
        title="Compartilhar / Exportar conversa"
        aria-label="Compartilhar conversa"
      >
        <Icon name="share" size={16} />
      </Button>

      <!-- Delete Active Conversation -->
      {#if focusedConvId}
        <Button
          variant="ghost"
          size="icon-sm"
          onclick={() => {
            const focusedTab = tabs.find((t) => t.id === focusedTabId);
            const ctx = paneRefs[focusedTabId]?.getSnapshotContext();
            requestDeleteConversation(
              focusedConvId,
              ctx?.title || focusedTab?.title || "Conversa atual",
            );
          }}
          class="hover:text-rose-400 hover:bg-rose-500/10"
          title="Apagar chat atual"
          aria-label="Apagar chat atual"
        >
          <Icon name="trash" size={16} />
        </Button>
      {/if}

      <!-- Automations & Active Alerts Bell -->
      <Button
        variant="ghost"
        size="icon-sm"
        onclick={() => (automationsOpen = true)}
        class="relative !overflow-visible"
        title="Automações Cron & Alertas Ativos"
        aria-label="Automações Cron e Alertas"
      >
        <Icon name="bell" size={16} />
        {#if unreadAlerts > 0}
          <span
            class="absolute -top-0.5 -right-0.5 min-w-[16px] h-4 px-1 rounded-full bg-rose-600 text-white text-[10px] font-bold flex items-center justify-center shadow-xs"
          >
            {unreadAlerts > 99 ? "99+" : unreadAlerts}
          </span>
        {/if}
      </Button>

      <!-- Theme & Color Palette Button -->
      <Button
        variant={themeMenuOpen ? "outline" : "ghost"}
        size="icon-sm"
        onclick={() => (themeMenuOpen = !themeMenuOpen)}
        class="relative !overflow-visible {themeMenuOpen
          ? 'bg-accent border-[var(--accent-border)] text-accent-foreground'
          : ''}"
        title="Tema e paleta de cores"
        aria-label="Tema e paleta de cores"
      >
        <Icon name={themeMode === "dark" ? "moon" : "sun"} size={16} />
        <span
          class="absolute bottom-1 right-1 w-2 h-2 rounded-full ring-1 ring-background"
          style="background-color: {activeSwatch};"
        ></span>
      </Button>

      <Button
        variant="ghost"
        size="icon-sm"
        onclick={() => (outboxOpen = true)}
        class="relative !overflow-visible"
        title="Outbox"
      >
        <Icon name="outbox" size={17} />
        {#if outboxFiles.length > 0}
          <span
            class="absolute -top-0.5 -right-0.5 min-w-[16px] h-4 px-1 rounded-full bg-primary text-primary-foreground text-[10px] font-bold flex items-center justify-center shadow-xs"
          >
            {outboxFiles.length}
          </span>
        {/if}
      </Button>

      {#if features.terminal}
        <Button
          variant="ghost"
          size="icon-sm"
          onclick={() => (terminalOpen = true)}
          class="hover:text-emerald-500"
          title="Terminal HITL"
        >
          <Icon name="terminal" size={17} />
        </Button>
      {/if}

      <Button
        variant="default"
        size="icon-sm"
        onclick={handleHeaderNewAction}
        title="Nova Aba / Conversa"
        aria-label="Nova Aba ou Conversa"
      >
        <Icon name="plus" size={17} />
      </Button>
    </div>

    <!-- Quick Theme & Palette Popover -->
    {#if themeMenuOpen}
      <button
        type="button"
        aria-label="Fechar seletor de tema"
        onclick={() => (themeMenuOpen = false)}
        class="fixed inset-0 z-30 cursor-default"
      ></button>

      <div
        transition:fly={{ y: -8, duration: 160, easing: cubicOut }}
        class="absolute right-2.5 top-14 w-64 max-w-[calc(100vw-1.25rem)] z-40"
      >
        <Card variant="mixed" class="p-3 space-y-3 shadow-2xl">
          <div class="flex items-center justify-between">
            <div
              class="flex items-center gap-1.5 text-xs font-semibold text-foreground"
            >
              <Icon name="palette" size={14} class="text-accent-foreground" />
              <span>Tema & Cores</span>
            </div>
            <Badge variant="outline" size="xs" class="font-mono">
              {themeMode === "dark" ? "Escuro" : "Claro"}
            </Badge>
          </div>

          <div
            class="grid grid-cols-2 gap-1.5 p-1 rounded-xl bg-muted border border-border"
          >
            <button
              type="button"
              onclick={() => setTheme("dark", themePalette)}
              class="py-1.5 px-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1.5 transition-all {themeMode ===
              'dark'
                ? 'bg-card text-accent-foreground shadow-xs border border-border'
                : 'text-muted-foreground hover:text-foreground'}"
            >
              <Icon name="moon" size={13} />
              <span>Escuro</span>
            </button>
            <button
              type="button"
              onclick={() => setTheme("light", themePalette)}
              class="py-1.5 px-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1.5 transition-all {themeMode ===
              'light'
                ? 'bg-card text-accent-foreground shadow-xs border border-border'
                : 'text-muted-foreground hover:text-foreground'}"
            >
              <Icon name="sun" size={13} />
              <span>Claro</span>
            </button>
          </div>

          <div class="space-y-1.5">
            <div class="text-[11px] font-medium text-muted-foreground">
              Paleta de destaque
            </div>
            <div class="grid grid-cols-3 gap-1.5">
              {#each THEME_PALETTES as p}
                <button
                  type="button"
                  onclick={() => setTheme(themeMode, p.id)}
                  class="px-2 py-1.5 rounded-xl border text-[11px] font-medium flex items-center gap-1.5 transition-all active:scale-95 {themePalette ===
                  p.id
                    ? 'bg-accent border-[var(--accent-border)] text-foreground'
                    : 'bg-muted border-border text-muted-foreground hover:border-input'}"
                >
                  <span
                    class="w-3 h-3 rounded-full shrink-0 flex items-center justify-center"
                    style="background-color: {p.swatch};"
                  >
                    {#if themePalette === p.id}
                      <span class="w-1.5 h-1.5 rounded-full bg-white"></span>
                    {/if}
                  </span>
                  <span class="truncate">{p.label}</span>
                </button>
              {/each}
            </div>
          </div>
        </Card>
      </div>
    {/if}
  </header>

  <!-- Centered AGY Usage Popover (outside header so backdrop-blur doesn't trap fixed positioning) -->
  {#if usageOpen}
    <button
      type="button"
      aria-label="Fechar painel de cota"
      onclick={() => (usageOpen = false)}
      class="fixed inset-0 z-40 cursor-default"
    ></button>
    <div
      transition:fly={{ y: -6, duration: 140, easing: cubicOut }}
      class="fixed left-1/2 -translate-x-1/2 top-[calc(3.25rem+env(safe-area-inset-top)+0.5rem)] w-[calc(100vw-1.5rem)] max-w-[340px] z-50 rounded-2xl bg-[var(--bg-elevated)] border border-[var(--border-subtle)] shadow-2xl p-3 space-y-2.5 theme-surface"
    >
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-1.5 text-xs font-semibold text-foreground">
          <Icon name="gauge" size={14} class="text-accent-foreground" />
          <span>Cota AGY (Conta Ativa)</span>
        </div>
        <Button
          variant="ghost"
          size="xs"
          disabled={usageLoading}
          onclick={() => void refreshUsage(true)}
          title="Atualizar agora"
        >
          <Icon name="refresh" size={12} class={usageLoading ? "animate-spin" : ""} />
        </Button>
      </div>

      {#if usageLoading && !usageReport}
        <p class="text-[11px] text-muted-foreground">Consultando agy usage --json...</p>
      {:else if usageReport?.available && usageReport.groups.length > 0}
        <div class="space-y-2.5 max-h-[min(20rem,calc(100dvh-9rem))] overflow-y-auto pr-0.5">
          {#each usageReport.groups as grp (grp.name)}
            <div class="space-y-1.5">
              <div class="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                {grp.name}
              </div>
              {#each grp.buckets as b (b.id)}
                <div class="space-y-1">
                  <div class="flex items-center justify-between gap-2 text-[11px]">
                    <span class="text-foreground truncate">{b.name}</span>
                    <span class="font-mono font-semibold text-foreground">{b.remaining_percent}%</span>
                  </div>
                  <div class="h-1.5 rounded-full bg-muted overflow-hidden">
                    <div
                      class="h-full rounded-full transition-all {b.remaining_percent >= 40
                        ? 'bg-emerald-500'
                        : b.remaining_percent >= 15
                          ? 'bg-amber-500'
                          : 'bg-rose-500'}"
                      style="width: {b.remaining_percent}%"
                    ></div>
                  </div>
                  {#if b.description}
                    <p class="text-[10px] text-muted-foreground leading-snug">{b.description}</p>
                  {/if}
                </div>
              {/each}
            </div>
          {/each}
        </div>
      {:else}
        <p class="text-[11px] text-muted-foreground leading-relaxed">
          {usageReport?.error || "Dados de cota indisponíveis neste host."}
        </p>
      {/if}
    </div>
  {/if}

  <!-- Tabs & Split Bar (visible when multiple tabs or Split View active) -->
  {#if tabs.length > 1 || splitOpen}
    <div
      class="bg-background/80 backdrop-blur-md border-b border-border px-2.5 sm:px-5 py-1.5 flex items-center justify-between gap-2 shrink-0 select-none theme-surface"
    >
      <div class="flex items-center gap-1.5 overflow-x-auto min-w-0 flex-1">
        {#each tabs as tab, idx (tab.id)}
          {@const isSelected = tab.id === focusedTabId}
          {@const isLeft = splitOpen && tab.id === leftTabId}
          {@const isRight = splitOpen && tab.id === rightTabId}
          <div
            class="inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-[11px] font-medium shrink-0 transition-all {isSelected
              ? 'bg-accent border-[var(--accent-border)] text-accent-foreground shadow-xs'
              : 'bg-muted border-border text-muted-foreground hover:border-input hover:text-foreground'}"
          >
            <button
              type="button"
              onclick={() => selectTab(tab.id)}
              class="flex items-center gap-1.5 max-w-[140px]"
            >
              {#if tab.isGenerating}
                <AiSpinner size={11} class="text-accent-foreground" />
              {/if}
              {#if isLeft}
                <span
                  class="hidden md:inline text-[9px] font-mono uppercase opacity-75"
                  >[Esq]</span
                >
              {:else if isRight}
                <span
                  class="hidden md:inline text-[9px] font-mono uppercase opacity-75"
                  >[Dir]</span
                >
              {/if}
              <span class="truncate">{tab.title || `Sessão ${idx + 1}`}</span>
            </button>
            {#if tabs.length > 1}
              <button
                type="button"
                onclick={(e) => closeTab(e, tab.id)}
                class="text-muted-foreground hover:text-rose-400 transition-colors"
                title="Fechar aba"
              >
                <Icon name="close" size={11} />
              </button>
            {/if}
          </div>
        {/each}

        {#if tabs.length < 6}
          <Button
            variant="outline"
            size="xs"
            onclick={() => createTab(true)}
            title="Abrir nova aba"
          >
            <Icon name="plus" size={12} />
            <span class="hidden sm:inline">Nova Aba</span>
          </Button>
        {/if}
      </div>

      {#if splitOpen}
        <div class="hidden md:flex items-center gap-1.5 shrink-0">
          <Button
            variant={compareOpen ? "default" : "outline"}
            size="xs"
            onclick={() => (compareOpen = !compareOpen)}
            title="Enviar o mesmo prompt para os 2 modelos simultaneamente"
          >
            <Icon name="compare" size={12} />
            <span>Comparar Modelos</span>
          </Button>
        </div>
      {/if}
    </div>
  {/if}

  <!-- Shared Compare Prompt Bar (Desktop Split View) -->
  {#if splitOpen && compareOpen}
    <div
      transition:fly={{ y: -8, duration: 150, easing: cubicOut }}
      class="hidden md:block bg-background/90 backdrop-blur-md border-b border-border px-4 py-2 shrink-0 theme-surface"
    >
      <form
        onsubmit={handleCompareSubmit}
        class="max-w-3xl mx-auto flex items-center gap-2"
      >
        <Icon
          name="compare"
          size={15}
          class="text-accent-foreground shrink-0"
        />
        <Input
          type="text"
          bind:value={comparePrompt}
          placeholder="Comparar modelos: digite um prompt para enviar aos 2 painéis simultaneamente..."
          class="flex-1 rounded-full px-3.5"
        />
        <Button
          type="submit"
          size="sm"
          disabled={!comparePrompt.trim()}
        >
          <Icon name="send" size={13} />
          <span>Enviar aos 2</span>
        </Button>
      </form>
    </div>
  {/if}

  <!-- Workspace (Single View or Desktop Split View) -->
  <div
    class={splitOpen
      ? "flex-1 min-h-0 flex flex-col md:grid md:grid-cols-2 md:gap-3 md:px-3 md:py-2.5"
      : "flex-1 min-h-0 flex flex-col"}
  >
    {#each tabs as tab (tab.id)}
      <ChatPane
        bind:this={paneRefs[tab.id]}
        tabId={tab.id}
        storageKeyPrefix={tab.storageKeyPrefix}
        visibilityMode={visibilityForTab(tab.id)}
        paneOrderClass={orderForTab(tab.id)}
        isSplitView={splitOpen}
        isFocused={tab.id === focusedTabId}
        {models}
        {gatewayMode}
        {hostLabel}
        {features}
        {defaultModel}
        {defaultPermission}
        defaultEffort={settings.default_effort || ""}
        {slashCommands}
        {acpCommands}
        {outboxFiles}
        {outboxLoaded}
        pendingProposals={pendingEvolutionProposals}
        onOpenShare={openShareModal}
        onRequestDelete={requestDeleteConversation}
        onOpenTerminal={() => (terminalOpen = true)}
        onOpenSlashManager={() => (slashModalOpen = true)}
        onOpenEvolution={() => (evolutionOpen = true)}
        onOpenSwarm={(cid) => {
          swarmConvId = cid;
          swarmOpen = true;
        }}
        onApproveProposal={handleApproveEvolutionProposal}
        onRejectProposal={handleRejectEvolutionProposal}
        onOutboxRefresh={refreshStatusAndOutbox}
        onOpenMediaPreview={(target) => (mediaPreviewTarget = target)}
        onOpenUsage={() => {
          usageOpen = true;
          void refreshUsage(true);
        }}
        onConversationForked={(_newConvId, nextTitle) => {
          const idx = tabs.findIndex((t) => t.id === focusedTabId);
          if (idx >= 0) {
            tabs[idx] = { ...tabs[idx], title: nextTitle };
            tabs = tabs;
          }
        }}
        onFocus={() => {
          if (splitOpen) {
            focusedSide = tab.id === rightTabId ? "right" : "left";
          }
        }}
        onMetaChange={handlePaneMetaChange}
        onGeneratingChange={handlePaneGeneratingChange}
      />
    {/each}
  </div>
</div>

<Sidebar
  bind:open={sidebarOpen}
  activeConvId={focusedConvId}
  {models}
  watchdogEnabled={features.watchdog !== false}
  telemetryEnabled={features.telemetry === true}
  cockpitEnabled={features.cockpit === true}
  {unreadAlerts}
  {themeMode}
  {themePalette}
  bind:settings
  onSelectConversation={(id, title) => {
    paneRefs[focusedTabId]?.loadConversation(id, title);
  }}
  onNewConversation={() => {
    paneRefs[focusedTabId]?.newConversation();
  }}
  onConversationDeleted={handleConversationDeleted}
  onOpenAutomations={() => (automationsOpen = true)}
  onOpenEvolution={() => (evolutionOpen = true)}
  {pendingEvolutionCount}
  onOpenSlashCommands={() => (slashModalOpen = true)}
  slashCommandCount={slashCommands.length}
  onOpenToolHub={() => (toolHubOpen = true)}
  toolhubEnabled={features.toolhub !== false}
  onOpenDoctor={() => (doctorOpen = true)}
  onOpenWorkspaces={() => (workspaceModalOpen = true)}
  onThemeChange={setTheme}
  onLockSession={handleLockSession}
  onAuthChanged={() => {
    void refreshAuthState();
  }}
  onSettingsSaved={(s) => {
    defaultPermission = s.default_permission_mode;
    defaultModel = s.default_model;
  }}
/>

{#if globalSearchOpen}
  {#await import("./components/GlobalSearchModal.svelte") then { default: GlobalSearchModal }}
    <GlobalSearchModal
      bind:open={globalSearchOpen}
      activeConvId={focusedConvId}
      onSelectConversation={(id, title) => {
        paneRefs[focusedTabId]?.loadConversation(id, title);
      }}
    />
  {/await}
{/if}

{#if toolHubOpen}
  {#await import("./components/ToolHubModal.svelte") then { default: ToolHubModal }}
    <ToolHubModal bind:open={toolHubOpen} />
  {/await}
{/if}

{#if doctorOpen}
  {#await import("./components/DoctorModal.svelte") then { default: DoctorModal }}
    <DoctorModal bind:open={doctorOpen} />
  {/await}
{/if}

{#if workspaceModalOpen}
  {#await import("./components/WorkspaceModal.svelte") then { default: WorkspaceModal }}
    <WorkspaceModal
      bind:open={workspaceModalOpen}
      {hosts}
      onActivated={(ws) => {
        if (ws.default_model) defaultModel = ws.default_model;
        void refreshStatusAndOutbox();
        void refreshHosts();
      }}
      onSelectConversation={(id, title) => {
        paneRefs[focusedTabId]?.loadConversation(id, title);
      }}
    />
  {/await}
{/if}

{#if hostManagerOpen}
  {#await import("./components/HostManagerModal.svelte") then { default: HostManagerModal }}
    <HostManagerModal
      bind:open={hostManagerOpen}
      bind:hosts
      bind:activeHostId
      onActivated={() => {
        void refreshStatusAndOutbox();
        void refreshHosts();
      }}
    />
  {/await}
{/if}

{#if authEnabled && !authAuthenticated}
  <AuthLockScreen
    webauthnCount={authWebAuthnCount}
    onUnlocked={() => {
      authAuthenticated = true;
      void bootstrapApp();
    }}
  />
{/if}

{#if swarmOpen}
  {#await import("./components/SwarmModal.svelte") then { default: SwarmModal }}
    <SwarmModal
      bind:open={swarmOpen}
      conversationId={swarmConvId}
      onClose={() => {
        swarmOpen = false;
      }}
      onOpenWorker={(workerConvId, label) => {
        paneRefs[focusedTabId]?.loadConversation(workerConvId, label);
      }}
    />
  {/await}
{/if}
{#if terminalOpen}
  {#await import("./components/TerminalModal.svelte") then { default: TerminalModal }}
    <TerminalModal
      bind:open={terminalOpen}
      hostLabel={targetHostName ||
        (gatewayMode === "standalone" ? "Terminal Local" : "Remote Terminal")}
      {hosts}
      {activeHostId}
      onSwitchHost={(id) => {
        void switchActiveHost(id);
      }}
    />
  {/await}
{/if}
{#if outboxOpen}
  {#await import("./components/OutboxModal.svelte") then { default: OutboxModal }}
    <OutboxModal bind:open={outboxOpen} bind:files={outboxFiles} {outboxDir} />
  {/await}
{/if}
{#if mediaPreviewTarget}
  {#await import("./components/OutboxPreviewModal.svelte") then { default: OutboxPreviewModal }}
    <OutboxPreviewModal bind:target={mediaPreviewTarget} />
  {/await}
{/if}
{#if slashModalOpen}
  {#await import("./components/SlashCommandsModal.svelte") then { default: SlashCommandsModal }}
    <SlashCommandsModal
      bind:open={slashModalOpen}
      bind:commands={slashCommands}
      {models}
    />
  {/await}
{/if}
{#if shareOpen}
  {#await import("./components/ShareModal.svelte") then { default: ShareModal }}
    <ShareModal
      bind:open={shareOpen}
      title={shareTitle}
      singleMarkdown={shareSingleMD}
      messages={shareMessages}
      {themeMode}
      {themePalette}
    />
  {/await}
{/if}
{#if automationsOpen}
  {#await import("./components/AutomationsModal.svelte") then { default: AutomationsModal }}
    <AutomationsModal
      bind:open={automationsOpen}
      {models}
      {defaultModel}
      canInstallPWA={Boolean(deferredInstallPrompt)}
      onInstallPWA={handleInstallPWA}
      onOpenConversation={(convId, title) => {
        paneRefs[focusedTabId]?.loadConversation(convId, title);
      }}
      onUnreadChange={(n) => {
        unreadAlerts = n;
      }}
    />
  {/await}
{/if}
{#if evolutionOpen}
  {#await import("./components/EvolutionModal.svelte") then { default: EvolutionModal }}
    <EvolutionModal
      bind:open={evolutionOpen}
      bind:report={evolutionReport}
      onApproveProposal={handleApproveEvolutionProposal}
      onRejectProposal={handleRejectEvolutionProposal}
      onRefreshReport={refreshEvolutionReport}
    />
  {/await}
{/if}

{#if pendingDelete}
  <div
    transition:fade={{ duration: 150 }}
    class="fixed inset-0 bg-[var(--bg-backdrop)] backdrop-blur-sm z-50 flex items-end sm:items-center justify-center p-0 sm:p-4"
  >
    <button
      type="button"
      aria-label="Cancelar exclusão"
      onclick={() => {
        if (!deletingChat) pendingDelete = null;
      }}
      class="absolute inset-0 cursor-default"
    ></button>

    <div
      transition:fly={{ y: 20, duration: 200, easing: cubicOut }}
      class="relative w-full sm:max-w-sm"
    >
      <Card
        class="w-full rounded-t-2xl sm:rounded-2xl p-4 space-y-3 shadow-2xl"
      >
        <div class="flex items-start gap-3">
          <div
            class="p-2 rounded-xl bg-rose-500/12 border border-rose-500/25 text-rose-400 shrink-0"
          >
            <Icon name="trash" size={18} />
          </div>
          <div class="min-w-0 flex-1 space-y-1">
            <h2 class="text-sm font-bold text-foreground">
              Apagar chat?
            </h2>
            <p
              class="text-xs text-muted-foreground leading-relaxed break-words"
            >
              A sessão <span class="font-semibold text-foreground"
                >"{pendingDelete.title}"</span
              > e seu histórico serão removidos permanentemente.
            </p>
          </div>
        </div>

        {#if deleteChatError}
          <div
            class="p-2 rounded-lg bg-rose-500/10 border border-rose-500/30 text-xs text-rose-400"
          >
            {deleteChatError}
          </div>
        {/if}

        <div class="flex items-center justify-end gap-2 pt-1">
          <Button
            variant="outline"
            size="sm"
            disabled={deletingChat}
            onclick={() => (pendingDelete = null)}
          >
            Cancelar
          </Button>
          <Button
            variant="destructiveSolid"
            size="sm"
            disabled={deletingChat}
            onclick={confirmDeleteChat}
          >
            <Icon name="trash" size={13} />
            <span>{deletingChat ? "Apagando..." : "Apagar chat"}</span>
          </Button>
        </div>
      </Card>
    </div>
  </div>
{/if}

{#if toolhubApprovals.length > 0}
  <div
    transition:fly={{ y: -16, duration: 180, easing: cubicOut }}
    class="fixed top-16 right-3 z-50 w-96 max-w-[calc(100vw-1.5rem)] space-y-2"
  >
    {#each toolhubApprovals as apr (apr.id)}
      {@const argsPreview = formatToolHubArgs(apr.args)}
      <Card class="p-3.5 shadow-2xl border-amber-500/50 bg-[var(--bg-elevated)] space-y-2">
        <div class="flex items-start justify-between gap-2">
          <div class="flex items-center gap-1.5 min-w-0">
            <Icon name="shield" size={15} class="text-amber-400 shrink-0" />
            <span class="text-xs font-bold text-amber-400 truncate">
              HITL Tool Hub: {apr.method} {apr.tool_name}
            </span>
          </div>
          <Badge variant="amber" size="xs">{apr.source}</Badge>
        </div>
        <p class="text-[11px] font-mono break-all text-secondary-foreground">
          {apr.target_url}
        </p>
        {#if argsPreview}
          <p class="text-[10px] font-mono break-all text-muted-foreground bg-black/20 rounded px-2 py-1">
            {argsPreview}
          </p>
        {/if}
        {#if toolhubApprovalError}
          <p class="text-[11px] text-rose-400">{toolhubApprovalError}</p>
        {/if}
        <div class="flex items-center justify-between gap-2 pt-0.5">
          <span class="text-[10px] text-muted-foreground">
            {apr.manual_name} • {apr.timeout_sec}s
          </span>
          <div class="flex items-center gap-2">
            <Button
              size="xs"
              variant="destructiveSolid"
              disabled={toolhubApprovalBusyId === apr.id}
              onclick={() => handleToolHubApprovalDecision(apr.id, false)}
            >
              Recusar
            </Button>
            <Button
              size="xs"
              class="bg-emerald-600 hover:bg-emerald-500 text-white"
              disabled={toolhubApprovalBusyId === apr.id}
              onclick={() => handleToolHubApprovalDecision(apr.id, true)}
            >
              <Icon name="check" size={12} />
              <span>{toolhubApprovalBusyId === apr.id ? "Enviando..." : "Aprovar"}</span>
            </Button>
          </div>
        </div>
      </Card>
    {/each}
  </div>
{/if}

{#if liveAlertToast && (toolhubApprovals.length === 0 || liveAlertToast.source !== "toolhub")}
  <div
    transition:fly={{ y: -16, duration: 180, easing: cubicOut }}
    class="fixed top-16 right-3 z-50 w-80 max-w-[calc(100vw-1.5rem)]"
  >
    <Card class="p-3 shadow-2xl border-[var(--accent-border)] space-y-1.5">
      <div class="flex items-start justify-between gap-2">
        <div class="flex items-center gap-1.5 min-w-0">
          <Icon name="bell" size={14} class="text-accent-foreground shrink-0" />
          <span class="text-xs font-bold text-foreground truncate"
            >{liveAlertToast.title}</span
          >
        </div>
        <button
          type="button"
          onclick={() => (liveAlertToast = null)}
          class="text-muted-foreground hover:text-foreground shrink-0"
          aria-label="Fechar alerta"
        >
          <Icon name="close" size={14} />
        </button>
      </div>
      <p
        class="text-[11px] text-secondary-foreground line-clamp-3 break-words"
      >
        {liveAlertToast.message}
      </p>
      <div class="flex items-center justify-between gap-2 pt-0.5">
        <div>
          {#if typeof window !== "undefined" && window.isSecureContext && "Notification" in window && browserNotifPerm === "default"}
            <Button
              variant="link"
              size="xs"
              onclick={handleEnableBrowserFromToast}
              class="px-0 h-auto text-[11px]"
            >
              Ativar no navegador
            </Button>
          {/if}
        </div>
        {#if liveAlertToast.conv_id}
          <Button
            variant="link"
            size="xs"
            onclick={() => {
              if (liveAlertToast?.conv_id) {
                paneRefs[focusedTabId]?.loadConversation(
                  liveAlertToast.conv_id,
                  liveAlertToast.title,
                );
              }
              liveAlertToast = null;
            }}
            class="px-0 h-auto text-[11px] font-semibold"
          >
            Abrir sessão
          </Button>
        {:else if liveAlertToast.source === "evolution"}
          <Button
            variant="link"
            size="xs"
            onclick={() => {
              liveAlertToast = null;
              evolutionOpen = true;
            }}
            class="px-0 h-auto text-[11px] font-semibold"
          >
            Abrir relatório
          </Button>
        {:else if liveAlertToast.source === "toolhub"}
          <Button
            variant="link"
            size="xs"
            onclick={() => {
              liveAlertToast = null;
              toolHubOpen = true;
              void refreshToolHubApprovals();
            }}
            class="px-0 h-auto text-[11px] font-semibold"
          >
            Abrir Tool Hub
          </Button>
        {:else}
          <Button
            variant="link"
            size="xs"
            onclick={() => {
              liveAlertToast = null;
              automationsOpen = true;
            }}
            class="px-0 h-auto text-[11px] font-semibold"
          >
            Ver alertas
          </Button>
        {/if}
      </div>
    </Card>
  </div>
{/if}
