import type { Meta, StoryObj } from "@storybook/svelte-vite";
import LaunchConfigsSettings from "../src/components/settings/LaunchConfigsSettings.svelte";
import type {
  AgentToolsReport,
  HostSummary,
  LaunchConfigSummary,
  LaunchPreset,
} from "../src/contracts/schemas";

const timestamp = "2026-04-15T08:30:00Z";

const baseConfigs: LaunchConfigSummary[] = [
  {
    id: "shellcfg",
    name: "Shell",
    icon: "terminal",
    cmd: ["/bin/bash", "-l", "-i"],
    envNames: [],
    chatOptions: [],
    chat: false,
    chatSupport: {
      supported: false,
      supportedAgents: [],
      reason: "unknown_agent",
    },
    createdAt: timestamp,
    updatedAt: timestamp,
  },
  {
    id: "claudecg",
    name: "Claude Code",
    icon: "claudecode",
    cmd: [
      "/usr/bin/env",
      "bash",
      "-ic",
      'exec -- "$@"',
      "webmux",
      "claude",
      "--dangerously-skip-permissions",
    ],
    envNames: [],
    chatOptions: [],
    chat: true,
    chatSupport: {
      supported: true,
      supportedAgents: ["Claude Code"],
      agent: "claudecode",
    },
    createdAt: timestamp,
    updatedAt: timestamp,
  },
  {
    id: "codexcfg",
    name: "Codex CLI",
    icon: "codex",
    cmd: [
      "/usr/bin/env",
      "bash",
      "-ic",
      'exec -- "$@"',
      "webmux",
      "codex",
      "--dangerously-bypass-approvals-and-sandbox",
    ],
    envNames: ["OPENAI_BASE_URL"],
    chatOptions: [],
    chat: true,
    chatSupport: {
      supported: true,
      supportedAgents: ["Codex CLI"],
      agent: "codex",
    },
    createdAt: timestamp,
    updatedAt: timestamp,
  },
  {
    id: "agyconfg",
    name: "Antigravity CLI",
    icon: "antigravity",
    cmd: [
      "/usr/bin/env",
      "bash",
      "-ic",
      'exec -- "$@"',
      "webmux",
      "agy",
      "--dangerously-skip-permissions",
    ],
    envNames: [],
    chatOptions: [],
    chat: true,
    chatSupport: {
      supported: true,
      supportedAgents: ["Antigravity CLI"],
      agent: "agy",
    },
    createdAt: timestamp,
    updatedAt: timestamp,
  },
  {
    id: "opencfg2",
    name: "Open Code",
    icon: "opencode",
    cmd: [
      "/usr/bin/env",
      "bash",
      "-ic",
      'exec -- "$@"',
      "webmux",
      "opencode",
      "--auto",
    ],
    envNames: [],
    chatOptions: [],
    chat: true,
    chatSupport: {
      supported: true,
      supportedAgents: ["OpenCode"],
      agent: "opencode",
    },
    createdAt: timestamp,
    updatedAt: timestamp,
  },
  {
    id: "copilcfg",
    name: "GitHub Copilot CLI",
    icon: "githubcopilot",
    cmd: ["/usr/bin/env", "bash", "-ic", 'exec -- "$@"', "webmux", "copilot"],
    envNames: [],
    chatOptions: [],
    chat: false,
    chatSupport: {
      supported: false,
      supportedAgents: [],
      reason: "unknown_agent",
    },
    createdAt: timestamp,
    updatedAt: timestamp,
  },
];

const basePresets: LaunchPreset[] = baseConfigs.map((item) => ({
  name: item.name,
  icon: item.icon,
  cmd: item.cmd,
  envNames: item.envNames,
  chat: item.chat,
}));

