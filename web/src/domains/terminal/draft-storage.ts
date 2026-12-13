import {
  StoredDraftSchema,
  StoredScratchSchema,
  type StoredDraft,
  type StoredScratch,
} from "../../contracts/schemas";
import {
  activeHostId,
  hostNamespacePrefix,
  resolveStorageKey,
} from "../../platform/storage";

export const draftRetention = 7 * 24 * 60 * 60 * 1000;
// Large drafts stay in memory only rather than exhausting the origin quota.
export const draftStorageLimit = 200_000;
export const scratchEntriesLimit = 20;
export const scratchEntryLimit = 20_000;
export const scratchStorageLimit = 100_000;

const DEVICE_PERSISTENCE_KEY = resolveStorageKey("draftPersistence", null);
const ANY_DRAFT_KEY =
  /^webmux\.(?:host\.[A-Za-z0-9_-]{1,64}\.)?draft\.([^.]+)$/;
const ANY_SCRATCH_KEY =
  /^webmux\.(?:host\.[A-Za-z0-9_-]{1,64}\.)?scratch\.([^.]+)$/;
const LEGACY_HOST_PERSISTENCE_KEY =
  /^webmux\.host\.[A-Za-z0-9_-]{1,64}\.draftPersistence$/;

export interface DraftStorage {
  readonly enabled: boolean;
  setEnabled(enabled: boolean): void;
  load(sessionId: string): StoredDraft | null;
  // False when the draft could not be kept on this device.
  save(draft: StoredDraft): boolean;
  loadScratch(sessionId: string): StoredScratch | null;
  // False when the scratch list could not be kept on this device.
  saveScratch(scratch: StoredScratch): boolean;
  remove(sessionId: string): void;
  // Drops drafts of sessions the server no longer has.
  keep(sessionIds: Iterable<string>): void;
  clear(): void;
  count(): number;
  scratchCount(): number;
}

export interface DraftStorageOptions {
  hostId?: string | null;
}

export interface DraftStorageSummary {
  drafts: number;
  scratch: number;
}

function attemptStorage<T>(
  storage: Storage | null,
  fallback: T,
  action: (area: Storage) => T,
): T {
  if (!storage) return fallback;
  try {
    return action(storage);
  } catch {
    return fallback;
  }
}

function allKeys(storage: Storage | null): string[] {
  return attemptStorage<string[]>(storage, [], (area) =>
    Array.from({ length: area.length }, (_, index) => area.key(index)).filter(
      (key): key is string => Boolean(key),
    ),
  );
}

function parseStoredDraft(
  storage: Storage,
  key: string,
  expectedSessionId: string,
  now: () => number,
): StoredDraft | null {
  try {
    const parsed = StoredDraftSchema.safeParse(
      JSON.parse(storage.getItem(key) ?? "null"),
    );
    return parsed.success &&
      parsed.data.sessionId === expectedSessionId &&
      now() - parsed.data.savedAt < draftRetention
      ? parsed.data
      : null;
  } catch {
    return null;
  }
}

function parseStoredScratch(
  storage: Storage,
  key: string,
  expectedSessionId: string,
  now: () => number,
): StoredScratch | null {
  try {
    const parsed = StoredScratchSchema.safeParse(
      JSON.parse(storage.getItem(key) ?? "null"),
    );
    if (!parsed.success || parsed.data.sessionId !== expectedSessionId)
      return null;
    if (now() - parsed.data.savedAt >= draftRetention) return null;
    const total = parsed.data.entries.reduce(
      (sum, entry) => sum + entry.text.length,
      0,
    );
    return parsed.data.entries.length <= scratchEntriesLimit &&
      total <= scratchStorageLimit &&
      parsed.data.entries.every(
        (entry) => entry.text.length <= scratchEntryLimit,
      )
      ? parsed.data
      : null;
  } catch {
    return null;
  }
}

/** Removes all draft and scratch keys across every host namespace (including removed hosts). */
export function clearAllDraftStorage(storage: Storage | null): void {
  attemptStorage(storage, undefined, (area) => {
    for (const key of allKeys(area)) {
      if (ANY_DRAFT_KEY.test(key) || ANY_SCRATCH_KEY.test(key)) {
        area.removeItem(key);
      }
    }
  });
}

