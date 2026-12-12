<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";

  export interface DetectedPortEntry {
    readonly port: number;
    readonly session: string;
    readonly process: string;
    readonly title: string;
  }

  let {
    detection,
    detected,
    busy,
    rowErrors,
    onpick,
  }: {
    detection: boolean;
    detected: readonly DetectedPortEntry[];
    busy: ReadonlySet<string>;
    rowErrors: Readonly<Record<string, string>>;
    onpick: (entry: DetectedPortEntry) => void;
  } = $props();
</script>

<section class="space-y-2" aria-labelledby="forward-detected-title">
  <h3 id="forward-detected-title" class="text-sm font-medium">
    {m.s8_fwd_detected_heading()}
  </h3>
  {#if !detection}
    <p class="text-sm text-muted-foreground">
      {m.s8_fwd_no_detection()}
    </p>
  {:else if detected.length}
    <ul class="divide-y">
      {#each detected as entry (`${entry.session}:${entry.port}`)}
        {@const key = `detected:${entry.session}:${entry.port}`}
        {@const text = [entry.process, entry.title].filter(Boolean).join(" · ")}
        <li
          class="grid grid-cols-[3.5rem_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 py-2"
        >
          <span class="font-mono text-sm font-medium tabular-nums"
            >{entry.port}</span
          >
          <span
            class="min-w-0 truncate text-sm text-muted-foreground"
            title={text}>{text}</span
          >
          <Button
            variant="outline"
            size="sm-touch"
            aria-label={m.s8_fwd_port_aria({ port: String(entry.port) })}
            disabled={busy.has(key)}
            onclick={() => onpick(entry)}>{m.s8_fwd_action()}</Button
          >
          {#if rowErrors[key]}<p
              class="col-span-full text-xs text-destructive wrap-anywhere"
              role="alert"
            >
              {rowErrors[key]}
            </p>{/if}
        </li>
      {/each}
    </ul>
  {:else}
    <p class="text-sm text-muted-foreground">
      {m.s8_fwd_no_listening_ports()}
    </p>
  {/if}
</section>
