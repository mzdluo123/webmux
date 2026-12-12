import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import type { ComponentProps } from "svelte";
import GitLogListPane from "../../src/components/workspace/GitLogListPane.svelte";

const branch = `feature/${"a-long-branch-name-".repeat(8)}log`;
const props = {
  historyState: "ready",
  visibleCommits: [],
  selectedCommitOid: null,
  scope: "task",
  branchFilter: branch,
  searchQuery: "parser",
  pathFilter: "src/parser",
  authorFilter: "Ada",
  sinceFilter: "2026-03-01",
  untilFilter: "2026-03-31",
  onScopeChange: () => {},
  onSearchChange: () => {},
  onPathFilterChange: () => {},
  onClearBranchFilter: () => {},
  onSelectCommit: () => {},
} satisfies ComponentProps<typeof GitLogListPane>;

const search = () => page.getByRole("textbox", { name: "搜索提交关键字" });
const filters = () => page.getByRole("button", { name: "提交历史筛选" });
const branchFilter = () =>
  page.getByRole("button", { name: `清除分支筛选：${branch}` });
const filterPanel = () => page.getByRole("dialog", { name: "提交历史筛选" });

afterEach(async () => {
  try {
    await cleanup();
    await userEvent.cleanup();
  } finally {
    await page.viewport(1280, 900);
  }
});

test("keeps the reference entry, search, long branch label and filters on one row at 320px", async () => {
  await page.viewport(320, 568);
  await render(GitLogListPane, { ...props, onOpenRefDrawer: () => {} });
  const refs = page.getByRole("button", { name: "打开引用筛选抽屉" });
  await expect.element(search()).toBeVisible();
  const bounds = [refs, search(), branchFilter(), filters()].map((control) =>
    control.element().getBoundingClientRect(),
  );
  const center = bounds[0]!.y + bounds[0]!.height / 2;
  for (const rect of bounds) {
    expect(rect.left).toBeGreaterThanOrEqual(0);
    expect(rect.right).toBeLessThanOrEqual(window.innerWidth);
    expect(Math.abs(rect.y + rect.height / 2 - center)).toBeLessThanOrEqual(1);
  }
  for (let i = 1; i < bounds.length; i += 1) {
    expect(bounds[i]!.left).toBeGreaterThanOrEqual(bounds[i - 1]!.right);
  }

  await expect.element(filterPanel()).not.toBeInTheDocument();
  await filters().click();
  await expect.element(filterPanel()).toBeVisible();
  await expect
    .element(filterPanel().getByRole("radiogroup", { name: "提交范围" }))
    .toBeVisible();
  await userEvent.keyboard("{Escape}");
  await expect.element(filterPanel()).not.toBeInTheDocument();
  await expect.element(filters()).toHaveFocus();
});

test("clearing the branch keeps the search and other history filters", async () => {
  const onClearFilters = vi.fn();
  const onClearBranchFilter = vi.fn();
  const rendered = await render(GitLogListPane, {
    ...props,
    onClearBranchFilter,
    onClearFilters,
  });

  await branchFilter().click();
  expect(onClearBranchFilter).toHaveBeenCalledOnce();
  expect(onClearFilters).not.toHaveBeenCalled();
  await rendered.rerender({ branchFilter: null });
  await expect.element(branchFilter()).not.toBeInTheDocument();
  await expect.element(filters()).toHaveFocus();
  await expect.element(search()).toHaveValue("parser");

  await filters().click();
  const panel = filterPanel();
  await expect
    .element(panel.getByRole("radio", { name: "当前任务" }))
    .toBeChecked();
  await expect
    .element(panel.getByLabelText("按路径筛选提交"))
    .toHaveValue("src/parser");
  await expect
    .element(panel.getByLabelText("按作者筛选提交"))
    .toHaveValue("Ada");
  await expect
    .element(panel.getByLabelText("起始日期"))
    .toHaveValue("2026-03-01");
  await expect
    .element(panel.getByLabelText("截止日期"))
    .toHaveValue("2026-03-31");
  await panel.getByRole("button", { name: "重置全部筛选" }).click();
  expect(onClearFilters).toHaveBeenCalledOnce();
  await expect.element(panel).not.toBeInTheDocument();
});
