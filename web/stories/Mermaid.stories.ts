import type { Meta, StoryObj } from "@storybook/svelte-vite";
import CodeMarkdownPreview from "../src/components/code/CodeMarkdownPreview.svelte";

const meta = {
  title: "Workspace/Markdown",
  component: CodeMarkdownPreview,
  parameters: { layout: "padded" },
} satisfies Meta<typeof CodeMarkdownPreview>;

export default meta;
export const Sequence: StoryObj<typeof meta> = {
  args: {
    variant: "message",
    text: [
      "### 新的打开流程",
      "",
      "```mermaid",
      "sequenceDiagram",
      "    participant U as 用户",
      "    participant T as Windows 托盘",
      "    participant S as WebMux 本地控制接口",
      "    participant B as 浏览器",
      "",
      "    U->>T: 点击托盘图标",
      "    T->>S: 获取当前实例访问密钥",
      "    S-->>T: 返回 Token",
      "    T->>B: 打开 localhost:7681/#token=xxx",
      "    B->>B: 读取 Token 并清理地址栏",
      "    B->>S: 携带凭据访问受保护 API",
      "    S-->>B: 认证成功",
      "    B->>B: 显示工作区",
      "```",
    ].join("\n"),
  },
};

export const Code: StoryObj<typeof meta> = {
  args: {
    variant: "message",
    text: [
      "### 普通页面",
      "```ts",
      "export const Default = {",
      "  parameters: {",
      "    inertia: {",
      "      component: 'projects/index',",
      "      url: '/projects',",
      "      props: { projects: projectFixtures },",
      "    },",
      "  },",
      "};",
      "```",
      "### 模拟提交成功",
      "```js",
      "// 创建后返回列表",
      "const redirect = (id) => '/projects/' + id;",
      "redirect(42);",
      "```",
    ].join("\n"),
  },
};
