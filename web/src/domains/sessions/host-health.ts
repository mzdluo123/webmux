import { m } from "$lib/paraglide/messages.js";
import type { Health } from "../../contracts/schemas";

/** A health round trip slower than this marks the host as strained. */
export const SLOW_LATENCY_MS = 200;
/** One-minute load above this share of the cores marks the host as busy. */
export const BUSY_LOAD_RATIO = 0.5;
/** Sampled CPU utilization above this percentage marks the host as busy. */
export const BUSY_CPU_PERCENT = 80;

/** Why the host looks strained, or "" when it does not. */
export function hostStrain(latency: number | null, health: Health | null) {
  if (latency !== null && latency > SLOW_LATENCY_MS)
    return m.s3_host_high_latency();
  const load = health?.load;
  if (load && load.one > load.cpus * BUSY_LOAD_RATIO)
    return m.s3_host_high_load();
  const cpu = health?.cpu;
  if (cpu && cpu.percent > BUSY_CPU_PERCENT) return m.s3_host_high_load();
  return "";
}

export interface HostStrainInput {
  readonly name: string;
  readonly online: boolean;
  readonly latency: number | null;
  readonly health: Health | null;
}

export interface HostStrainAlert {
  readonly hostName: string;
  readonly strain: string;
}

/** Returns the first strained online host across an aggregated fleet, or null. */
export function aggregateHostStrain(
  hosts: readonly HostStrainInput[],
): HostStrainAlert | null {
  for (const item of hosts) {
    if (!item.online) continue;
    const strain = hostStrain(item.latency, item.health);
    if (strain) return { hostName: item.name, strain };
  }
  return null;
}

const units = ["B", "KB", "MB", "GB", "TB"];

/** Bytes as a short binary-unit size such as "3.9 GB". */
export function formatBytes(bytes: number) {
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${unit === 0 ? value : value.toFixed(1)} ${units[unit]}`;
}
