import { describe, expect, test, vi } from "vite-plus/test";
import {
  activeBrowserDraftStorage,
  browserDraftStorage,
  clearAllDraftStorage,
  createDraftStorage,
  draftRetention,
  draftStorageLimit,
  scratchEntriesLimit,
  scratchEntryLimit,
  scratchStorageLimit,
  summarizeAllDraftStorage,
} from "../src/domains/terminal/draft-storage";
import { savedStorageLabel } from "../src/domains/terminal/session-terminal-io";
import type { StoredDraft, StoredScratch } from "../src/contracts/schemas";
import { setActiveHostId } from "../src/platform/storage";
import { m } from "$lib/paraglide/messages.js";

class MemoryStorage implements Storage {
  data = new Map<string, string>();
  get length() {
    return this.data.size;
  }
  clear() {
    this.data.clear();
  }
  getItem(key: string) {
    return this.data.get(key) ?? null;
  }
  key(index: number) {
    return [...this.data.keys()][index] ?? null;
  }
  removeItem(key: string) {
    this.data.delete(key);
  }
  setItem(key: string, value: string) {
    this.data.set(key, value);
  }
}

const draft = (sessionId: string, savedAt: number, text = "draft") =>
  ({
    v: 1,
    sessionId,
    generation: "0123456789abcdef",
    text,
    savedAt,
    submission: null,
  }) satisfies StoredDraft;

const scratch = (
  sessionId: string,
  savedAt: number,
  entries: { id: string; text: string }[],
) =>
  ({
    v: 1,
    sessionId,
    generation: "0123456789abcdef",
    entries: entries.map((entry) => ({
      ...entry,
      createdAt: savedAt,
      updatedAt: savedAt,
    })),
    savedAt,
  }) satisfies StoredScratch;

