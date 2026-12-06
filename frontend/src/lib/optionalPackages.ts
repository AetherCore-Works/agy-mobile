/// <reference types="vite/client" />
import type { Component } from 'svelte';

type LazySvelteModule = () => Promise<{ default?: Component<any> }>;

// Standardized optional package UI discovery: packages/<modulo>/ui/*Panel.svelte.
// Each matched file is automatically code-split by Vite and loaded lazily on demand.
const optionalPanelLoaders = import.meta.glob('../../../packages/*/ui/*Panel.svelte') as Record<
  string,
  LazySvelteModule
>;

const PACKAGE_PANEL_PATH_RE = /\/packages\/([a-z0-9_-]+)\/ui\/[^/]+Panel\.svelte$/i;

const loadersByModuleId = new Map<string, LazySvelteModule>();
for (const [rawPath, loader] of Object.entries(optionalPanelLoaders)) {
  const normalized = rawPath.replace(/\\/g, '/');
  const match = PACKAGE_PANEL_PATH_RE.exec(normalized);
  if (!match) continue;
  const moduleId = match[1].toLowerCase();
  if (!loadersByModuleId.has(moduleId)) {
    loadersByModuleId.set(moduleId, loader);
  }
}

export function optionalPackageEnvFlag(moduleId: string): string {
  return `ENABLE_${moduleId.trim().replace(/-/g, '_').toUpperCase()}`;
}

export function optionalPackageDir(moduleId: string): string {
  return `packages/${moduleId.trim().toLowerCase()}`;
}

export function listDiscoveredOptionalPackages(): string[] {
  return Array.from(loadersByModuleId.keys()).sort();
}

export function hasOptionalPackagePanel(moduleId: string): boolean {
  return loadersByModuleId.has(moduleId.trim().toLowerCase());
}

export async function loadOptionalPackagePanel<
  Props extends Record<string, any> = Record<string, any>,
>(moduleId: string): Promise<Component<Props> | null> {
  const loader = loadersByModuleId.get(moduleId.trim().toLowerCase());
  if (!loader) return null;
  const mod = await loader();
  return (mod?.default as Component<Props> | undefined) ?? null;
}
