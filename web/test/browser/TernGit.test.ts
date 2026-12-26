import { afterEach, expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { mount, open } from "./tern-fixture";

afterEach(async () => {
  await page.viewport(1024, 900);
});

test("a wide patch keeps both revisions and the close control accessible in a narrow pane", async () => {
  await page.viewport(320, 568);
  const { update, sent } = mount();
  const button = (id: string) => ({
    id,
    k: "button",
    p: {
      role: "omp.app.ibtn",
      aria: id,
      title: id,
      icon: "x",
      actions: { click: id },
    },
  });
  const tools = {
    id: "tools",
    k: "row",
    p: { role: "omp.app.git.tools" },
    c: [
      { id: "changes", k: "row", c: [button("next-hunk")] },
      {
        id: "modes",
        k: "tabs",
        p: { items: [{ id: "split", label: "Split" }], active: "split" },
      },
      button("wrap"),
      button("close"),
    ],
  };
  const diff = {
    id: "patch",
    k: "diff",
    p: {
      role: "omp.app.git.diff",
      mode: "split",
      wrap: false,
      text: `@@ -11 +11 @@\n-before ${"x".repeat(120)}\n+after`,
    },
  };
  await update(
    ...open(
      "git",
      [
        {
          id: "app",
          k: "col",
          p: { role: "omp.app.git" },
          c: [
            {
              id: "content",
              k: "col",
              p: { role: "omp.app.git.main" },
              c: [tools, diff],
            },
          ],
        },
      ],
      true,
    ),
  );
  const after = page
    .getByText("after", { exact: true })
    .element()
    .getBoundingClientRect();
  expect(after.left).toBeGreaterThan(innerWidth / 2);
  expect(after.right).toBeLessThanOrEqual(innerWidth);
  const close = page.getByRole("button", { name: "close" });
  expect(close.element().getBoundingClientRect().right).toBeLessThanOrEqual(
    innerWidth,
  );
  await page.getByRole("button", { name: /更多|More/ }).click();
  await page.getByRole("menuitem", { name: "next-hunk" }).click();
  expect(sent).toContainEqual({
    ev: "action",
    sf: "git",
    id: "next-hunk",
    act: "next-hunk",
  });
  await close.click();
  expect(sent).toContainEqual({
    ev: "action",
    sf: "git",
    id: "close",
    act: "close",
  });
});
