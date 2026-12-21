import { onDestroy } from "svelte";
import { SvelteMap } from "svelte/reactivity";
import { copyText } from "../../platform/clipboard";

type CopyState = boolean | null;
const defaultKey = Symbol("default");

export function useCopied({
  duration = 2000,
  expireFailure = false,
}: { duration?: number; expireFailure?: boolean } = {}) {
  let result = $state<CopyState>(null);
  const keyed = new SvelteMap<string | symbol, CopyState>();
  const timers = new SvelteMap<
    string | symbol,
    ReturnType<typeof setTimeout>
  >();
  const requests = new SvelteMap<string | symbol, number>();
  let nextRequest = 0;
  let destroyed = false;

  function clear(key: string | symbol) {
    clearTimeout(timers.get(key));
    timers.delete(key);
  }

  function expire(key: string | symbol) {
    if (key === defaultKey) result = null;
    else keyed.delete(key);
    timers.delete(key);
  }

  function schedule(key: string | symbol) {
    if (key === defaultKey ? result === null : !keyed.has(key)) return;
    const timer = setTimeout(() => expire(key), duration);
    timers.set(key, timer);
  }

  onDestroy(() => {
    destroyed = true;
    for (const timer of timers.values()) clearTimeout(timer);
    timers.clear();
  });

  return {
    get copied() {
      return result === true;
    },
    get failed() {
      return result === false;
    },
    copiedFor(key: string) {
      return keyed.get(key) === true;
    },
    failedFor(key: string) {
      return keyed.get(key) === false;
    },
    async copy(text: string, key?: string) {
      const stateKey = key ?? defaultKey;
      const request = ++nextRequest;
      requests.set(stateKey, request);
      clear(stateKey);
      if (stateKey === defaultKey) result = null;
      else keyed.delete(stateKey);

      const success = await copyText(text);
      if (destroyed || requests.get(stateKey) !== request) return success;
      requests.delete(stateKey);

      if (stateKey === defaultKey) result = success;
      else keyed.set(stateKey, success);
      if (success || expireFailure) schedule(stateKey);
      return success;
    },
  };
}
