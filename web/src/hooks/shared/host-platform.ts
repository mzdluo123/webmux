export type HostIconKind =
  | "windows"
  | "darwin"
  | "debian"
  | "ubuntu"
  | "redhat"
  | "arch"
  | "fedora"
  | "alpine"
  | "opensuse"
  | "kali"
  | "nixos"
  | "linux"
  | "server";

const DISTRO_ALIASES: Readonly<Record<string, HostIconKind>> = {
  debian: "debian",
  ubuntu: "ubuntu",
  arch: "arch",
  archlinux: "arch",
  manjaro: "arch",
  endeavouros: "arch",
  fedora: "fedora",
  alpine: "alpine",
  kali: "kali",
  nixos: "nixos",
  opensuse: "opensuse",
  suse: "opensuse",
  sles: "opensuse",
  sled: "opensuse",
  rhel: "redhat",
  redhat: "redhat",
  centos: "redhat",
  rocky: "redhat",
  almalinux: "redhat",
  ol: "redhat",
  oracle: "redhat",
};

const NAME_PATTERNS: ReadonlyArray<readonly [RegExp, HostIconKind]> = [
  [/\bubuntu\b/i, "ubuntu"],
  [/\bdebian\b/i, "debian"],
  [/\bkali\b/i, "kali"],
  [/\b(?:opensuse|suse|sles)\b/i, "opensuse"],
  [/\bfedora(?:linux)?\b/i, "fedora"],
  [/\balpine\b/i, "alpine"],
  [/\bnixos\b/i, "nixos"],
  [/\b(?:archlinux|arch)\b/i, "arch"],
  [
    /\b(?:red\s*hat|redhat|rhel|centos|rocky|alma|oracle(?:linux)?)\b/i,
    "redhat",
  ],
];

function inferDistroFromName(name: string): HostIconKind | null {
  const trimmed = name.trim();
  if (!trimmed) return null;
  const paren = trimmed.match(/\(([^)]+)\)/);
  const candidates = paren ? [paren[1] ?? "", trimmed] : [trimmed];
  for (const text of candidates) {
    for (const [pattern, kind] of NAME_PATTERNS) {
      if (pattern.test(text)) return kind;
    }
  }
  return null;
}

function resolveDistro(distro?: string, name?: string): HostIconKind | null {
  const slug = distro?.trim().toLowerCase() ?? "";
  if (slug) {
    if (slug.startsWith("opensuse-")) return "opensuse";
    const direct = DISTRO_ALIASES[slug];
    if (direct) return direct;
  }
  return name ? inferDistroFromName(name) : null;
}

/** Resolves the platform/distro icon key for a WebMux host summary. */
export function resolveHostIconKind(host: {
  platform?: string;
  distro?: string;
  name?: string;
}): HostIconKind {
  const platform = host.platform?.trim().toLowerCase() ?? "";
  if (platform === "windows") return "windows";
  if (platform === "darwin") return "darwin";
  if (platform === "wsl" || platform === "linux") {
    return resolveDistro(host.distro, host.name) ?? "linux";
  }
  return "server";
}