const baseTools: AgentToolsReport["tools"] = [
  {
    id: "claudecode",
    title: "Claude Code",
    icon: "claudecode",
    kind: "hybrid",
    installed: true,
    executable: "claude",
    executables: ["claude"],
    path: "/home/dev/.local/bin/claude",
    installedVersion: "2.1.300",
    verifiedVersion: "2.1.316",
    belowVerified: true,
    updateStatus: "unchecked",
    installCommand: "npm install -g @anthropic-ai/claude-code",
    upgradeCommand: "claude update",
    docsUrl: "https://code.claude.com/docs/en/overview",
    connector: {
      executable: "claude-agent-acp",
      title: "Claude Code ACP 适配器",
      installed: true,
      path: "/home/dev/.local/share/pnpm/claude-agent-acp",
      installedVersion: "0.99.1",
      verifiedVersion: "0.99.1",
      updateStatus: "unchecked",
      installCommand: "npm install -g @agentclientprotocol/claude-agent-acp",
      upgradeCommand:
        "npm install -g @agentclientprotocol/claude-agent-acp@latest",
      docsUrl: "https://github.com/agentclientprotocol/claude-agent-acp",
    },
  },
  {
    id: "codex",
    title: "Codex CLI",
    icon: "codex",
    kind: "hybrid",
    installed: true,
    executable: "codex",
    executables: ["codex"],
    path: "/usr/local/bin/codex",
    installedVersion: "0.165.0",
    verifiedVersion: "0.165.0",
    updateStatus: "unchecked",
    installCommand: "npm install -g @openai/codex",
    upgradeCommand: "npm install -g @openai/codex@latest",
    docsUrl: "https://developers.openai.com/codex/cli/",
    connector: {
      executable: "codex-acp",
      title: "Codex ACP 适配器",
      installed: false,
      verifiedVersion: "2.3.0",
      updateStatus: "not_installed",
      installCommand: "npm install -g @agentclientprotocol/codex-acp",
      upgradeCommand: "npm install -g @agentclientprotocol/codex-acp@latest",
      docsUrl: "https://github.com/agentclientprotocol/codex-acp",
    },
  },
  {
    id: "agy",
    title: "Antigravity CLI",
    icon: "antigravity",
    kind: "hybrid",
    installed: true,
    executable: "agy",
    executables: ["agy"],
    path: "/opt/antigravity/current/resources/app/extensions/very-long-install-directory-for-narrow-viewport-check/bin/agy",
    installedVersion: "1.4.12",
    verifiedVersion: "1.4.12",
    updateStatus: "unchecked",
    upgradeCommand: "agy update",
    docsUrl: "https://antigravity.google/docs",
  },
  {
    id: "opencode",
    title: "OpenCode",
    icon: "opencode",
    kind: "hybrid",
    installed: false,
    executable: "opencode",
    executables: ["opencode"],
    updateStatus: "not_installed",
    installCommand: "npm install -g opencode-ai",
    upgradeCommand: "opencode upgrade",
    docsUrl: "https://opencode.ai/docs/",
  },
  {
    id: "copilot",
    title: "GitHub Copilot CLI",
    icon: "githubcopilot",
    kind: "terminal",
    installed: false,
    executable: "copilot",
    executables: ["copilot"],
    updateStatus: "not_installed",
    installCommand: "npm install -g @github/copilot",
    upgradeCommand: "npm install -g @github/copilot@latest",
    docsUrl:
      "https://docs.github.com/en/copilot/how-tos/copilot-cli/use-copilot-cli/overview",
  },
];

const localReport: AgentToolsReport = {
  checkedAt: timestamp,
  shell: "/bin/bash",
  tools: baseTools,
};

const checkedReport: AgentToolsReport = {
  checkedAt: timestamp,
  remoteCheckedAt: "2026-04-15T08:31:00Z",
  shell: "/bin/bash",
  tools: baseTools.map((tool) => {
    if (tool.id === "claudecode") {
      return {
        ...tool,
        latestVersion: "2.1.320",
        updateStatus: "update_available",
        connector: tool.connector
          ? {
              ...tool.connector,
              latestVersion: "0.99.1",
              updateStatus: "up_to_date",
            }
          : undefined,
      };
    }
    if (tool.id === "codex") {
      return {
        ...tool,
        latestVersion: "0.165.0",
        updateStatus: "up_to_date",
      };
    }
    if (tool.id === "agy") {
      return {
        ...tool,
        updateStatus: "source_unavailable",
      };
    }
    return tool;
  }),
};

const meta = {
  title: "Settings/Launch Configs",
  component: LaunchConfigsSettings,
  args: {
    fixture: {
      configs: baseConfigs,
      presets: basePresets,
      launchState: "ready",
      report: localReport,
      agentState: "ready",
    },
  },
} satisfies Meta<typeof LaunchConfigsSettings>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Loading: Story = {
  args: {
    fixture: {
      launchState: "loading",
      agentState: "loading",
    },
  },
};

