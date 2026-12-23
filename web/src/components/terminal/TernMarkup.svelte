<script module lang="ts">
  const tags = new Set(
    `div span p section header footer nav aside main article figure blockquote ul ol li dl dt dd h1 h2 h3 h4 pre code kbd strong b em i del mark hr table thead tbody tr th td label button form input`.split(
      " ",
    ),
  );
  const reserved = new Set(
    "data-id data-role data-tone data-mark data-href data-scope data-chat-part data-composer-part data-live aria-label aria-checked aria-owns".split(
      " ",
    ),
  );
</script>

<script lang="ts">
  import { untrack, type Snippet } from "svelte";
  import {
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import {
    control,
    firstControl,
    isChecked,
    labelId,
    syncControl,
    toggleControl,
  } from "../../domains/terminal/tern-form.svelte";
  import { gesture, type TernView } from "./tern-view";
  import { attribute } from "./tern-styles";
  import TernDoc from "./TernDoc.svelte";

  let {
    node,
    view,
    tree,
  }: { node: TernNode; view: TernView; tree: Snippet<[TernNode]> } = $props();
  const p = $derived(node.props);
  const raw = $derived(typeof p.tag === "string" ? p.tag : "div");
  const type = $derived(control(node));
  const tag = $derived(
    type
      ? "span"
      : raw === "form" || raw === "input" || !tags.has(raw)
        ? "div"
        : raw,
  );
  const checked = $derived(type && isChecked(node));
  const actions = $derived(fields(p.actions));
  const clickable = $derived(!!actions.click || !!actions.dblclick);
  const attrs = $derived.by(() => {
    const result: Record<string, string> = {};
    for (const [key, value] of Object.entries(fields(p.attrs))) {
      if (
        !/^(?:(?:data|aria)-[a-z0-9_-]+|role|colspan|rowspan)$/.test(key) ||
        reserved.has(key)
      )
        continue;
      if (
        type &&
        (key === "role" || key === "aria-labelledby" || key === "aria-disabled")
      )
        continue;
      if (
        typeof value === "string" ||
        typeof value === "number" ||
        typeof value === "boolean"
      )
        result[attribute(key)] = String(value);
    }
    return result;
  });
  const common = $derived({
    ...attrs,
    "data-tern-action": clickable ? "" : undefined,
    "data-tern-id": node.id,
    "data-tern-kind": "el",
    "data-tern-class":
      typeof p.class === "string"
        ? p.class
            .split(/\s+/)
            .filter((c) => c !== "sf" && !c.startsWith("sf-"))
            .join(" ")
        : undefined,
    "data-id": node.id,
    "data-role": typeof p.role === "string" ? p.role : undefined,
    "data-tern-role": typeof p.role === "string" ? p.role : undefined,
    "data-tone":
      typeof p.tone === "string" &&
      /^(?:neutral|accent|info|success|warning|error|pending|muted|user)$/.test(
        p.tone,
      )
        ? p.tone
        : undefined,
    "data-mark": typeof p.mark === "string" ? p.mark : undefined,
    "data-href": typeof p.href === "string" ? p.href : undefined,
    "aria-label": label(p.aria) || undefined,
    title: label(p.title) || undefined,
    ...(tag === "label" ? { id: labelId(node) } : {}),
    ...(tag === "button" ? { type: "button" as const } : {}),
    ...(type
      ? {
          role: type,
          "aria-checked": !!checked,
          "aria-disabled": !!p.disabled,
          "aria-labelledby": p.aria ? undefined : labelId(node),
          checked: checked ? "" : undefined,
          disabled: p.disabled ? "" : undefined,
        }
      : {}),
    onclick: click,
    ondblclick: doubleClick,
  });

  $effect(() => {
    if (node.kind !== "el") return;
    if (type && view.current) {
      const current = view.current;
      void p.checked;
      untrack(() => syncControl(node, current.nodes.values()));
    } else if ((!tags.has(raw) || raw === "input") && view.writable) {
      const msg = `unknown el tag ${raw}${raw === "input" && p.type ? ` type ${label(p.type)}` : ""}`;
      untrack(() => view.send(node, { ev: "error", msg }));
    }
  });

  function click(event: MouseEvent) {
    const current = view.current;
    if (!view.writable || !current) return;
    const target = type
      ? node
      : tag === "label"
        ? firstControl(node)
        : undefined;
    if (target) {
      event.stopPropagation();
      event.preventDefault();
      const item = current.nodes.get(target.id);
      if (item) {
        const change = toggleControl(item, current.nodes.values());
        if (change) view.send(item, change);
      }
    } else if (actions.click) {
      event.stopPropagation();
      if (event.detail < 2) gesture(view, node);
    }
  }
  function doubleClick(event: MouseEvent) {
    if (!actions.dblclick) return;
    event.stopPropagation();
    gesture(view, node, true);
  }
</script>

{#if node.kind === "doc"}
  <TernDoc {node} {view} />
{:else if tag === "hr"}
  <hr {...common} />
{:else}
  <svelte:element this={tag} {...common}
    >{#if raw !== "input"}{typeof p.text === "string"
        ? p.text
        : ""}{#each node.children as child (child)}{@render tree(
          child,
        )}{/each}{/if}</svelte:element
  >
{/if}

<style>
  :global(
    :where(
      [data-tern-kind="el"]:is(
        h1,
        h2,
        h3,
        h4,
        ul,
        ol,
        p,
        figure,
        blockquote,
        dd,
        dl,
        pre,
        hr
      )
    )
  ) {
    margin: revert;
  }
  :global(:where([data-tern-kind="el"]:is(ul, ol))) {
    padding-inline-start: revert;
    list-style: revert;
  }
  :global(:where([data-tern-kind="el"]:is(h1, h2, h3, h4))) {
    font-weight: revert;
    font-size: revert;
  }
  :global(:where([data-tern-kind="el"]:is(table, pre))) {
    max-width: 100%;
  }
  :global(:where(pre[data-tern-kind="el"])) {
    overflow: auto;
  }
  :global(
    :where(
      [data-tern-kind="el"][data-tern-action],
      label[data-tern-kind="el"],
      [data-tern-kind="el"][aria-checked]
    )
  ) {
    cursor: pointer;
  }
  :global(:where(label[data-tern-kind="el"])) {
    display: inline-flex;
    align-items: center;
    gap: 0.375rem;
  }
  :global(:where([data-tern-kind="el"][aria-checked])) {
    display: inline-grid;
    place-items: center;
    width: 0.9375rem;
    height: 0.9375rem;
    flex: none;
    box-shadow: inset 0 0 0 1px var(--input);
    background: var(--card);
    border-radius: var(--radius-sm);
  }
  :global(:where([data-tern-kind="el"][aria-checked]:hover)) {
    box-shadow: inset 0 0 0 1px var(--muted-foreground);
  }
  :global(:where([data-tern-kind="el"][aria-checked][checked])) {
    background: var(--primary);
    color: var(--primary-foreground);
    box-shadow: none;
  }
  :global(:where([data-tern-kind="el"][role="radio"][aria-checked])) {
    border-radius: 50%;
  }
  :global(:where([data-tern-kind="el"][role="radio"][checked])::after) {
    content: "";
    width: 0.375rem;
    height: 0.375rem;
    border-radius: 50%;
    background: currentColor;
  }
  :global(:where([data-tern-kind="el"][role="checkbox"][checked])::after) {
    content: "";
    width: 0.3125rem;
    height: 0.5625rem;
    transform: translateY(-1px) rotate(45deg);
    border: solid currentColor;
    border-width: 0 2px 2px 0;
  }
  :global(:where([data-tern-kind="el"][disabled])) {
    opacity: 0.45;
    cursor: default;
  }
  :global(:where(button[data-tern-kind="el"])) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.375rem;
    padding: 0.25rem 0.625rem;
    min-height: 1.75rem;
    background: var(--muted);
    box-shadow: inset 0 0 0 1px var(--border);
    font: 500 0.8125rem var(--font-sans);
    border-radius: var(--radius-md);
  }
  :global(:where(button[data-tern-kind="el"][data-tern-class~="primary"])) {
    background: var(--primary);
    color: var(--primary-foreground);
  }
  :global(:where(button[data-tern-kind="el"][data-tern-class~="danger"])) {
    color: var(--destructive);
  }
  :global(:where(button[data-tern-kind="el"][data-tern-class~="quiet"])) {
    background: transparent;
    box-shadow: none;
  }
  :global(:where(button[data-tern-kind="el"][data-tern-class~="sm"])) {
    min-height: 1.375rem;
    padding: 0.125rem 0.375rem;
    font-size: 0.75rem;
  }
  :global(:where(button[data-tern-kind="el"][data-tern-action]:hover)) {
    filter: brightness(0.92);
  }
  :global(:where(tr[data-tern-kind="el"][data-tern-action]:hover)) {
    background: var(--muted);
  }
  :global(:where(table[data-tern-kind="el"])) {
    border-collapse: collapse;
    font-variant-numeric: tabular-nums;
  }
  :global(:where(th[data-tern-kind="el"])) {
    padding: 0 0.4375rem;
    font: 500 0.75rem/1.5rem var(--font-sans);
    color: var(--muted-foreground);
    text-align: left;
    border-bottom: 1px solid var(--border);
  }
  :global(:where(td[data-tern-kind="el"])) {
    padding: 0.1875rem 0.4375rem;
  }
  :global(
    :where(tr[data-tern-kind="el"]:not(:last-child) td[data-tern-kind="el"])
  ) {
    border-bottom: 1px solid var(--border);
  }
</style>
