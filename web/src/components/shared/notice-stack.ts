import { getContext, setContext, type Snippet } from "svelte";
import { SvelteSet } from "svelte/reactivity";

const key = Symbol("floating notices");

export function provideNoticeStack() {
  return setContext(key, new SvelteSet<Snippet>());
}

export function noticeStack() {
  return getContext<SvelteSet<Snippet> | undefined>(key);
}
