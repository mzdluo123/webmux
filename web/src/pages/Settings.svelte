<script lang="ts">
  import { publicPath } from "../platform/web-base";
  import { updateAddress } from "../platform/navigation";
  import { onMount, tick } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { Button } from "$lib/components/ui/button";
  import { InfoHint } from "$lib/components/ui/info-hint";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import AppearanceSettings from "../components/settings/AppearanceSettings.svelte";
  import DraftsSettings from "../components/settings/DraftsSettings.svelte";
  import InstallSettings from "../components/settings/InstallSettings.svelte";
  import NetworkSettings from "../components/settings/NetworkSettings.svelte";
  import PreviewSettings from "../components/settings/PreviewSettings.svelte";
  import RemoteAccessSettings from "../components/settings/RemoteAccessSettings.svelte";
  import SecuritySettings from "../components/settings/SecuritySettings.svelte";
  import SettingsNavigation from "../components/settings/SettingsNavigation.svelte";
  import SettingsPageHeader from "../components/settings/SettingsPageHeader.svelte";
  import ShortcutsSettings from "../components/settings/ShortcutsSettings.svelte";
  import PendingUpdateNotice from "../components/shared/PendingUpdateNotice.svelte";
  import { ConfigSchema, type PendingUpdate } from "../contracts/schemas";
  import {
    reloadUserPreferences,
    userPreferences,
  } from "../domains/settings/settings.svelte";
  import { getFeatureContributions } from "../features/context";
  import { hostCatalog, selectHostPath } from "../hooks/shared/hosts.svelte";
  import { navigate, primaryApi } from "../platform/api";
  import { setBrowserChrome } from "../platform/browser-chrome";

  type SettingsCategoryId =
    | "general"
    | "workspace"
    | "access"
    | "notifications"
    | "security";

  const HASH_TO_CATEGORY: Record<string, SettingsCategoryId> = {
    general: "general",
    appearance: "general",
    "code-reader": "general",
    preview: "general",
    drafts: "general",
    shortcuts: "general",
    workspace: "workspace",
    "launch-configs": "workspace",
    "agent-tools": "workspace",
    "quick-commands": "workspace",
    voice: "workspace",
    access: "access",
    "remote-access": "access",
    tailscale: "access",
    relay: "access",
    network: "access",
    p2p: "access",
    notifications: "notifications",
    push: "notifications",
    install: "notifications",
    security: "security",
  };

  const featureSections = $derived(getFeatureContributions().settings);
  const codeReaderSection = $derived(
    featureSections.find((section) => section.id === "code-reader"),
  );
  const workspaceSections = $derived(
    featureSections.filter((section) =>
      ["launch-configs", "quick-commands", "voice"].includes(section.id),
    ),
  );
  const accessProviders = $derived(
    featureSections.filter((section) =>
      ["access", "tailscale"].includes(section.id),
    ),
  );
  const notificationSections = $derived(
    featureSections.filter((section) => section.id === "push"),
  );

  const categories = $derived.by(() => {
    const items: { id: SettingsCategoryId; label: string }[] = [
      { id: "general", label: m.settings_cat_general() },
    ];
    if (workspaceSections.length > 0) {
      items.push({ id: "workspace", label: m.settings_cat_workspace() });
    }
    items.push(
      { id: "access", label: m.settings_cat_access() },
      { id: "notifications", label: m.settings_cat_notifications() },
      { id: "security", label: m.settings_cat_security() },
    );
    return items;
  });

  function resolveHash(rawHash: string): {
    category: SettingsCategoryId;
    anchorId: string;
  } {
    const clean = rawHash.replace(/^#/, "");
    const mapped = HASH_TO_CATEGORY[clean];
    const available = categories.some((item) => item.id === mapped);
    const category: SettingsCategoryId =
      mapped && available ? mapped : "general";
    const anchorId = clean === "agent-tools" ? "launch-configs" : clean;
    return { category, anchorId };
  }

  let activeCategory = $state<SettingsCategoryId>("general");
  let pendingUpdate = $state<PendingUpdate>();
  let currentSearch = $state(location.search);

  // Only validated session/host IDs are accepted as return targets.
  const searchParams = $derived(new URLSearchParams(currentSearch));
  const rawSession = $derived(searchParams.get("session"));
  const sessionId = $derived(
    rawSession && /^[a-z2-7]{8}$/.test(rawSession) ? rawSession : "",
  );
  const rawHost = $derived(searchParams.get("host"));
  const returnHost = $derived(
    rawHost &&
      /^[A-Za-z0-9_-]{1,64}$/.test(rawHost) &&
      rawHost !== "local" &&
      rawHost !== hostCatalog.localId
      ? rawHost
      : "",
  );

  function returnBack() {
    const target = sessionId ? `/s/${sessionId}` : "/";
    if (returnHost) {
      selectHostPath(returnHost, target);
      return;
    }
    navigate(target);
  }

  async function focusAnchor(anchorId: string) {
    if (!anchorId) return;
    await tick();
    const target = document.getElementById(anchorId);
    if (!target) return;
    target.tabIndex = -1;
    target.scrollIntoView({ block: "start" });
    target.focus({ preventScroll: true });
  }

  function applyLocationHash() {
    currentSearch = location.search;
    const { category, anchorId } = resolveHash(location.hash);
    activeCategory = category;
    if (anchorId) void focusAnchor(anchorId);
  }

  let userSelectedCategory = false;

  function selectCategory(id: string) {
    if (!categories.some((item) => item.id === id)) return;
    userSelectedCategory = true;
    activeCategory = id as SettingsCategoryId;
    const nextUrl = `${location.pathname}${location.search}#${id}`;
    updateAddress(nextUrl);
    window.scrollTo({ top: 0, behavior: "instant" });
  }

  const syncNotice = $derived.by(() => {
    if (userPreferences.error) {
      return {
        tone: "danger" as const,
        message: userPreferences.error,
        canReload: true,
      };
    }
    if (userPreferences.saving) {
      return {
        tone: "info" as const,
        message: m.s2_saving(),
        canReload: false,
      };
    }
    if (!userPreferences.ready) {
      return {
        tone: "warning" as const,
        message: m.s2_settings_unavailable(),
        canReload: true,
      };
    }
    if (!userPreferences.connected) {
      return {
        tone: "warning" as const,
        message: m.s2_settings_reconnecting(),
        canReload: true,
      };
    }
    return null;
  });

  async function loadPrimaryConfig() {
    try {
      const config = await primaryApi("/config", ConfigSchema, "GET");
      pendingUpdate = config.pendingUpdate;
    } catch {
      // Optional update banner stays hidden when /config is unavailable.
    }
  }

  $effect(() => {
    setBrowserChrome(m.s1_chrome_settings(), false);
  });

  $effect(() => {
    if (userSelectedCategory || categories.length === 0) return;
    const { category, anchorId } = resolveHash(location.hash);
    if (category !== activeCategory) {
      activeCategory = category;
      if (anchorId) void focusAnchor(anchorId);
    }
  });

  onMount(() => {
    applyLocationHash();
    void loadPrimaryConfig();
    window.addEventListener("hashchange", applyLocationHash);
    window.addEventListener("webmux:navigated", applyLocationHash);
    return () => {
      window.removeEventListener("hashchange", applyLocationHash);
      window.removeEventListener("webmux:navigated", applyLocationHash);
    };
  });
</script>

<div class="safe-area-page min-h-dvh">
  <SettingsPageHeader
    switcher
    href={publicPath("/")}
    label={sessionId ? m.s1_back_to_terminal() : m.s1_back_to_workspace()}
    onclick={sessionId || returnHost ? returnBack : undefined}
  />
  <div class="settings-layout mx-auto max-w-6xl px-4 sm:px-8">
    <SettingsNavigation
      sections={categories}
      active={activeCategory}
      onselect={selectCategory}
    />
    <main
      id="settings-content"
      class="settings-content min-w-0 space-y-6 py-6 sm:py-10"
    >
      <div class="space-y-2">
        <div class="flex flex-wrap items-center gap-1.5">
          <h1 class="text-2xl font-semibold tracking-tight sm:text-3xl">
            {m.s1_settings()}
          </h1>
          <InfoHint label={m.s1_settings()}
            >{m.s1_settings_sync_hint()}</InfoHint
          >
        </div>
        <p class="text-sm text-muted-foreground">
          {m.s1_settings_sync_summary()}
        </p>
      </div>

      {#if syncNotice}
        <InlineNotice tone={syncNotice.tone} size="compact">
          {syncNotice.message}
          {#snippet actions()}
            {#if syncNotice.canReload}
              <Button
                variant="outline"
                size="sm"
                onclick={() => void reloadUserPreferences()}
                >{m.s2_reload()}</Button
              >
            {/if}
          {/snippet}
        </InlineNotice>
      {/if}

      {#if pendingUpdate}<PendingUpdateNotice update={pendingUpdate} />{/if}

      {#if activeCategory === "general"}
        <AppearanceSettings />
        {#if codeReaderSection}
          <codeReaderSection.Component />
        {/if}
        <PreviewSettings />
        <DraftsSettings />
        <ShortcutsSettings />
      {:else if activeCategory === "workspace"}
        {#each workspaceSections as section (section.id)}
          <section.Component />
        {/each}
      {:else if activeCategory === "access"}
        <RemoteAccessSettings providers={accessProviders} />
        <NetworkSettings />
      {:else if activeCategory === "notifications"}
        {#each notificationSections as section (section.id)}
          <section.Component />
        {/each}
        <InstallSettings />
      {:else if activeCategory === "security"}
        <SecuritySettings />
      {/if}
    </main>
  </div>
</div>

<style>
  .settings-layout {
    display: grid;
    min-width: 0;
  }
  .settings-content > :global([id]) {
    scroll-margin-top: 6rem;
  }
  @media (min-width: 1024px) {
    .settings-layout {
      grid-template-columns: 12rem minmax(0, 1fr);
      gap: 2rem;
    }
    .settings-content > :global([id]) {
      scroll-margin-top: 1rem;
    }
  }
  @media (display-mode: standalone) {
    .settings-content > :global([id]) {
      scroll-margin-top: calc(9rem + env(safe-area-inset-top));
    }
  }
</style>
