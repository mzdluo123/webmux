import { afterEach, expect, test, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import ApiTokensSection from "../../src/components/settings/ApiTokensSection.svelte";
import GitRecoveryCommandBox from "../../src/components/workspace/GitRecoveryCommandBox.svelte";
import CodeMarkdownPreview from "../../src/components/code/CodeMarkdownPreview.svelte";

afterEach(async () => {
  await cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function denyClipboard() {
  vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(
    new Error("denied"),
  );
  return vi.spyOn(document, "execCommand").mockReturnValue(false);
}

test("token creation and copy results never put the credential in a live region", async () => {
  const token = "test-credential-value";
  const legacy = denyClipboard();
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      Response.json({
        token,
        info: { id: "one", name: "laptop", createdAt: "2026-01-01T00:00:00Z" },
      }),
    ),
  );
  render(ApiTokensSection, {
    tokens: [],
    busy: false,
    formatDate: () => "",
    resolveStepUp: async () => "test-grant",
    onRefresh: async () => {},
    onError: vi.fn(),
  });
  await page.getByRole("textbox").fill("laptop");
  await page.getByRole("button", { name: "创建令牌" }).click();
  const value = page.getByText(token);
  await expect.element(value).toBeVisible();
  const copy = page.getByRole("button", { name: "复制令牌" });
  for (const ok of [false, true]) {
    legacy.mockReturnValue(ok);
    await copy.click();
    await expect
      .element(
        page
          .getByRole("status")
          .filter({ hasText: ok ? "已复制" : "请手动复制" }),
      )
      .toBeVisible();
    expect(
      value
        .element()
        .closest(
          '[role="alert"],[role="status"],[aria-live="polite"],[aria-live="assertive"]',
        ),
    ).toBeNull();
  }
});

test("failed Git copy leaves the recovery command available for manual selection", async () => {
  denyClipboard();
  render(GitRecoveryCommandBox, {
    label: "恢复命令",
    command: "git stash apply abc",
    copyLabel: "复制命令",
  });
  await page.getByRole("button", { name: "复制命令" }).click();
  await expect.element(page.getByRole("status")).toMatchTextContent(/手动复制/);
  await expect.element(page.getByText("git stash apply abc")).toBeVisible();
});

test("rejected retry clears success for just the selected Markdown block", async () => {
  const legacy = denyClipboard().mockReturnValue(true);
  render(CodeMarkdownPreview, {
    variant: "message",
    text: "```sh\necho one\n```\n\n```sh\necho two\n```",
  });
  const buttons = page.getByRole("button");
  await buttons.nth(0).click();
  await buttons.nth(1).click();
  await expect.element(buttons.nth(0)).toHaveAccessibleName("已复制代码");
  legacy.mockReturnValue(false);
  await buttons.nth(0).click();
  await expect.element(buttons.nth(0)).toHaveAccessibleName(/复制失败/);
  await expect.element(buttons.nth(1)).toHaveAccessibleName("已复制代码");
});
