import type { Component } from 'svelte';
import { loadOptionalPackagePanel } from './optionalPackages';

export async function loadOptionalCockpitPanel(): Promise<Component<{ active?: boolean }> | null> {
  return loadOptionalPackagePanel<{ active?: boolean }>('cockpit');
}
