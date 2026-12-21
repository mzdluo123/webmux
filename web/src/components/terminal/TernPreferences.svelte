<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { ListButton } from "$lib/components/ui/list-button";
  import {
    NativeSelect,
    NativeSelectOption,
  } from "$lib/components/ui/native-select";
  import { Switch } from "$lib/components/ui/switch";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    fields,
    label,
    type Props,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import TernText from "./TernText.svelte";

  let { node, view }: { node: TernNode; view: TernView } = $props();
  const p = $derived(node.props);

  function change(row: Props, value: unknown) {
    view.send(node, { ev: "change", item: row.id, value });
    view.focusTerminal();
  }
</script>

{#each entries(p.sections) as section (section)}
  <section class="flex min-w-0 flex-col divide-y">
    <h3 class="pb-2 font-semibold"><TernText value={section.title} /></h3>
    {#each entries(section.rows) as row (row)}
      {@const control = fields(row.control)}
      {@const title = label(row.label ?? row.id)}
      {@const disabled =
        !view.writable || !!p.disabled || !!row.disabled || !!control.disabled}
      {#if !row.hidden && !control.hidden}
        <div
          class={[
            "flex min-w-0 flex-wrap items-center gap-2 py-3",
            p.focus === row.id && "border-l-2 border-l-primary pl-2",
          ]}
        >
          <div class="min-w-0 flex-1 basis-44">
            <ListButton
              variant="content"
              {disabled}
              onclick={() => {
                view.send(node, { ev: "select", item: row.id });
                view.focusTerminal();
              }}
              ><span class="font-medium hover:underline">{title}</span
              ></ListButton
            >
            {#if row.hint}<p class="text-xs text-muted-foreground">
                <TernText value={row.hint} />
              </p>{/if}
          </div>
          {#if control.k === "switch"}
            <Switch
              {disabled}
              checked={!!control.on}
              aria-label={title}
              onCheckedChange={(on) => change(row, on)}
            />
          {:else if control.k === "choice" || (control.k === "number" && control.labels)}
            <NativeSelect
              class="w-full max-w-56"
              {disabled}
              value={label(control.value)}
              aria-label={title}
              onchange={(event) =>
                change(
                  row,
                  control.k === "number"
                    ? Number(event.currentTarget.value)
                    : event.currentTarget.value,
                )}
            >
              {#if control.k === "number"}
                {@const options = fields(control.labels)}
                {#if !Object.hasOwn(options, label(control.value))}
                  <NativeSelectOption disabled value={label(control.value)}
                    >{label(control.value)}</NativeSelectOption
                  >
                {/if}
                {#each Object.entries(options) as [value, name] (value)}
                  <NativeSelectOption {value}>{label(name)}</NativeSelectOption>
                {/each}
              {:else}
                {#each entries(control.options) as option (option)}
                  <NativeSelectOption
                    disabled={!!option.disabled}
                    value={label(option.value)}
                    >{label(option.label ?? option.value)}</NativeSelectOption
                  >
                {/each}
              {/if}
            </NativeSelect>
          {:else if control.k === "number"}
            {@const value = Number(control.value)}
            {@const step = Number(control.step ?? 1)}
            {@const min = Number(control.min ?? -Infinity)}
            {@const max = Number(control.max ?? Infinity)}
            <Button
              variant="outline"
              size="sm"
              disabled={disabled || value <= min}
              onclick={() => change(row, Math.max(min, value - step))}>−</Button
            >
            <span class="font-mono tabular-nums">{value}</span>
            <Button
              variant="outline"
              size="sm"
              disabled={disabled || value >= max}
              onclick={() => change(row, Math.min(max, value + step))}>+</Button
            >
          {:else if control.k === "multi"}
            {@const values = Array.isArray(control.values)
              ? control.values.map(label)
              : []}
            <div class="flex w-full flex-wrap gap-1">
              {#each entries(control.options) as option (option)}
                {@const value = label(option.value)}
                {@const checked = values.includes(value)}
                <Button
                  variant="outline"
                  size="sm"
                  title={label(option.detail)}
                  disabled={disabled || !!option.disabled}
                  aria-pressed={checked}
                  onclick={() =>
                    change(
                      row,
                      checked
                        ? values.filter((item) => item !== value)
                        : [...values, value],
                    )}>{label(option.label ?? value)}</Button
                >
              {/each}
            </div>
          {:else if control.k === "action" || control.k === "text"}
            <Button
              variant="outline"
              size="sm"
              {disabled}
              onclick={() => {
                view.send(
                  node,
                  control.k === "action"
                    ? {
                        ev: "action",
                        act: control.act ?? "edit",
                        value: row.id,
                      }
                    : { ev: "activate", item: row.id },
                );
                view.focusTerminal();
              }}>{label(control.label ?? control.value) || m.s2_edit()}</Button
            >
          {:else}
            <TernText value={control.value ?? control.label} />
          {/if}
          {#if row.changed && control.k !== "keys" && control.k !== "action"}
            <Button
              size="sm"
              variant="ghost"
              {disabled}
              onclick={() => change(row, null)}>{m.s5_reset()}</Button
            >
          {/if}
        </div>
      {/if}
    {/each}
  </section>
{/each}
