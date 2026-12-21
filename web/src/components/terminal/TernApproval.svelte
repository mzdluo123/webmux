<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import {
    NativeSelect,
    NativeSelectOption,
  } from "$lib/components/ui/native-select";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import TernText from "./TernText.svelte";
  import type { TernView } from "./tern-view";
  let { node, view }: { node: TernNode; view: TernView } = $props();
  const p = $derived(node.props);
  const ask = $derived(fields(p.ask));
  const disabled = $derived(!view.writable || !!p.disabled);
  const scopes = $derived(
    Array.isArray(ask.scopes)
      ? entries(ask.scopes)
      : [
          { id: "once", label: m.s3_tern_once() },
          { id: "session", label: m.s3_tern_session() },
          { id: "always", label: m.s3_tern_always() },
        ],
  );
  let scope = $derived(
    label(ask.scope) || (p.confirm === "scopes" ? label(scopes[0]?.id) : ""),
  );

  function decide(act: string) {
    view.send(node, { ev: "action", act, ...(scope ? { value: scope } : {}) });
    view.focusTerminal();
  }
</script>

<div class="flex flex-col gap-2 border-t pt-2">
  {#if ask.text}<span class="font-medium text-warning"
      ><TernText value={ask.text} /></span
    >{/if}
  {#if p.confirm === "scopes"}
    <NativeSelect
      {disabled}
      aria-label={label(ask.text) || m.s3_tern_allow()}
      bind:value={scope}
    >
      {#each scopes as option (option)}
        <NativeSelectOption value={label(option.id)}
          >{label(option.label ?? option.id)}</NativeSelectOption
        >
      {/each}
    </NativeSelect>
  {/if}
  <div class="flex flex-wrap justify-end gap-2">
    <Button {disabled} variant="outline" onclick={() => decide("deny")}
      >{label(ask.deny) || m.s3_tern_deny()}</Button
    >
    {#if ask.always !== false && (!p.confirm || p.confirm === "card")}
      <Button {disabled} variant="outline" onclick={() => decide("always")}
        >{label(ask.always) || m.s3_tern_always()}</Button
      >
    {/if}
    <Button {disabled} onclick={() => decide("allow")}
      >{label(ask.allow) || m.s3_tern_allow()}</Button
    >
  </div>
</div>