/** Summarizes valid drafts and scratch entries across every host namespace, pruning expired/corrupt records. */
export function summarizeAllDraftStorage(
  storage: Storage | null,
  now: () => number = Date.now,
): DraftStorageSummary {
  return attemptStorage<DraftStorageSummary>(
    storage,
    { drafts: 0, scratch: 0 },
    (area) => {
      let drafts = 0;
      let scratch = 0;
      for (const key of allKeys(area)) {
        const draftMatch = ANY_DRAFT_KEY.exec(key);
        if (draftMatch?.[1]) {
          if (parseStoredDraft(area, key, draftMatch[1], now)) drafts++;
          else area.removeItem(key);
          continue;
        }
        const scratchMatch = ANY_SCRATCH_KEY.exec(key);
        if (scratchMatch?.[1]) {
          const parsed = parseStoredScratch(area, key, scratchMatch[1], now);
          if (parsed) scratch += parsed.entries.length;
          else area.removeItem(key);
        }
      }
      return { drafts, scratch };
    },
  );
}

function readPersistenceEnabled(
  storage: Storage | null,
  legacyKey: string | null,
): boolean {
  return attemptStorage(storage, false, (area) => {
    const deviceValue = area.getItem(DEVICE_PERSISTENCE_KEY);
    if (deviceValue !== null) return deviceValue !== "off";
    if (legacyKey) return area.getItem(legacyKey) !== "off";
    for (const key of allKeys(area)) {
      if (
        LEGACY_HOST_PERSISTENCE_KEY.test(key) &&
        area.getItem(key) === "off"
      ) {
        return false;
      }
    }
    return true;
  });
}

/** Sets device-wide draft persistence, clears legacy per-host flags, and purges all drafts when turned off. */
function setDeviceDraftPersistence(
  storage: Storage | null,
  enabled: boolean,
): void {
  attemptStorage(storage, undefined, (area) => {
    if (enabled) area.removeItem(DEVICE_PERSISTENCE_KEY);
    else area.setItem(DEVICE_PERSISTENCE_KEY, "off");
    for (const key of allKeys(area)) {
      if (LEGACY_HOST_PERSISTENCE_KEY.test(key)) area.removeItem(key);
    }
  });
  if (!enabled) clearAllDraftStorage(storage);
}

