import type { Meta, StoryObj } from "@storybook/svelte-vite";
import PushSettings from "../src/components/settings/PushSettings.svelte";
import type { PushStatus } from "../src/contracts/schemas";
import type { PushSupport } from "../src/platform/push";

const secureSupport: PushSupport = {
  secure: true,
  serviceWorker: true,
  pushManager: true,
  notification: true,
  ios: false,
  standalone: false,
  permission: "default",
};

const insecureSupport: PushSupport = {
  secure: false,
  serviceWorker: false,
  pushManager: false,
  notification: false,
  ios: false,
  standalone: false,
  permission: "default",
};

const readyStatus: PushStatus = {
  enabled: true,
  available: true,
  publicKey: "BP4zStoryKey",
  subscriptions: 2,
};

const meta = {
  title: "Settings/Push & Alert Sound",
  component: PushSettings,
  args: {
    support: secureSupport,
    loadStatus: async () => readyStatus,
  },
} satisfies Meta<typeof PushSettings>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Ready: Story = {};

export const InsecureHttpContext: Story = {
  args: {
    support: insecureSupport,
    loadStatus: async () => ({
      ...readyStatus,
      available: false,
      reason: "unsupported_origin",
      publicKey: undefined,
    }),
  },
};
