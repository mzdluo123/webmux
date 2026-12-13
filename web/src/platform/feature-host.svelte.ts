import { SvelteMap } from "svelte/reactivity";
import type { Capabilities, FeatureID } from "../contracts/feature-schemas";

// One authenticated browser instance owns two capability layers:
// - `primarySnapshot`: primary control-plane capabilities (auth, relay, push,
//   cloudflare, tailscale, p2p, voice), resident across host switches.
// - `snapshot`: active execution-environment capabilities (workspace, files,
//   code, chat, launch, forward, quick-commands).
// Before discovery and after authentication changes, optional features are
// denied by default.
let snapshot = $state.raw<Capabilities | null>(null);
let primarySnapshot = $state.raw<Capabilities | null>(null);
let capabilityRevision = $state(0);
let primaryCapabilityRevision = $state(0);
let refreshHost: (() => Promise<void>) | undefined;
let refreshPrimaryHost: (() => Promise<void>) | undefined;
const hostCapabilitiesCache = new SvelteMap<string, Capabilities>();

function cacheKey(hostId: string | null): string {
  return hostId ?? "local";
}

export function getCachedHostCapabilities(
  hostId: string | null,
): Capabilities | undefined {
  return hostCapabilitiesCache.get(cacheKey(hostId));
}

export function setCachedHostCapabilities(
  hostId: string | null,
  next: Capabilities,
): void {
  hostCapabilitiesCache.set(cacheKey(hostId), next);
}

export function hasCachedHostCapabilitiesFor(hostId: string | null): boolean {
  return hostCapabilitiesCache.has(cacheKey(hostId));
}

export function clearCachedHostCapabilities(): void {
  hostCapabilitiesCache.clear();
}

function featureSelectionKey(value: Capabilities | null): string {
  return (
    value?.features
      .filter((feature) => feature.enabled)
      .map((feature) => feature.id)
      .sort()
      .join(",") ?? ""
  );
}

function capabilityAvailabilityKey(value: Capabilities | null): string {
  return (
    value?.capabilities
      .filter((capability) => capability.available)
      .map((capability) => capability.id)
      .sort()
      .join(",") ?? ""
  );
}

/** Settings and reconnects share the authenticated host's validated discovery. */
export function requestFeatureHostRefresh(): Promise<void> {
  return refreshHost?.() ?? Promise.resolve();
}

export function onFeatureHostRefresh(refresh: () => Promise<void>): () => void {
  refreshHost = refresh;
  return () => {
    if (refreshHost === refresh) refreshHost = undefined;
  };
}

/** Refreshes the primary entry's capabilities (e.g. after Voice or P2P changes). */
export function requestPrimaryFeatureHostRefresh(): Promise<void> {
  return (refreshPrimaryHost ?? refreshHost)?.() ?? Promise.resolve();
}

export function onPrimaryFeatureHostRefresh(
  refresh: () => Promise<void>,
): () => void {
  refreshPrimaryHost = refresh;
  return () => {
    if (refreshPrimaryHost === refresh) refreshPrimaryHost = undefined;
  };
}

export function featureCapabilityRevision(): number {
  return capabilityRevision;
}

export function anyFeatureCapabilityRevision(): number {
  return capabilityRevision + primaryCapabilityRevision;
}

export function featureSelectionChanged(next: Capabilities): boolean {
  return featureSelectionKey(snapshot) !== featureSelectionKey(next);
}

export function featureEnabled(id: FeatureID): boolean {
  return (
    snapshot?.features.some(
      (feature) => feature.id === id && feature.enabled,
    ) ?? false
  );
}

export function featureAvailable(capabilityID: string): boolean {
  return (
    snapshot?.capabilities.some(
      (capability) => capability.id === capabilityID && capability.available,
    ) ?? false
  );
}

/** Reports whether a primary control-plane feature is enabled on the entry host. */
export function primaryFeatureEnabled(id: FeatureID): boolean {
  const source = primarySnapshot ?? snapshot;
  return (
    source?.features.some((feature) => feature.id === id && feature.enabled) ??
    false
  );
}

/** Reports whether a primary control-plane capability is available on the entry host. */
export function primaryFeatureAvailable(capabilityID: string): boolean {
  const source = primarySnapshot ?? snapshot;
  return (
    source?.capabilities.some(
      (capability) => capability.id === capabilityID && capability.available,
    ) ?? false
  );
}

export function setFeatureCapabilities(next: Capabilities): void {
  const changed =
    featureSelectionChanged(next) ||
    capabilityAvailabilityKey(snapshot) !== capabilityAvailabilityKey(next);
  snapshot = next;
  if (changed) capabilityRevision++;
}

export function setPrimaryFeatureCapabilities(next: Capabilities): void {
  const changed =
    featureSelectionKey(primarySnapshot) !== featureSelectionKey(next) ||
    capabilityAvailabilityKey(primarySnapshot) !==
      capabilityAvailabilityKey(next);
  primarySnapshot = next;
  hostCapabilitiesCache.set("local", next);
  if (changed) primaryCapabilityRevision++;
}

export function resetFeatureCapabilities(): void {
  if (snapshot) capabilityRevision++;
  snapshot = null;
}

export function resetPrimaryFeatureCapabilities(): void {
  if (primarySnapshot) primaryCapabilityRevision++;
  primarySnapshot = null;
}
