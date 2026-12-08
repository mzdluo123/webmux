<script lang="ts">
  import { InfoHint } from "$lib/components/ui/info-hint";
  import { m } from "$lib/paraglide/messages.js";
</script>

<InfoHint
  ariaLabel={m.s1_token_help_trigger_aria()}
  dialogLabel={m.s1_token_help_dialog_aria()}
  openOnHover
>
  <div class="space-y-2">
    <p class="leading-relaxed">
      {m.s1_token_help_intro()}
    </p>
    <p class="leading-relaxed">
      {m.s1_token_help_p2_before_init()}<code>webmux config init</code>
      {m.s1_token_help_p2_after_init()}
      <code class="block max-w-full break-all"
        >~/.config/webmux/config.toml</code
      >
      {m.s1_token_help_p2_before_token()}<code>token</code
      >{m.s1_token_help_p2_after_token()}
    </p>
    <p class="leading-relaxed">
      {m.s1_token_help_p3_before_path()}<code>webmux config path</code
      >{m.s1_token_help_p3_after_path()}<code>--config</code
      >{m.s1_token_help_p3_or()}<code>--token</code
      >{m.s1_token_help_p3_after_flags()}
    </p>
  </div>
</InfoHint>
