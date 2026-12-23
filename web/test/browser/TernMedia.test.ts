import { expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { m } from "../../src/lib/paraglide/messages.js";
import { mount, open } from "./tern-fixture";

test("a late image opens for annotation, cancel sends nothing and Done sends only the flattened image", async () => {
  const { update, sent } = mount();
  const id = "a".repeat(64);
  await update(
    ...open("drawing", [
      {
        id: "pic",
        k: "image",
        p: { blob: id, alt: "Diagram", actions: { click: "annotate" } },
      },
    ]),
  );
  await expect.element(page.getByText("Diagram")).toBeVisible();
  const source = document.createElement("canvas");
  source.width = 40;
  source.height = 24;
  const data = source.toDataURL();
  await update({ verb: "b", body: { id, data } });
  const preview = page.getByRole("button", { name: "Diagram" });
  await expect
    .element(page.getByRole("img", { name: "Diagram" }))
    .toBeVisible();
  await preview.click();
  await page.getByRole("button", { name: m.s1_cancel(), exact: true }).click();
  expect(sent.filter((item) => item.ev === "change")).toEqual([]);
  await preview.click();
  await page
    .getByRole("dialog")
    .getByLabelText("Diagram", { exact: true })
    .click();
  await page.getByRole("button", { name: m.s1_done(), exact: true }).click();
  const edits = sent.filter((item) => item.ev === "change");
  expect(edits).toEqual([
    {
      ev: "change",
      sf: "drawing",
      id: "pic",
      value: { mime: "image/png", w: 40, h: 24, data: expect.any(String) },
    },
  ]);
  const picture = edits[0]!.value as { data: string };
  const result = new Image();
  result.src = `data:image/png;base64,${picture.data}`;
  await result.decode();
  const context = source.getContext("2d")!;
  context.drawImage(result, 0, 0);
  expect(
    context.getImageData(19, 11, 3, 3).data.some((value) => value > 0),
  ).toBe(true);
});

test("attachment retry and removal are node actions, not implicit URL navigation", async () => {
  const { update, sent } = mount();
  await update(
    ...open("files", [
      {
        id: "entry",
        k: "attachment",
        p: {
          name: "output.txt",
          href: "javascript:alert(1)",
          removable: true,
          state: "error",
          actions: [{ act: "inspect", title: "Check output" }],
        },
      },
    ]),
  );
  expect(document.querySelector("[data-tern-surface] a")).toBeNull();
  for (const name of ["Check output", m.s5_retry(), m.s3_confirm_remove()])
    await page.getByRole("button", { name, exact: true }).click();
  expect(sent.filter((item) => item.ev === "action")).toEqual(
    ["inspect", "retry", "remove"].map((act) => ({
      ev: "action",
      sf: "files",
      id: "entry",
      act,
    })),
  );
});
