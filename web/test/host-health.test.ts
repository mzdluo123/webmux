import { describe, expect, it } from "vite-plus/test";
import {
  aggregateHostStrain,
  formatBytes,
  hostStrain,
} from "../src/domains/sessions/host-health";

const health = (one: number, cpus = 4) => ({
  ok: true as const,
  sessions: 0,
  load: { one, five: one, fifteen: one, cpus },
});

const cpuHealth = (percent: number, cpus = 16) => ({
  ok: true as const,
  sessions: 0,
  cpu: { percent, cpus },
});

describe("hostStrain", () => {
  it("is quiet for a fast, idle host", () => {
    expect(hostStrain(200, health(2))).toBe("");
    expect(hostStrain(10, cpuHealth(80))).toBe("");
  });
  it("flags latency above 200 ms only", () => {
    expect(hostStrain(201, null)).not.toBe("");
    expect(hostStrain(null, null)).toBe("");
  });
  it("flags one-minute load above half the cores", () => {
    expect(hostStrain(10, health(2.01))).not.toBe("");
    expect(hostStrain(10, health(2))).toBe("");
  });
  it("flags sampled CPU utilization above 80%", () => {
    expect(hostStrain(10, cpuHealth(80.1))).not.toBe("");
    expect(hostStrain(10, cpuHealth(79.9))).toBe("");
  });
  it("ignores load and cpu when the host reports none", () => {
    expect(hostStrain(10, { ok: true, sessions: 0 })).toBe("");
  });
});

describe("aggregateHostStrain", () => {
  it("returns null when all online hosts are healthy", () => {
    expect(
      aggregateHostStrain([
        {
          name: "RainbitX",
          online: true,
          latency: 4,
          health: cpuHealth(25),
        },
        {
          name: "WSL (Debian)",
          online: true,
          latency: 8,
          health: health(1.2, 8),
        },
      ]),
    ).toBeNull();
  });

  it("reports a strained peer host even when the primary host is healthy", () => {
    const alert = aggregateHostStrain([
      {
        name: "RainbitX",
        online: true,
        latency: 4,
        health: cpuHealth(20),
      },
      {
        name: "WSL (Debian)",
        online: true,
        latency: 8,
        health: health(5.5, 8),
      },
    ]);
    expect(alert?.hostName).toBe("WSL (Debian)");
    expect(alert?.strain).not.toBe("");
  });

  it("reports a strained Windows primary host via sampled CPU", () => {
    const alert = aggregateHostStrain([
      {
        name: "RainbitX",
        online: true,
        latency: 6,
        health: cpuHealth(92.5),
      },
      {
        name: "WSL (Debian)",
        online: true,
        latency: 9,
        health: health(0.4, 8),
      },
    ]);
    expect(alert?.hostName).toBe("RainbitX");
    expect(alert?.strain).not.toBe("");
  });

  it("skips offline hosts when computing active strain", () => {
    expect(
      aggregateHostStrain([
        {
          name: "WSL (Ubuntu)",
          online: false,
          latency: 500,
          health: health(9, 4),
        },
      ]),
    ).toBeNull();
  });
});

describe("formatBytes", () => {
  it("scales to the largest fitting unit", () => {
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(4 * 1024 ** 3)).toBe("4.0 GB");
  });
});
