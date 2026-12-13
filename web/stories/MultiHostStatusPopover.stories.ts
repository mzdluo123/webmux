import type { Meta, StoryObj } from "@storybook/svelte-vite";
import MultiHostStatusPopoverStory from "./MultiHostStatusPopover.svelte";

const meta = {
  title: "Connection/Multi-Host Status Popover",
  component: MultiHostStatusPopoverStory,
  args: {
    scenario: "healthy",
  },
} satisfies Meta<typeof MultiHostStatusPopoverStory>;

export default meta;
type Story = StoryObj<typeof meta>;

export const WindowsAndWSLHealthy: Story = {};

export const StrainedAndOffline: Story = {
  args: {
    scenario: "strained-and-offline",
  },
};
