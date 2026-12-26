<script lang="ts" module>
  import { z } from "zod";
  const MenuSchema = z.object({
    hold: z.array(
      z.object({
        id: z.string().min(1),
        label: z.string().min(1),
        icon: z.string().optional(),
        detail: z.string().optional(),
        disabled: z.boolean().optional(),
        hidden: z.boolean().optional(),
        danger: z.boolean().optional(),
      }),
    ),
  });
</script>

<script lang="ts">
  import IconDots from "~icons/tabler/dots";
  import { Button } from "$lib/components/ui/button";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import TernIcon from "./TernIcon.svelte";
  import type { TernView } from "./tern-view";

  let {
    actions,
    disabled,
    onaction,
    view,
  }: {
    view: TernView;
    actions: unknown;
    disabled: boolean;
    onaction: (act: string) => void;
  } = $props();
  let trigger = $state<HTMLButtonElement | null>(null);
  let popup = $state<HTMLDivElement | null>(null);
  const menu = $derived(
    MenuSchema.safeParse(actions).data?.hold.filter((entry) => !entry.hidden),
  );
</script>

{#if menu?.length}
  <DropdownMenu.Root>
    <DropdownMenu.Trigger {disabled}>
      {#snippet child({ props })}
        <Button
          {...props}
          bind:ref={trigger}
          {disabled}
          variant="ghost"
          size="icon-touch-sm"
          aria-label={m.s4_more_actions()}
          title={m.s4_more_actions()}
        >
          <IconDots aria-hidden="true" />
        </Button>
      {/snippet}
    </DropdownMenu.Trigger>
    <DropdownMenu.Content
      align="end"
      class="w-64 max-w-[calc(100vw-1rem)]"
      bind:ref={popup}
      onCloseAutoFocus={(event) => view.restoreFocus(event, trigger, popup)}
    >
      {#each menu as item, index (index)}
        <DropdownMenu.Item
          class="min-h-11 sm:min-h-9"
          disabled={disabled || item.disabled}
          variant={item.danger ? "destructive" : "default"}
          onSelect={() => onaction(item.id)}
        >
          {#if item.icon}<TernIcon name={item.icon} />{/if}
          <span class="min-w-0 wrap-anywhere">{item.label}</span>
          {#if item.detail}<span
              class="ml-auto max-w-2/5 shrink-0 truncate text-xs text-muted-foreground"
              >{item.detail}</span
            >{/if}
        </DropdownMenu.Item>
      {/each}
    </DropdownMenu.Content>
  </DropdownMenu.Root>
{/if}
