<script lang="ts">
  import IconX from "~icons/tabler/x";
  import { Button } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    label,
    type Props,
  } from "../../../hooks/terminal/tern-document.svelte";
  import TernIcon from "../TernIcon.svelte";
  import TernText from "../TernText.svelte";
  import PickerActions from "./PickerActions.svelte";

  let {
    p,
    title,
    actions,
    disabled,
    act,
  }: {
    p: Props;
    title: string;
    actions: Props[];
    disabled: boolean;
    act: (id: unknown) => void;
  } = $props();
  const head = $derived(entries(p.headActions));
  const close = $derived(
    actions.find((item) => item.id === "close") ??
      head.find((item) => item.id === "close"),
  );
  const closeName = $derived(label(close?.label) || m.s1_close());
</script>

<div class="shrink-0 space-y-1 border-b px-3 py-2 @3xl:px-4">
  <div class="flex min-w-0 items-center gap-2">
    {#if p.icon}<TernIcon name={label(p.icon)} />{/if}
    <h2 class="min-w-0 flex-1 truncate text-base font-semibold" {title}>
      {title}
    </h2>
    {#if head.length || actions.some((item) => item.head)}
      <ScrollArea
        class="max-w-2/3"
        orientation="horizontal"
        viewportClasses="overscroll-contain [&>div]:flex [&>div]:items-center [&>div]:gap-2"
      >
        <PickerActions actions={head} {act} {disabled} />
        <PickerActions
          actions={actions.filter((item) => item.head)}
          {act}
          {disabled}
        />
      </ScrollArea>
    {/if}
    {#if !close?.hidden}
      <Button
        variant="ghost"
        size="icon-touch-sm"
        disabled={disabled || !!close?.disabled}
        aria-label={closeName}
        title={closeName}
        onclick={() => act("close")}><IconX aria-hidden="true" /></Button
      >
    {/if}
  </div>
  {#if p.subtitle || p.lead}
    <ScrollArea orientation="both" viewportClasses="max-h-20 [&>div]:min-w-0!">
      <div class="text-xs text-muted-foreground">
        <TernText value={p.subtitle} />
        <TernText value={p.lead} />
      </div>
    </ScrollArea>
  {/if}
</div>
