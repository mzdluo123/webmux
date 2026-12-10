const DB_NAME = "webmux";
const DB_VERSION = 1;
const STORE_NAME = "attention-sound";
const CUSTOM_KEY = "custom";

export interface StoredCustomSound {
  readonly blob: Blob;
  readonly name: string;
  readonly type: string;
  readonly size: number;
  readonly savedAt: number;
}

function getIndexedDB(): IDBFactory | null {
  try {
    return typeof indexedDB !== "undefined" ? indexedDB : null;
  } catch {
    return null;
  }
}

function openSoundDB(): Promise<IDBDatabase> {
  const factory = getIndexedDB();
  if (!factory) {
    return Promise.reject(
      new Error("IndexedDB is unavailable in this browser context"),
    );
  }
  return new Promise((resolve, reject) => {
    let settled = false;
    let request: IDBOpenDBRequest;
    try {
      request = factory.open(DB_NAME, DB_VERSION);
    } catch (error) {
      reject(error instanceof Error ? error : new Error(String(error)));
      return;
    }
    request.onupgradeneeded = () => {
      const db = request.result;
      if (!db.objectStoreNames.contains(STORE_NAME)) {
        db.createObjectStore(STORE_NAME);
      }
    };
    request.onsuccess = () => {
      const db = request.result;
      if (settled) {
        // If `onblocked` already rejected this promise, close the late handle.
        db.close();
        return;
      }
      settled = true;
      db.onversionchange = () => db.close();
      resolve(db);
    };
    request.onerror = () => {
      if (settled) return;
      settled = true;
      reject(
        request.error ?? new Error("Failed to open attention-sound database"),
      );
    };
    request.onblocked = () => {
      if (settled) return;
      settled = true;
      reject(new Error("Opening attention-sound database was blocked"));
    };
  });
}

function isStoredCustomSound(value: unknown): value is StoredCustomSound {
  if (!value || typeof value !== "object") return false;
  const candidate = value as Record<string, unknown>;
  return (
    candidate.blob instanceof Blob &&
    candidate.blob.size > 0 &&
    typeof candidate.name === "string" &&
    candidate.name.length > 0 &&
    typeof candidate.type === "string" &&
    typeof candidate.size === "number" &&
    Number.isFinite(candidate.size) &&
    candidate.size > 0 &&
    typeof candidate.savedAt === "number" &&
    Number.isFinite(candidate.savedAt) &&
    candidate.savedAt > 0
  );
}

/** Loads the locally saved custom attention sound, or null when missing/unavailable. */
export async function loadCustomAttentionSound(): Promise<StoredCustomSound | null> {
  let db: IDBDatabase;
  try {
    db = await openSoundDB();
  } catch {
    return null;
  }
  try {
    if (!db.objectStoreNames.contains(STORE_NAME)) return null;
    return await new Promise<StoredCustomSound | null>((resolve) => {
      const tx = db.transaction(STORE_NAME, "readonly");
      const store = tx.objectStore(STORE_NAME);
      const req = store.get(CUSTOM_KEY);
      req.onsuccess = () =>
        resolve(isStoredCustomSound(req.result) ? req.result : null);
      req.onerror = () => resolve(null);
      tx.onerror = () => resolve(null);
      tx.onabort = () => resolve(null);
    });
  } catch {
    return null;
  } finally {
    db.close();
  }
}

/** Persists a custom attention sound Blob in browser-local IndexedDB. */
export async function saveCustomAttentionSound(
  record: StoredCustomSound,
): Promise<void> {
  const db = await openSoundDB();
  try {
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction(STORE_NAME, "readwrite");
      const store = tx.objectStore(STORE_NAME);
      const req = store.put(record, CUSTOM_KEY);
      req.onerror = () =>
        reject(
          req.error ?? new Error("Failed to write custom attention sound"),
        );
      tx.oncomplete = () => resolve();
      tx.onerror = () =>
        reject(
          tx.error ?? new Error("Failed to commit custom attention sound"),
        );
      tx.onabort = () =>
        reject(
          tx.error ?? new Error("Custom attention sound transaction aborted"),
        );
    });
  } finally {
    db.close();
  }
}

/** Deletes the locally saved custom attention sound when present. */
export async function deleteCustomAttentionSound(): Promise<void> {
  const db = await openSoundDB();
  try {
    if (!db.objectStoreNames.contains(STORE_NAME)) return;
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction(STORE_NAME, "readwrite");
      const store = tx.objectStore(STORE_NAME);
      const req = store.delete(CUSTOM_KEY);
      req.onerror = () =>
        reject(
          req.error ?? new Error("Failed to delete custom attention sound"),
        );
      tx.oncomplete = () => resolve();
      tx.onerror = () =>
        reject(
          tx.error ??
            new Error("Failed to commit custom attention sound delete"),
        );
      tx.onabort = () =>
        reject(
          tx.error ??
            new Error("Custom attention sound delete transaction aborted"),
        );
    });
  } finally {
    db.close();
  }
}