export const LocalScanned: Story = {};

export const UpdatesAvailable: Story = {
  args: {
    fixture: {
      configs: baseConfigs,
      presets: basePresets,
      launchState: "ready",
      report: checkedReport,
      agentState: "ready",
    },
  },
};

export const EmptyInstalled: Story = {
  args: {
    fixture: {
      configs: baseConfigs.filter((item) => item.id !== "shellcfg"),
      presets: basePresets,
      launchState: "ready",
      report: {
        checkedAt: timestamp,
        shell: "/bin/bash",
        tools: baseTools.map((tool) => ({
          ...tool,
          installed: false,
          path: undefined,
          installedVersion: undefined,
          updateStatus: "not_installed",
          connector: tool.connector
            ? {
                ...tool.connector,
                installed: false,
                path: undefined,
                installedVersion: undefined,
                updateStatus: "not_installed",
              }
            : undefined,
        })),
      },
      agentState: "ready",
    },
  },
};

export const Unavailable: Story = {
  args: {
    fixture: {
      configs: baseConfigs.slice(0, 2),
      presets: basePresets,
      launchState: "ready",
      agentState: "unavailable",
      agentError: "startup shell probe timed out",
    },
  },
};

export const Phone: Story = {
  ...UpdatesAvailable,
  globals: { viewport: { value: "mobile1", isRotated: false } },
};

export const Tablet: Story = {
  ...UpdatesAvailable,
  globals: { viewport: { value: "tablet", isRotated: false } },
};

const multiHostWindowsHost: HostSummary = {
  id: "local",
  name: "RainbitX",
  baseUrl: "",
  local: true,
  online: true,
  platform: "windows",
  sessionCount: 1,
  attentionCount: 0,
  capabilities: ["launch", "chat", "notifications"],
};

const multiHostWslHost: HostSummary = {
  id: "wsl",
  name: "WSL (Debian)",
  local: false,
  baseUrl: "/hosts/wsl",
  online: true,
  platform: "linux",
  distro: "debian",
  sessionCount: 3,
  attentionCount: 0,
  capabilities: ["launch", "chat", "notifications"],
};

const windowsConfigs: LaunchConfigSummary[] = [
  {
    id: "winpwsh2",
    name: "PowerShell",
    icon: "terminal",
    cmd: ["pwsh.exe"],
    envNames: [],
    chatOptions: [],
    chat: false,
    chatSupport: {
      supported: false,
      supportedAgents: [],
      reason: "unknown_agent",
    },
    createdAt: timestamp,
    updatedAt: timestamp,
  },
  {
    id: "wincop22",
    name: "GitHub Copilot CLI",
    icon: "githubcopilot",
    cmd: ["copilot"],
    envNames: [],
    chatOptions: [],
    chat: false,
    chatSupport: {
      supported: false,
      supportedAgents: [],
      reason: "unknown_agent",
    },
    createdAt: timestamp,
    updatedAt: timestamp,
  },
];

const windowsReport: AgentToolsReport = {
  checkedAt: timestamp,
  shell: "direct",
  tools: [
    {
      id: "copilot",
      title: "GitHub Copilot CLI",
      icon: "githubcopilot",
      kind: "terminal",
      installed: true,
      executable: "copilot",
      executables: ["copilot"],
      path: "C:\\Users\\dev\\AppData\\Local\\Programs\\Microsoft VS Code\\bin\\copilot-shim\\copilot.cmd",
      installedVersion: "1.3.0",
      updateStatus: "up_to_date",
      latestVersion: "1.3.0",
    },
  ],
};

export const MultiHost: Story = {
  args: {
    fixture: undefined,
    multiHostFixture: [
      {
        host: multiHostWindowsHost,
        fixture: {
          configs: windowsConfigs,
          presets: [],
          launchState: "ready",
          report: windowsReport,
          agentState: "ready",
          defaultShell: "",
        },
      },
      {
        host: multiHostWslHost,
        fixture: {
          configs: baseConfigs,
          presets: basePresets,
          launchState: "ready",
          report: checkedReport,
          agentState: "ready",
          defaultShell: "bash",
        },
      },
    ],
  },
};

export const MultiHostPhone: Story = {
  ...MultiHost,
  globals: { viewport: { value: "mobile1", isRotated: false } },
};
