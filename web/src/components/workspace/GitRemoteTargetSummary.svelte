<script lang="ts">
  import { KeyValueSummary } from "$lib/components/ui/key-value-summary";
  import { locale } from "$lib/locale";
  import { m } from "$lib/paraglide/messages.js";

  // Which branch of which repository an update reaches, and how old the local
  // record of it is.
  let {
    preview,
    change,
  }: {
    preview: {
      remote: string;
      pushUrl: string;
      target: string;
      lastFetchedAt: string | null;
    };
    change: { label: string; value: string };
  } = $props();
</script>

<KeyValueSummary
  rows={[
    { label: m.s6_remote_update_remote(), value: preview.remote },
    { label: m.s6_remote_update_url(), value: preview.pushUrl, mono: true },
    { label: m.s6_remote_update_branch(), value: preview.target, mono: true },
    { ...change, mono: true },
    {
      label: m.s8_label_last_fetched(),
      value: preview.lastFetchedAt
        ? new Date(preview.lastFetchedAt).toLocaleString(locale.current)
        : m.s6_remote_update_never_fetched(),
    },
  ]}
/>
