<script lang="ts">
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { Label } from "$lib/components/ui/label";

  // One consequence the user has to accept before a history change runs.
  let {
    checked,
    label,
    disabled = false,
    testId,
    onChange,
  }: {
    checked: boolean;
    label: string;
    disabled?: boolean;
    testId?: string;
    onChange: (checked: boolean) => void;
  } = $props();
</script>

<div class="surface-panel p-3">
  <Label class="items-start">
    <Checkbox
      {checked}
      onCheckedChange={(next) => onChange(Boolean(next))}
      {disabled}
      class="mt-0.5"
      data-testid={testId}
    />
    <span class="text-sm leading-snug">{label}</span>
  </Label>
</div>
