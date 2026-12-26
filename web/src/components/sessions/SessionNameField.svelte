<script lang="ts">
  import IconPencil from "~icons/tabler/pencil";
  import * as InputGroup from "$lib/components/ui/input-group";
  import { m } from "$lib/paraglide/messages.js";

  let { name = $bindable(), disabled }: { name: string; disabled: boolean } =
    $props();
</script>

<div class="min-w-0 sm:w-72">
  <InputGroup.Root variant="title">
    <InputGroup.Addon><IconPencil aria-hidden="true" /></InputGroup.Addon>
    <InputGroup.Input
      id="session-name"
      form="new-session"
      aria-label={m.s3_session_name_label()}
      placeholder={m.s3_session_name_optional()}
      title={m.s3_session_name_placeholder()}
      bind:value={name}
      {disabled}
      autocomplete="off"
    />
  </InputGroup.Root>
</div>
