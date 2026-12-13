import type { Meta, StoryObj } from "@storybook/svelte-vite";
import SettingsOverview from "./SettingsOverview.svelte";

const meta = {
  title: "Settings/SettingsOverview",
  component: SettingsOverview,
  parameters: {
    layout: "fullscreen",
  },
  args: {
    initialCategory: "general",
  },
} satisfies Meta<typeof SettingsOverview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const GeneralCategory: Story = {};

export const RemoteAccessCategory: Story = {
  args: {
    initialCategory: "access",
  },
};
