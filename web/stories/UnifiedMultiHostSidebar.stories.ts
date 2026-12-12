import type { Meta, StoryObj } from "@storybook/svelte-vite";
import UnifiedMultiHostSidebar from "./UnifiedMultiHostSidebar.svelte";

const meta = {
  title: "Shell/Unified Multi-Host Sidebar",
  component: UnifiedMultiHostSidebar,
} satisfies Meta<typeof UnifiedMultiHostSidebar>;

export default meta;
type Story = StoryObj<typeof meta>;

export const QueueView: Story = {
  args: { mode: "queue", showOffline: false },
};

export const TreeView: Story = {
  args: { mode: "tree", showOffline: false },
};

export const WithOfflineHost: Story = {
  args: { mode: "queue", showOffline: true },
};
