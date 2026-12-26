<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import IconLoader from "~icons/tabler/loader-2";
  import {
    fields,
    label,
    type Props,
  } from "../../hooks/terminal/tern-document.svelte";
  import { keycaps } from "../../domains/terminal/tern-keys";
  import TernIcon from "./TernIcon.svelte";
  import TernText from "./TernText.svelte";

  let {
    props,
    group,
    disabled,
    onclick,
    ondblclick,
  }: {
    props: Props;
    group?: Props;
    disabled: boolean;
    onclick: (event: MouseEvent) => void;
    ondblclick?: (event: MouseEvent) => void;
  } = $props();
  const text = $derived(props.text ?? props.label);
  const action = $derived(fields(props.actions).click ?? props.act);
  const icon = $derived(
    action === "next-hunk" ? "chev-down" : label(props.icon),
  );
  const iconOnly = $derived(!!icon && !label(text));
  const name = $derived(
    label(props.aria ?? text) || label(props.title ?? action) || icon,
  );
  const keys = $derived(
    Array.isArray(props.keys)
      ? keycaps(props.keys).join(" ")
      : label(props.keys),
  );
  const title = $derived(
    typeof props.disabled === "string"
      ? props.disabled
      : label(props.title) || (keys ? `${name} (${keys})` : name),
  );
  const small = $derived((group ?? props).size === "sm");
  const variant = $derived(
    props.variant === "primary"
      ? "default"
      : props.variant === "danger"
        ? "destructive-outline"
        : props.variant === "quiet" || group || iconOnly
          ? "ghost"
          : "outline",
  );
</script>

<Button
  {variant}
  size={iconOnly
    ? small
      ? "icon-xs"
      : group
        ? "icon-sm"
        : "icon-touch-sm"
    : small
      ? "xs"
      : group
        ? "sm"
        : "default"}
  disabled={disabled || !!props.disabled || !!props.busy}
  aria-label={name}
  aria-pressed={typeof props.on === "boolean"
    ? props.on
    : props.role === "omp.app.ibtn.on"
      ? true
      : undefined}
  aria-busy={!!props.busy || undefined}
  {title}
  data-act={label(action) || "click"}
  data-size={small ? "sm" : "md"}
  data-variant={label(props.variant) || "default"}
  tabindex={group ? -1 : undefined}
  onmousedown={group ? (event) => event.preventDefault() : undefined}
  {onclick}
  {ondblclick}
>
  {#if props.busy}<IconLoader
      class="motion-safe:animate-spin"
      aria-hidden="true"
    />{:else if icon}<TernIcon name={icon} />{/if}
  {#if !iconOnly}<TernText value={text} />{/if}
  {#if keys && !iconOnly}<kbd class="text-xs opacity-75" aria-hidden="true"
      >{keys}</kbd
    >{/if}
</Button>
