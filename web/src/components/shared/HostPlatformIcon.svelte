<script lang="ts">
  import IconBrandApple from "~icons/tabler/brand-apple";
  import IconBrandDebian from "~icons/tabler/brand-debian";
  import IconBrandRedhat from "~icons/tabler/brand-redhat";
  import IconBrandUbuntu from "~icons/tabler/brand-ubuntu";
  import IconBrandWindows from "~icons/tabler/brand-windows";
  import IconServer from "~icons/tabler/server";
  import IconAlpine from "~icons/os/alpine";
  import IconArch from "~icons/os/arch";
  import IconFedora from "~icons/os/fedora";
  import IconKali from "~icons/os/kali";
  import IconLinux from "~icons/os/linux";
  import IconNixOS from "~icons/os/nixos";
  import IconOpenSUSE from "~icons/os/opensuse";
  import {
    resolveHostIconKind,
    type HostIconKind,
  } from "../../hooks/shared/host-platform";

  const iconByKind = {
    windows: IconBrandWindows,
    darwin: IconBrandApple,
    debian: IconBrandDebian,
    ubuntu: IconBrandUbuntu,
    redhat: IconBrandRedhat,
    arch: IconArch,
    fedora: IconFedora,
    alpine: IconAlpine,
    opensuse: IconOpenSUSE,
    kali: IconKali,
    nixos: IconNixOS,
    linux: IconLinux,
    server: IconServer,
  } as const;

  const sizeClass = {
    xs: "size-3",
    sm: "size-3.5",
    md: "size-4",
  } as const;

  let {
    platform,
    distro,
    name,
    size = "sm",
    title,
    class: className = "",
  }: {
    platform?: string;
    distro?: string;
    name?: string;
    size?: keyof typeof sizeClass;
    title?: string;
    class?: string;
  } = $props();

  const kind = $derived<HostIconKind>(
    resolveHostIconKind({ platform, distro, name }),
  );
  const Glyph = $derived(iconByKind[kind]);
</script>

<span
  class={`inline-flex shrink-0 items-center justify-center ${className}`}
  {title}
  data-host-icon={kind}
  aria-hidden="true"
>
  <Glyph class={`${sizeClass[size]} shrink-0`} />
</span>