describe("browser draft storage", () => {
  test("round-trips drafts and unconfirmed submissions per session", () => {
    const memory = new MemoryStorage();
    const storage = createDraftStorage(memory, () => 1000);
    const pending = {
      ...draft("aaaaaaaa", 1000, "中文🙂\nsecond"),
      submission: { id: "s-00000001", state: "received" as const, at: 900 },
    };
    expect(storage.save(pending)).toBe(true);
    expect(storage.save(draft("bbbbbbbb", 1000))).toBe(true);
    expect(createDraftStorage(memory, () => 2000).load("aaaaaaaa")).toEqual(
      pending,
    );
    expect(storage.count()).toBe(2);
    // An empty draft without a submission leaves nothing behind.
    storage.save(draft("bbbbbbbb", 1000, ""));
    expect(storage.load("bbbbbbbb")).toBeNull();
    expect(memory.getItem("webmux.draft.bbbbbbbb")).toBeNull();
  });

  test("expired, corrupt and misfiled entries are pruned on open", () => {
    const memory = new MemoryStorage();
    memory.setItem(
      "webmux.draft.aaaaaaaa",
      JSON.stringify(draft("aaaaaaaa", 0)),
    );
    memory.setItem("webmux.draft.bbbbbbbb", "{not json");
    memory.setItem(
      "webmux.draft.cccccccc",
      JSON.stringify(draft("dddddddd", draftRetention)),
    );
    memory.setItem(
      "webmux.draft.eeeeeeee",
      JSON.stringify(draft("eeeeeeee", draftRetention)),
    );
    memory.setItem("webmux.token", "secret");
    const storage = createDraftStorage(memory, () => draftRetention + 1);
    expect([...memory.data.keys()].sort()).toEqual([
      "webmux.draft.eeeeeeee",
      "webmux.token",
    ]);
    expect(storage.load("eeeeeeee")?.text).toBe("draft");
  });

  test("keep() drops drafts of sessions the server no longer has", () => {
    const storage = createDraftStorage(new MemoryStorage(), () => 1);
    storage.save(draft("aaaaaaaa", 1));
    storage.save(draft("bbbbbbbb", 1));
    storage.keep(["bbbbbbbb", "cccccccc"]);
    expect(storage.load("aaaaaaaa")).toBeNull();
    expect(storage.load("bbbbbbbb")).not.toBeNull();
  });

  test("turning persistence off deletes saved drafts and stops saving", () => {
    const memory = new MemoryStorage();
    const storage = createDraftStorage(memory, () => 1);
    storage.save(draft("aaaaaaaa", 1));
    storage.setEnabled(false);
    expect(storage.enabled).toBe(false);
    expect(storage.count()).toBe(0);
    expect(storage.save(draft("aaaaaaaa", 1))).toBe(false);
    expect(createDraftStorage(memory).enabled).toBe(false);
    storage.setEnabled(true);
    expect(storage.save(draft("aaaaaaaa", 1))).toBe(true);
  });

  test("round-trips scratch entries and counts entries separately from drafts", () => {
    const memory = new MemoryStorage();
    const storage = createDraftStorage(memory, () => 1000);
    expect(
      storage.saveScratch(
        scratch("aaaaaaaa", 1000, [
          { id: "s-000001", text: "first" },
          { id: "s-000002", text: "中文🙂" },
        ]),
      ),
    ).toBe(true);
    expect(
      storage.saveScratch(
        scratch("bbbbbbbb", 1000, [{ id: "s-000003", text: "other" }]),
      ),
    ).toBe(true);
    expect(
      createDraftStorage(memory, () => 2000).loadScratch("aaaaaaaa")?.entries,
    ).toEqual([
      {
        id: "s-000001",
        text: "first",
        createdAt: 1000,
        updatedAt: 1000,
      },
      {
        id: "s-000002",
        text: "中文🙂",
        createdAt: 1000,
        updatedAt: 1000,
      },
    ]);
    expect(storage.count()).toBe(0);
    expect(storage.scratchCount()).toBe(3);
    // Empty scratch lists leave nothing behind.
    storage.saveScratch(scratch("bbbbbbbb", 1000, []));
    expect(storage.loadScratch("bbbbbbbb")).toBeNull();
    expect(memory.getItem("webmux.scratch.bbbbbbbb")).toBeNull();
  });

  test("expired, corrupt, duplicate and oversized scratch records are pruned on open", () => {
    const memory = new MemoryStorage();
    memory.setItem(
      "webmux.scratch.aaaaaaaa",
      JSON.stringify(scratch("aaaaaaaa", 0, [{ id: "s-000001", text: "old" }])),
    );
    memory.setItem("webmux.scratch.bbbbbbbb", "{not json");
    memory.setItem(
      "webmux.scratch.cccccccc",
      JSON.stringify(
        scratch("cccccccc", draftRetention, [
          { id: "s-000002", text: "duplicate" },
          { id: "s-000002", text: "duplicate" },
        ]),
      ),
    );
    memory.setItem(
      "webmux.scratch.dddddddd",
      JSON.stringify(
        scratch("dddddddd", draftRetention, [
          { id: "s-000003", text: "x".repeat(scratchEntryLimit + 1) },
        ]),
      ),
    );
    memory.setItem(
      "webmux.scratch.eeeeeeee",
      JSON.stringify(
        scratch("eeeeeeee", draftRetention, [{ id: "s-000004", text: "keep" }]),
      ),
    );
    const storage = createDraftStorage(memory, () => draftRetention + 1);
    expect([...memory.data.keys()].sort()).toEqual(["webmux.scratch.eeeeeeee"]);
    expect(storage.loadScratch("eeeeeeee")?.entries[0]!.text).toBe("keep");
  });

  test("keep, remove and clear cover scratch and current drafts", () => {
    const memory = new MemoryStorage();
    const storage = createDraftStorage(memory, () => 1);
    storage.save(draft("aaaaaaaa", 1));
    storage.saveScratch(
      scratch("aaaaaaaa", 1, [{ id: "s-000001", text: "a" }]),
    );
    storage.saveScratch(
      scratch("bbbbbbbb", 1, [{ id: "s-000002", text: "b" }]),
    );
    storage.keep(["bbbbbbbb"]);
    expect(storage.load("aaaaaaaa")).toBeNull();
    expect(storage.loadScratch("aaaaaaaa")).toBeNull();
    expect(storage.loadScratch("bbbbbbbb")).not.toBeNull();
    storage.remove("bbbbbbbb");
    expect(memory.data.size).toBe(0);
    storage.save(draft("cccccccc", 1));
    storage.saveScratch(
      scratch("cccccccc", 1, [{ id: "s-000003", text: "c" }]),
    );
    storage.clear();
    expect(memory.data.size).toBe(0);
  });

  test("scratch limits and unavailable storage reject only the scratch list", () => {
    const memory = new MemoryStorage();
    const storage = createDraftStorage(memory, () => 1);
    storage.save(draft("aaaaaaaa", 1));
    storage.saveScratch(
      scratch("aaaaaaaa", 1, [{ id: "s-000000", text: "saved" }]),
    );
    const tooLong = scratch("aaaaaaaa", 1, [
      { id: "s-000001", text: "x".repeat(scratchEntryLimit + 1) },
    ]);
    expect(storage.saveScratch(tooLong)).toBe(false);
    // A rejected write keeps the last successfully saved scratch record.
    expect(storage.loadScratch("aaaaaaaa")?.entries[0]!.text).toBe("saved");
    expect(storage.load("aaaaaaaa")).not.toBeNull();
    const tooMany = scratch(
      "aaaaaaaa",
      1,
      Array.from({ length: scratchEntriesLimit + 1 }, (_, index) => ({
        id: `s-${String(index).padStart(6, "0")}`,
        text: "x",
      })),
    );
    expect(storage.saveScratch(tooMany)).toBe(false);
    expect(storage.loadScratch("aaaaaaaa")?.entries[0]!.text).toBe("saved");
    const tooMuch = scratch(
      "aaaaaaaa",
      1,
      Array.from({ length: 6 }, (_, index) => ({
        id: `s-${String(index).padStart(6, "0")}`,
        text: "x".repeat(scratchEntryLimit),
      })),
    );
    expect(scratchStorageLimit).toBeLessThan(6 * scratchEntryLimit);
    expect(storage.saveScratch(tooMuch)).toBe(false);
    expect(storage.loadScratch("aaaaaaaa")?.entries[0]!.text).toBe("saved");
    const full = new MemoryStorage();
    full.setItem = () => {
      throw new DOMException("quota", "QuotaExceededError");
    };
    expect(
      createDraftStorage(full, () => 1).saveScratch(
        scratch("aaaaaaaa", 1, [{ id: "s-000001", text: "x" }]),
      ),
    ).toBe(false);
    const missing = createDraftStorage(null);
    expect(
      missing.saveScratch(
        scratch("aaaaaaaa", 1, [{ id: "s-000001", text: "x" }]),
      ),
    ).toBe(false);
  });

  test("oversized drafts and unavailable storage degrade to memory only", () => {
    const storage = createDraftStorage(new MemoryStorage(), () => 1);
    storage.save(draft("aaaaaaaa", 1));
    expect(
      storage.save(draft("aaaaaaaa", 1, "x".repeat(draftStorageLimit + 1))),
    ).toBe(false);
    expect(storage.load("aaaaaaaa")).toBeNull();
    const full = new MemoryStorage();
    full.setItem = () => {
      throw new DOMException("quota", "QuotaExceededError");
    };
    expect(createDraftStorage(full).save(draft("aaaaaaaa", 1))).toBe(false);
    const missing = createDraftStorage(null);
    expect(missing.enabled).toBe(false);
    expect(missing.save(draft("aaaaaaaa", 1))).toBe(false);
    expect(missing.load("aaaaaaaa")).toBeNull();
  });

  test("isolates drafts, scratch, reconciliation and clear per hostId", () => {
    const memory = new MemoryStorage();
    vi.stubGlobal("localStorage", memory);
    try {
      const hostA = createDraftStorage(memory, () => 1000, {
        hostId: "host-a",
      });
      const hostB = createDraftStorage(memory, () => 1000, {
        hostId: "host-b",
      });

      // Same session ID on two hosts sharing one browser origin never collides.
      expect(hostA.save(draft("aaaaaaaa", 1000, "from host A"))).toBe(true);
      expect(hostB.save(draft("aaaaaaaa", 1000, "from host B"))).toBe(true);
      expect(
        hostA.saveScratch(
          scratch("aaaaaaaa", 1000, [{ id: "s-000001", text: "note A" }]),
        ),
      ).toBe(true);
      expect(
        hostB.saveScratch(
          scratch("aaaaaaaa", 1000, [
            { id: "s-000001", text: "note B1" },
            { id: "s-000002", text: "note B2" },
          ]),
        ),
      ).toBe(true);

      expect(hostA.load("aaaaaaaa")?.text).toBe("from host A");
      expect(hostB.load("aaaaaaaa")?.text).toBe("from host B");
      expect(hostA.count()).toBe(1);
      expect(hostA.scratchCount()).toBe(1);
      expect(hostB.scratchCount()).toBe(2);

      // Snapshot reconciliation on host-a with an empty list must keep host-b intact.
      hostA.keep([]);
      expect(hostA.load("aaaaaaaa")).toBeNull();
      expect(hostA.loadScratch("aaaaaaaa")).toBeNull();
      expect(hostB.load("aaaaaaaa")?.text).toBe("from host B");
      expect(hostB.scratchCount()).toBe(2);

      // Disabling draft persistence is device-scoped and clears drafts across all hosts.
      hostA.save(draft("bbbbbbbb", 1000, "temp"));
      hostA.setEnabled(false);
      expect(hostA.enabled).toBe(false);
      expect(hostB.enabled).toBe(false);
      expect(memory.getItem("webmux.draftPersistence")).toBe("off");
      expect(hostA.count()).toBe(0);
      expect(hostB.count()).toBe(0);

      // browserDraftStorage switches scope with activeHostId while sharing the device switch.
      hostA.setEnabled(true);
      expect(hostB.enabled).toBe(true);
      const fresh = Date.now();
      expect(
        createDraftStorage(memory, () => fresh, { hostId: "host-a" }).save(
          draft("cccccccc", fresh, "fresh A"),
        ),
      ).toBe(true);
      expect(
        createDraftStorage(memory, () => fresh, { hostId: "host-b" }).save(
          draft("cccccccc", fresh, "fresh B"),
        ),
      ).toBe(true);
      setActiveHostId("host-a");
      expect(browserDraftStorage().load("cccccccc")?.text).toBe("fresh A");
      setActiveHostId("host-b");
      expect(browserDraftStorage().load("cccccccc")?.text).toBe("fresh B");
    } finally {
      setActiveHostId(null);
      vi.unstubAllGlobals();
    }
  });

  test("activeBrowserDraftStorage routes storage operations, reconciliation and labels per active host", () => {
    const memory = new MemoryStorage();
    vi.stubGlobal("localStorage", memory);
    try {
      const storage = activeBrowserDraftStorage();
      const now = Date.now();

      setActiveHostId("host-a");
      expect(storage.save(draft("aaaaaaaa", now, "draft on host A"))).toBe(
        true,
      );
      expect(
        storage.saveScratch(
          scratch("aaaaaaaa", now, [
            { id: "s-000001", text: "scratch on host A" },
          ]),
        ),
      ).toBe(true);
      expect(storage.count()).toBe(1);
      expect(storage.scratchCount()).toBe(1);
      expect(savedStorageLabel(true, "oversized")).toBe(m.s4_saved_locally());

      // Switch to host-b, reconcile empty session list, and write new host-b records.
      setActiveHostId("host-b");
      storage.keep([]);

      expect(storage.save(draft("bbbbbbbb", now, "draft on host B"))).toBe(
        true,
      );
      expect(
        storage.saveScratch(
          scratch("bbbbbbbb", now, [
            { id: "s-000002", text: "scratch on host B" },
          ]),
        ),
      ).toBe(true);
      expect(storage.load("aaaaaaaa")).toBeNull();
      expect(storage.load("bbbbbbbb")?.text).toBe("draft on host B");
      // Disabling device-wide persistence wipes drafts across hosts; verify status label.
      const prevA = memory.getItem("webmux.host.host-a.draft.aaaaaaaa");
      const prevAScratch = memory.getItem(
        "webmux.host.host-a.scratch.aaaaaaaa",
      );
      storage.setEnabled(false);
      expect(savedStorageLabel(true, "oversized")).toBe(
        m.s4_saved_memory_only(),
      );
      storage.setEnabled(true);
      if (prevA) memory.setItem("webmux.host.host-a.draft.aaaaaaaa", prevA);
      if (prevAScratch)
        memory.setItem("webmux.host.host-a.scratch.aaaaaaaa", prevAScratch);
      expect(storage.save(draft("bbbbbbbb", now, "draft on host B kept"))).toBe(
        true,
      );
      expect(
        storage.saveScratch(
          scratch("bbbbbbbb", now, [
            { id: "s-000003", text: "scratch on host B kept" },
          ]),
        ),
      ).toBe(true);

      // Switch back to host-a: host-a records survived host-b's empty reconcile.
      setActiveHostId("host-a");
      expect(savedStorageLabel(true, "oversized")).toBe(m.s4_saved_locally());
      expect(storage.load("aaaaaaaa")?.text).toBe("draft on host A");
      expect(storage.loadScratch("aaaaaaaa")?.entries[0]?.text).toBe(
        "scratch on host A",
      );
      expect(storage.load("bbbbbbbb")).toBeNull();

      // Switch back to host-b: host-b records reside in host-b's namespace.
      setActiveHostId("host-b");
      expect(storage.load("bbbbbbbb")?.text).toBe("draft on host B kept");
      expect(storage.loadScratch("bbbbbbbb")?.entries[0]?.text).toBe(
        "scratch on host B kept",
      );
    } finally {
      setActiveHostId(null);
      vi.unstubAllGlobals();
    }
  });

  test("summarizes and clears drafts across root, online, and removed host namespaces while honoring legacy per-host flag", () => {
    const memory = new MemoryStorage();
    // Legacy per-host disabled flag is honored on both remote host and global /settings when the device key is absent.
    memory.setItem("webmux.host.wsl.draftPersistence", "off");
    const wslLegacy = createDraftStorage(memory, () => 1000, { hostId: "wsl" });
    const primaryLegacy = createDraftStorage(memory, () => 1000, {
      hostId: null,
    });
    expect(wslLegacy.enabled).toBe(false);
    expect(primaryLegacy.enabled).toBe(false);
    // Turning the device switch on clears the legacy per-host flag.
    wslLegacy.setEnabled(true);
    expect(memory.getItem("webmux.host.wsl.draftPersistence")).toBeNull();
    expect(wslLegacy.enabled).toBe(true);

    const primary = createDraftStorage(memory, () => 1000, { hostId: null });
    const wsl = createDraftStorage(memory, () => 1000, { hostId: "wsl" });
    const removed = createDraftStorage(memory, () => 1000, {
      hostId: "removed-host",
    });

    primary.save(draft("aaaaaaaa", 1000, "primary draft"));
    wsl.save(draft("aaaaaaaa", 1000, "wsl draft"));
    removed.save(draft("bbbbbbbb", 1000, "orphaned draft"));
    primary.saveScratch(
      scratch("aaaaaaaa", 1000, [{ id: "s-000001", text: "p1" }]),
    );
    removed.saveScratch(
      scratch("cccccccc", 1000, [
        { id: "s-000002", text: "r1" },
        { id: "s-000003", text: "r2" },
      ]),
    );
    // Expired & corrupt entries across namespaces are pruned during summary.
    memory.setItem("webmux.host.old.draft.dddddddd", "{corrupt");
    memory.setItem("webmux.token", "keep-secret");
    memory.setItem("webmux.host.wsl.settingsCache", "{}");

    expect(summarizeAllDraftStorage(memory, () => 2000)).toEqual({
      drafts: 3,
      scratch: 3,
    });
    expect(memory.getItem("webmux.host.old.draft.dddddddd")).toBeNull();

    clearAllDraftStorage(memory);
    expect(summarizeAllDraftStorage(memory, () => 2000)).toEqual({
      drafts: 0,
      scratch: 0,
    });
    // Non-draft keys remain untouched.
    expect(memory.getItem("webmux.token")).toBe("keep-secret");
    expect(memory.getItem("webmux.host.wsl.settingsCache")).toBe("{}");
  });
});
