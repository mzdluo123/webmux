<script lang="ts">
  import { untrack } from "svelte";
  import { SvelteMap, SvelteSet } from "svelte/reactivity";
  import { surfaceSheet } from "./tern-styles";
  import type { TernView } from "./tern-view";

  let {
    sheets,
    view,
  }: { sheets: ReadonlyMap<string, string>; view: TernView } = $props();
  const scope = $props.id();
  let marker = $state<HTMLSpanElement>();
  const cache = new SvelteMap<
    string,
    { css: string; sheet: CSSStyleSheet; msg: string; reported: boolean }
  >();
  let serial = 0;

  $effect(() => {
    const root = marker?.parentElement;
    if (!root) return;
    root.dataset.ternStyles = scope;
    return () => {
      delete root.dataset.ternStyles;
    };
  });

  $effect(() => {
    for (const name of cache.keys()) if (!sheets.has(name)) cache.delete(name);
    if (!sheets.size) return;
    const installed = new SvelteSet<CSSStyleSheet>();
    for (const [name, css] of sheets) {
      let entry = cache.get(name);
      if (!entry || entry.css !== css) {
        entry = { css, ...surfaceSheet(css, scope, ++serial), reported: false };
        cache.set(name, entry);
      }
      installed.add(entry.sheet);
      if (entry.msg && !entry.reported && view.writable) {
        const main = view.current?.nodes.get("main");
        const msg = entry.msg;
        if (main)
          entry.reported = untrack(() =>
            view.send(main, { ev: "error", sheet: name, msg }),
          );
      }
    }
    document.adoptedStyleSheets.push(...installed);
    return () => {
      document.adoptedStyleSheets = document.adoptedStyleSheets.filter(
        (sheet) => !installed.has(sheet),
      );
    };
  });
</script>

<span hidden bind:this={marker}></span>

<style>
  :global([data-tern-styles]) {
    contain: paint;
    --tsp-sf-c-accent: var(--primary);
    --tsp-sf-c-success: var(--success);
    --tsp-sf-c-info: var(--info);
    --tsp-sf-c-error: var(--destructive);
    --tsp-sf-c-warning: var(--warning);
    --tsp-sf-c-muted: var(--muted-foreground);
    --tsp-sf-c-dim: var(--muted-foreground);
    --tsp-sf-c-code: var(--foreground);
    --tsp-sf-c-path: var(--foreground);
    --tsp-sf-c-key: var(--foreground);
    --tsp-sf-c-link: var(--primary);
    --tsp-sf-c-num: var(--info);
    --tsp-sf-c-ins: var(--success);
    --tsp-sf-c-del: var(--destructive);
    --tsp-sf-fs: 1em;
    --tsp-sf-lh: 1lh;
    --tsp-t1: var(--foreground);
    --tsp-t2: var(--foreground);
    --tsp-t3: var(--muted-foreground);
    --tsp-t4: var(--muted-foreground);
    --tsp-l1: var(--muted);
    --tsp-l2: var(--border);
    --tsp-l3: var(--border);
    --tsp-l4: var(--input);
    --tsp-bg: var(--background);
    --tsp-card: var(--card);
    --tsp-chip-bg: var(--muted);
    --tsp-accent: var(--primary);
    --tsp-accent-fill: var(--primary);
    --tsp-ok: var(--success);
    --tsp-warn: var(--warning);
    --tsp-err: var(--destructive);
    --tsp-tc: var(--foreground);
  }
  :global([data-tern-styles] [data-tone="accent"]),
  :global([data-tern-styles] [data-tone="user"]) {
    --tsp-tc: var(--primary);
  }
  :global([data-tern-styles] [data-tone="muted"]) {
    --tsp-tc: var(--muted-foreground);
  }
  :global([data-tern-styles] [data-tone="info"]) {
    --tsp-tc: var(--info);
  }
  :global([data-tern-styles] [data-tone="success"]) {
    --tsp-tc: var(--success);
  }
  :global([data-tern-styles] [data-tone="warning"]),
  :global([data-tern-styles] [data-tone="pending"]) {
    --tsp-tc: var(--warning);
  }
  :global([data-tern-styles] [data-tone="error"]) {
    --tsp-tc: var(--destructive);
  }
</style>