// Drafts live in this browser only, keyed by session and bound to the run
// (generation) they were written for. Every access tolerates unavailable or
// corrupt storage: persistence is a convenience, never a requirement.
export function createDraftStorage(
  storage: Storage | null,
  now: () => number = Date.now,
  options: DraftStorageOptions = {},
): DraftStorage {
  const scope = options.hostId === undefined ? activeHostId() : options.hostId;
  const namespace = hostNamespacePrefix(scope);
  const draftPrefix = namespace + "draft.";
  const scratchPrefix = namespace + "scratch.";
  const legacySettingKey =
    scope !== null ? namespace + "draftPersistence" : null;
  const attempt = <T>(fallback: T, action: (storage: Storage) => T): T =>
    attemptStorage(storage, fallback, action);
  const keys = (prefix: string) =>
    allKeys(storage).filter((key) => key.startsWith(prefix));
  const read = (key: string) =>
    attempt<StoredDraft | null>(null, (area) =>
      key.startsWith(draftPrefix)
        ? parseStoredDraft(area, key, key.slice(draftPrefix.length), now)
        : null,
    );
  const readScratch = (key: string) =>
    attempt<StoredScratch | null>(null, (area) =>
      key.startsWith(scratchPrefix)
        ? parseStoredScratch(area, key, key.slice(scratchPrefix.length), now)
        : null,
    );
  const drop = (key: string) =>
    attempt(undefined, (area) => area.removeItem(key));
  const result: DraftStorage = {
    get enabled() {
      return readPersistenceEnabled(storage, legacySettingKey);
    },
    setEnabled(enabled) {
      setDeviceDraftPersistence(storage, enabled);
    },
    load(sessionId) {
      return result.enabled ? read(draftPrefix + sessionId) : null;
    },
    save(draft) {
      const key = draftPrefix + draft.sessionId;
      if (!result.enabled) return false;
      if (!draft.text && !draft.submission && !draft.attachments?.length) {
        drop(key);
        return true;
      }
      if (draft.text.length > draftStorageLimit) {
        drop(key);
        return false;
      }
      return attempt(false, (area) => {
        area.setItem(key, JSON.stringify(draft));
        return true;
      });
    },
    loadScratch(sessionId) {
      return result.enabled ? readScratch(scratchPrefix + sessionId) : null;
    },
    saveScratch(scratch) {
      const key = scratchPrefix + scratch.sessionId;
      if (!result.enabled) return false;
      if (!scratch.entries.length) {
        drop(key);
        return true;
      }
      const total = scratch.entries.reduce(
        (sum, entry) => sum + entry.text.length,
        0,
      );
      // A rejected write keeps the previous record so one oversized note does
      // not erase notes that were already saved.
      if (
        scratch.entries.length > scratchEntriesLimit ||
        total > scratchStorageLimit ||
        scratch.entries.some((entry) => entry.text.length > scratchEntryLimit)
      )
        return false;
      return attempt(false, (area) => {
        area.setItem(key, JSON.stringify(scratch));
        return true;
      });
    },
    remove(sessionId) {
      drop(draftPrefix + sessionId);
      drop(scratchPrefix + sessionId);
    },
    keep(sessionIds) {
      const present = new Set(sessionIds);
      for (const key of [...keys(draftPrefix), ...keys(scratchPrefix)]) {
        const id = key.startsWith(draftPrefix)
          ? key.slice(draftPrefix.length)
          : key.slice(scratchPrefix.length);
        if (!present.has(id)) drop(key);
      }
    },
    clear() {
      for (const key of [...keys(draftPrefix), ...keys(scratchPrefix)])
        drop(key);
    },
    count() {
      return keys(draftPrefix).filter((key) => read(key)).length;
    },
    scratchCount() {
      return keys(scratchPrefix).reduce(
        (total, key) => total + (readScratch(key)?.entries.length ?? 0),
        0,
      );
    },
  };
  // Expired or corrupt entries are pruned whenever storage is opened.
  for (const key of keys(draftPrefix)) if (!read(key)) drop(key);
  for (const key of keys(scratchPrefix)) if (!readScratch(key)) drop(key);
  return result;
}

function browserLocalStorage(): Storage | null {
  try {
    return localStorage;
  } catch {
    return null;
  }
}

const sharedByHost = new Map<
  string,
  { area: Storage | null; instance: DraftStorage }
>();
export function browserDraftStorage(): DraftStorage {
  const hostId = activeHostId();
  const cacheKey = hostId ?? "";
  const area = browserLocalStorage();
  const cached = sharedByHost.get(cacheKey);
  if (cached && cached.area === area) return cached.instance;
  const instance = createDraftStorage(area, Date.now, { hostId });
  sharedByHost.set(cacheKey, { area, instance });
  return instance;
}

/** Summarizes drafts and scratch entries across every host namespace in browser localStorage. */
export function browserDraftSummary(): DraftStorageSummary {
  return summarizeAllDraftStorage(browserLocalStorage());
}

/** Clears drafts and scratch entries across every host namespace in browser localStorage. */
export function clearAllBrowserDrafts(): void {
  clearAllDraftStorage(browserLocalStorage());
}

const dynamicBrowserStorage: DraftStorage = {
  get enabled() {
    return browserDraftStorage().enabled;
  },
  setEnabled(enabled) {
    browserDraftStorage().setEnabled(enabled);
  },
  load(sessionId) {
    return browserDraftStorage().load(sessionId);
  },
  save(draft) {
    return browserDraftStorage().save(draft);
  },
  loadScratch(sessionId) {
    return browserDraftStorage().loadScratch(sessionId);
  },
  saveScratch(scratch) {
    return browserDraftStorage().saveScratch(scratch);
  },
  remove(sessionId) {
    browserDraftStorage().remove(sessionId);
  },
  keep(sessionIds) {
    browserDraftStorage().keep(sessionIds);
  },
  clear() {
    browserDraftStorage().clear();
  },
  count() {
    return browserDraftStorage().count();
  },
  scratchCount() {
    return browserDraftStorage().scratchCount();
  },
};

// Delegates every call to the current activeHostId() storage namespace.
export function activeBrowserDraftStorage(): DraftStorage {
  return dynamicBrowserStorage;
}
