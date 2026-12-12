import { SvelteMap } from "svelte/reactivity";
import type { HostSummary } from "../../contracts/schemas";
import {
  createPeerHost,
  type InternalPeerHost,
  type PeerHostEntry,
  type PeerHostSeed,
} from "./peer-host-client.svelte";

export type { PeerHostSeed };

export interface PeerHostsPool {
  readonly entries: ReadonlyMap<string, PeerHostEntry>;
  get(hostId: string): PeerHostEntry | undefined;
  sync(
    hosts: readonly HostSummary[],
    activeHostId: string,
    outgoingActive?: { hostId: string; seed: PeerHostSeed },
  ): void;
  takeSeed(hostId: string): PeerHostSeed | undefined;
  refreshRepositories(hostId?: string, force?: boolean): Promise<void>;
  measureAllHealth(): Promise<void>;
  loadAllQuotas(refresh?: boolean): Promise<void>;
  dispose(): void;
}

/** Maintains live sidebar feeds for every online non-active host in multi-host mode. */
export function createPeerHostsPool(): PeerHostsPool {
  const peers = new SvelteMap<string, InternalPeerHost>();
  const lastSeeds = new SvelteMap<string, PeerHostSeed>();

  function sync(
    hosts: readonly HostSummary[],
    activeHostId: string,
    outgoingActive?: { hostId: string; seed: PeerHostSeed },
  ) {
    if (outgoingActive) {
      lastSeeds.set(outgoingActive.hostId, outgoingActive.seed);
    }
    const desired = new SvelteMap<string, HostSummary>();
    if (hosts.length > 1) {
      for (const host of hosts) {
        if (host.online && host.id !== activeHostId) {
          desired.set(host.id, host);
        }
      }
    }

    for (const [id, entry] of peers.entries()) {
      if (!desired.has(id)) {
        lastSeeds.set(id, entry.seedSnapshot());
        entry.dispose();
        peers.delete(id);
      }
    }

    for (const [id, host] of desired) {
      const existing = peers.get(id);
      if (existing) {
        existing.updateHost(host);
      } else {
        const seed = lastSeeds.get(id);
        peers.set(id, createPeerHost(host, seed));
      }
    }
  }

  return {
    get entries() {
      return peers;
    },
    get(hostId: string) {
      return peers.get(hostId);
    },
    sync,
    takeSeed(hostId: string) {
      const entry = peers.get(hostId);
      if (entry) return entry.seedSnapshot();
      return lastSeeds.get(hostId);
    },
    async refreshRepositories(hostId?: string, force = false) {
      if (hostId) {
        await peers.get(hostId)?.refreshRepositories(force);
        return;
      }
      await Promise.all(
        [...peers.values()].map((entry) => entry.refreshRepositories(force)),
      );
    },
    async measureAllHealth() {
      await Promise.all(
        [...peers.values()].map((entry) => entry.measureHealth()),
      );
    },
    async loadAllQuotas(refresh = false) {
      await Promise.all(
        [...peers.values()].map((entry) => entry.loadQuotas(refresh)),
      );
    },
    dispose() {
      for (const entry of peers.values()) entry.dispose();
      peers.clear();
      lastSeeds.clear();
    },
  };
}
