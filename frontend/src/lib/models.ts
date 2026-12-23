import type { ModelInfo } from "./api";

export type EffortLevel = "low" | "medium" | "high" | "xhigh";

export const EFFORT_ORDER: readonly EffortLevel[] = [
  "low",
  "medium",
  "high",
  "xhigh",
];

export const EFFORT_LABELS: Record<EffortLevel, string> = {
  low: "Low",
  medium: "Med",
  high: "High",
  xhigh: "Extra",
};

const DEFAULT_EFFORT_PREFERENCE: readonly EffortLevel[] = [
  "high",
  "medium",
  "low",
  "xhigh",
];

export interface ModelFamily {
  key: string;
  name: string;
  type: "cloud" | "local";
  badge: string;
  hasEffortVariants: boolean;
  variants: Partial<Record<EffortLevel, ModelInfo>>;
  availableEfforts: EffortLevel[];
  defaultEffort: EffortLevel | "";
  defaultModelId: string;
}

export interface ResolvedFamilySelection {
  family: ModelFamily | null;
  familyKey: string;
  effort: EffortLevel | "";
  resolvedModelId: string;
}

export function normalizeEffortLevel(raw: string): EffortLevel | "" {
  const norm = raw.trim().toLowerCase();
  if (norm === "max") return "xhigh";
  if (norm === "low" || norm === "medium" || norm === "high" || norm === "xhigh") {
    return norm;
  }
  return "";
}

export function parseModelEffort(modelId: string): {
  familyKey: string;
  effort: EffortLevel | "";
} {
  const id = modelId.trim();
  if (!id || id.startsWith("ollama:")) {
    return { familyKey: id, effort: "" };
  }
  const match = id.match(/^(.*)-(low|medium|high|xhigh)$/i);
  if (!match) {
    return { familyKey: id, effort: "" };
  }
  return {
    familyKey: match[1],
    effort: match[2].toLowerCase() as EffortLevel,
  };
}

export function stripEffortFromName(name: string): string {
  return name
    .replace(/\s*\((?:low|medium|med|high|xhigh|extra)\)\s*$/i, "")
    .trim();
}

export function groupModelFamilies(models: ModelInfo[]): ModelFamily[] {
  const families: ModelFamily[] = [];
  const byKey = new Map<string, ModelFamily>();

  for (const m of models) {
    const parsed = parseModelEffort(m.id);
    if (!parsed.effort) {
      const existing = byKey.get(m.id);
      if (existing) continue;
      const standalone: ModelFamily = {
        key: m.id,
        name: m.name,
        type: m.type,
        badge: m.badge,
        hasEffortVariants: false,
        variants: {},
        availableEfforts: [],
        defaultEffort: "",
        defaultModelId: m.id,
      };
      byKey.set(m.id, standalone);
      families.push(standalone);
      continue;
    }

    let fam = byKey.get(parsed.familyKey);
    if (!fam) {
      fam = {
        key: parsed.familyKey,
        name: stripEffortFromName(m.name) || m.name,
        type: m.type,
        badge: m.badge,
        hasEffortVariants: true,
        variants: {},
        availableEfforts: [],
        defaultEffort: "",
        defaultModelId: m.id,
      };
      byKey.set(parsed.familyKey, fam);
      families.push(fam);
    }

    if (!fam.variants[parsed.effort]) {
      fam.variants[parsed.effort] = m;
    }
  }

  for (const fam of families) {
    if (!fam.hasEffortVariants) continue;
    fam.availableEfforts = EFFORT_ORDER.filter((lvl) => Boolean(fam.variants[lvl]));
    const preferred =
      DEFAULT_EFFORT_PREFERENCE.find((lvl) => Boolean(fam.variants[lvl])) ??
      fam.availableEfforts[0] ??
      "";
    fam.defaultEffort = preferred;
    if (preferred && fam.variants[preferred]) {
      fam.defaultModelId = fam.variants[preferred]!.id;
      fam.badge = fam.variants[preferred]!.badge || fam.badge;
    }
  }

  return families;
}

export function formatFamilyLabel(fam: ModelFamily): string {
  return fam.name;
}

export function formatModelOptionLabel(m: ModelInfo): string {
  if (
    !m.badge ||
    m.type === "local" ||
    m.name.toLowerCase().includes(m.badge.toLowerCase())
  ) {
    return m.name;
  }
  return `${m.name} (${m.badge})`;
}

export function resolveFamilySelection(
  families: ModelFamily[],
  selectedModelId: string,
  explicitEffort: string,
): ResolvedFamilySelection {
  const parsed = parseModelEffort(selectedModelId);
  const normExplicit = normalizeEffortLevel(explicitEffort);

  const family =
    families.find(
      (f) =>
        f.key === selectedModelId ||
        f.key === parsed.familyKey ||
        f.defaultModelId === selectedModelId ||
        Object.values(f.variants).some((v) => v?.id === selectedModelId),
    ) ?? null;

  if (!family) {
    return {
      family: null,
      familyKey: parsed.familyKey || selectedModelId,
      effort: selectedModelId.startsWith("ollama:")
        ? ""
        : normExplicit || parsed.effort,
      resolvedModelId: selectedModelId,
    };
  }

  if (!family.hasEffortVariants) {
    return {
      family,
      familyKey: family.key,
      effort: family.type === "local" ? "" : normExplicit,
      resolvedModelId: family.defaultModelId,
    };
  }

  const chosenEffort: EffortLevel | "" =
    (normExplicit && family.variants[normExplicit] ? normExplicit : "") ||
    (parsed.effort && family.variants[parsed.effort] ? parsed.effort : "") ||
    family.defaultEffort ||
    family.availableEfforts[0] ||
    "";

  const resolvedModelId =
    (chosenEffort && family.variants[chosenEffort]?.id) || family.defaultModelId;

  return {
    family,
    familyKey: family.key,
    effort: chosenEffort,
    resolvedModelId,
  };
}
