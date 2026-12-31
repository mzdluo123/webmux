<script lang="ts" generics="Value extends string">
  import * as RadioGroup from "$lib/components/ui/radio-group";

  let {
    label,
    value,
    choices,
    disabled = false,
    onChange,
  }: {
    label: string;
    value: Value | undefined;
    choices: readonly { value: Value; title: string; description: string }[];
    disabled?: boolean;
    onChange: (next: Value) => void;
  } = $props();
</script>

<div class="surface-panel p-1">
  <RadioGroup.Root
    bind:value={
      () => value ?? "",
      (next) => {
        const chosen = choices.find((item) => item.value === next);
        if (chosen) onChange(chosen.value);
      }
    }
    aria-label={label}
    {disabled}
  >
    {#each choices as item (item.value)}
      <RadioGroup.Item
        value={item.value}
        aria-label={item.title}
        title={item.title}
        description={item.description}
      />
    {/each}
  </RadioGroup.Root>
</div>
