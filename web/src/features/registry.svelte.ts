import type { FeatureID } from "../contracts/feature-schemas";
import {
  featureEnabled,
  primaryFeatureAvailable,
  primaryFeatureEnabled,
} from "../platform/feature-host.svelte";
import { errorMessage } from "../platform/error";
import { relayAuth } from "../platform/relay-auth.svelte";
import {
  loadCreateSettingsContributions,
  resetCreateSettingsContributions,
} from "./create";
import type * as WorkspaceEntry from "./entries/workspace";
import type * as LaunchEntry from "./entries/launch";
import type * as ChatEntry from "./entries/chat";
import type * as NotificationsEntry from "./entries/notifications";
import type * as ForwardEntry from "./entries/forward";
import type * as P2PEntry from "./entries/p2p";
import type * as CodeEntry from "./entries/code";
import type * as CloudflareEntry from "./entries/cloudflare";
import type * as TailscaleEntry from "./entries/tailscale";

const entries = {
  workspace: () => import("./entries/workspace"),
  launch: () => import("./entries/launch"),
  chat: () => import("./entries/chat"),
  notifications: () => import("./entries/notifications"),
  forward: () => import("./entries/forward"),
  p2p: () => import("./entries/p2p"),
  code: () => import("./entries/code"),
  cloudflare: () => import("./entries/cloudflare"),
  tailscale: () => import("./entries/tailscale"),
} as const;

interface Entries {
  workspace?: typeof WorkspaceEntry;
  launch?: typeof LaunchEntry;
  chat?: typeof ChatEntry;
  notifications?: typeof NotificationsEntry;
  forward?: typeof ForwardEntry;
  p2p?: typeof P2PEntry;
  code?: typeof CodeEntry;
  cloudflare?: typeof CloudflareEntry;
  tailscale?: typeof TailscaleEntry;
}
let loaded = $state.raw<Entries>({});
let errors = $state.raw<Partial<Record<FeatureID, string>>>({});
let generation = 0;
let runtimes: Partial<
  Record<FeatureID, { available: boolean; dispose?: () => void }>
> = {};

type HostContext = { forwardAuth: boolean; codePopout: boolean };

const PRIMARY_ENTRIES = new Set<keyof typeof entries>([
  "notifications",
  "p2p",
  "cloudflare",
  "tailscale",
]);

function isEntryEnabled(id: keyof typeof entries): boolean {
  return PRIMARY_ENTRIES.has(id)
    ? primaryFeatureEnabled(id)
    : featureEnabled(id);
}

/** Rebind only the lifecycle whose business availability changed. */
export function refreshFeatureRuntimes(context: HostContext): void {
  for (const [id, capability] of [
    ["notifications", "notifications.push"],
    ["p2p", "p2p.direct"],
  ] as const) {
    const entry = loaded[id];
    if (!entry) continue;
    const available =
      primaryFeatureAvailable(capability) ||
      (id === "p2p" &&
        primaryFeatureEnabled("p2p") &&
        relayAuth.authenticated &&
        primaryFeatureAvailable("relay.hybrid"));
    const previous = runtimes[id];
    if (previous?.available === available) continue;
    previous?.dispose?.();
    runtimes[id] = { available, dispose: entry.start(context) };
  }
}

export const featureContributions = {
  get entries() {
    return loaded;
  },
  get errors() {
    return errors;
  },
};

export async function loadFeatureContributions(
  context: HostContext,
  options: { preservePrimaryRuntimes?: boolean } = {},
): Promise<void> {
  const preservePrimary = Boolean(options.preservePrimaryRuntimes);
  const previousEntries = preservePrimary ? loaded : {};
  const previousErrors = preservePrimary ? errors : {};
  if (preservePrimary) {
    generation++;
  } else {
    disposeFeatureContributions();
  }
  const current = generation;
  const nextEntries: Entries = {};
  const nextErrors: Partial<Record<FeatureID, string>> = {};
  if (preservePrimary) {
    for (const id of PRIMARY_ENTRIES) {
      if (previousEntries[id]) {
        Object.assign(nextEntries, { [id]: previousEntries[id] });
      }
      if (previousErrors[id]) {
        nextErrors[id] = previousErrors[id];
      }
    }
  }
  await Promise.all(
    Object.entries(entries).map(async ([key, load]) => {
      const id = key as keyof typeof entries;
      if (preservePrimary && PRIMARY_ENTRIES.has(id) && nextEntries[id]) return;
      if (!isEntryEnabled(id)) return;
      if (preservePrimary && previousEntries[id]) {
        Object.assign(nextEntries, { [id]: previousEntries[id] });
        return;
      }
      try {
        const entry = await load();
        if (generation !== current) return;
        if (preservePrimary) {
          Object.assign(nextEntries, { [id]: entry });
        } else {
          loaded = { ...loaded, [id]: entry };
          refreshFeatureRuntimes(context);
        }
      } catch (error) {
        if (generation === current) {
          if (preservePrimary) {
            nextErrors[id] = errorMessage(error);
          } else {
            errors = { ...errors, [id]: errorMessage(error) };
          }
        }
      }
    }),
  );
  if (generation !== current) return;
  if (preservePrimary) {
    loaded = nextEntries;
    errors = nextErrors;
    refreshFeatureRuntimes(context);
  }
  const contributionErrors = await loadCreateSettingsContributions();
  if (generation === current) errors = { ...errors, ...contributionErrors };
}

export function disposeFeatureContributions(): void {
  generation++;
  for (const runtime of Object.values(runtimes).reverse()) runtime.dispose?.();
  loaded.notifications?.teardown();
  runtimes = {};
  loaded = {};
  errors = {};
  resetCreateSettingsContributions();
}
