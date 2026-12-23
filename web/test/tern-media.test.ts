import { expect, test } from "vite-plus/test";
import {
  attachmentMeta,
  imageBlob,
  mediaTarget,
  modelResource,
  pageSize,
} from "../src/domains/terminal/tern-media";
import { imagePoint, rectangle } from "../src/domains/terminal/tern-annotation";

const origin = "https://terminal.test";

test("preview URLs cannot smuggle ambient WebMux credentials or execute script", () => {
  for (const raw of [
    "javascript:alert(1)",
    "\tjava\nscript:alert(1)",
    "https://terminal.test:443/api/keys",
    "https://user:pass@foreign.test",
    "file://server/share",
    "file:///tmp/%00",
    "//foreign.test",
    "/api/keys",
    "blob:https://foreign.test/1",
    "data:text/html,x",
  ]) {
    expect(mediaTarget(raw, origin)).toBeUndefined();
  }
  expect(mediaTarget("https://docs.test/index.html", origin)).toEqual({
    href: "https://docs.test/index.html",
  });
  expect(mediaTarget("file:///home/me/a%20b", origin)).toEqual({
    path: "/home/me/a b",
  });
  expect(mediaTarget("shots/a.png", origin, true)).toEqual({
    path: "shots/a.png",
  });
  expect(imageBlob("data:text/html;base64,AAAA")).toBeUndefined();
  expect(imageBlob("https://foreign.test/pixel.png")).toBeUndefined();
});

test("model resources cannot traverse outside their directory or fetch network assets", () => {
  for (const uri of [
    "%2e%2e/secrets",
    "..%2Fa.png",
    "https://evil.test/pic",
    "//evil.test",
    "blob:https://host/x",
    "textures\\..\\.env",
    "%2Fetc%2Fpasswd",
    "%ff",
  ])
    expect(modelResource(uri)).toBeUndefined();
  expect(modelResource("textures/a%20b.jpg")).toBe("textures/a b.jpg");
});

test("untrusted page sizes only accept protocol units and percentages of viewport height", () => {
  expect(pageSize("50%", true)).toBe("50vh");
  expect(pageSize(324)).toBe("324px");
  expect(pageSize("10px;position:fixed")).toBeUndefined();
  expect(pageSize("url(//evil.test)")).toBeUndefined();
  expect(attachmentMeta("sample.bin", ".PNG", "image/png", 2430123)).toBe(
    "PNG · 2.4 MB",
  );
});

test("cropped scaled drawings preserve image coordinates and clip reverse drags at edges", () => {
  const bounds = { left: 10, top: 20, width: 100, height: 50 } as DOMRect;
  const crop = { x: 50, y: 100, w: 400, h: 200 };
  const start = imagePoint({ clientX: 85, clientY: 45 }, bounds, crop);
  const end = imagePoint({ clientX: -5, clientY: 10 }, bounds, crop);
  expect(rectangle({ start, end })).toEqual({ x: 50, y: 100, w: 300, h: 100 });
});
