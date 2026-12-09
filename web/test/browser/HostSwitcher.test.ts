import { afterEach, beforeEach, expect, test } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { render } from "vitest-browser-svelte/pure";
import HostSwitcher from "../../src/components/shell/HostSwitcher.svelte";
import {
  hostCatalog,
  startHostCatalog,
  stopHostCatalog,
} from "../../src/hooks/shared/hosts.svelte";
import { activeHostId, setActiveHostId } from "../../src/platform/storage";
import { activeBasePath, setHostBaseUrl } from "../../src/platform/transport";
import { installChatFixture, respond, socketAt } from "./chat-fixture";

installChatFixture();

beforeEach(() => {
  stopHostCatalog();
  setHostBaseUrl(null);
  setActiveHostId(null);
  history.replaceState(null, "", "/");
});

afterEach(() => {
  stopHostCatalog();
  setHostBaseUrl(null);
  setActiveHostId(null);
  history.replaceState(null, "", "/");
});

test("stays hidden in single-host mode", async () => {
  respond(/^GET \/api\/hosts$/, () =>
    Response.json({
      localId: "local",
      hosts: [
        {
          id: "local",
          name: "Windows",
          platform: "windows",
          baseUrl: "",
          local: true,
          online: true,
          sessionCount: 1,
          attentionCount: 0,
        },
      ],
    }),
  );
  startHostCatalog();
  render(HostSwitcher);
  await expect.element(page.getByRole("radiogroup")).not.toBeInTheDocument();
});

test("renders multi-host switcher, shows cross-host attention, and switches active host", async () => {
  respond(/^GET \/api\/hosts$/, () =>
    Response.json({
      localId: "local",
      hosts: [
        {
          id: "local",
          name: "Windows",
          platform: "windows",
          baseUrl: "",
          local: true,
          online: true,
          sessionCount: 2,
          attentionCount: 0,
        },
        {
          id: "wsl",
          name: "WSL Ubuntu",
          platform: "wsl",
          baseUrl: "/hosts/wsl",
          local: false,
          online: true,
          sessionCount: 1,
          attentionCount: 3,
        },
      ],
    }),
  );
  startHostCatalog();
  render(HostSwitcher);

  const wslOption = page.getByRole("radio", { name: /WSL Ubuntu/ });
  await expect.element(wslOption).toBeVisible();
  expect(hostCatalog.otherAttentionCount).toBe(3);

  await userEvent.click(wslOption);
  expect(activeHostId()).toBe("wsl");
  expect(activeBasePath()).toBe("/hosts/wsl");
  expect(location.pathname).toBe("/h/wsl");
  expect(hostCatalog.otherAttentionCount).toBe(0);

  // Live /ws/hosts update refreshes attention badge counts.
  const ws = await socketAt("/ws/hosts");
  ws.onmessage?.(
    new MessageEvent("message", {
      data: JSON.stringify({
        type: "updated",
        host: {
          id: "local",
          name: "Windows",
          platform: "windows",
          baseUrl: "",
          local: true,
          online: true,
          sessionCount: 2,
          attentionCount: 1,
        },
      }),
    }),
  );
  await expect
    .element(page.getByRole("radio", { name: /Windows.*1/ }))
    .toBeVisible();
  expect(hostCatalog.otherAttentionCount).toBe(1);

  await userEvent.click(page.getByRole("radio", { name: /Windows/ }));
  expect(activeHostId()).toBeNull();
  expect(activeBasePath()).toBe("");
  expect(location.pathname).toBe("/");
});
