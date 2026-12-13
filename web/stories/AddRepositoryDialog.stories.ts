import type { Meta, StoryObj } from "@storybook/svelte-vite";
import AddRepositoryDialogDemo from "./AddRepositoryDialogDemo.svelte";

const meta = {
  title: "Workspace/Add repository dialog",
  component: AddRepositoryDialogDemo,
} satisfies Meta<typeof AddRepositoryDialogDemo>;

export default meta;
type Story = StoryObj<typeof meta>;

export const LocalDirectory: Story = {
  args: { scene: "local" },
};

export const GitURLClone: Story = {
  args: { scene: "git" },
};

export const CloneUnavailable: Story = {
  args: { scene: "unavailable" },
};
