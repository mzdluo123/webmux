import { execFileSync } from "node:child_process";
import { test, expect, type Page } from "@playwright/test";
import { startE2EServer, type E2EServer } from "./server.mjs";

async function attachVirtualAuthenticator(page: Page) {
  const client = await page.context().newCDPSession(page);
  await client.send("WebAuthn.enable");
  const { authenticatorId } = await client.send(
    "WebAuthn.addVirtualAuthenticator",
    {
      options: {
        protocol: "ctap2",
        transport: "internal",
        hasResidentKey: true,
        hasUserVerification: true,
        isUserVerified: true,
        automaticPresenceSimulation: true,
      },
    },
  );
  return { client, authenticatorId };
}

test.describe("Web-first local setup and authentication", () => {
  test("claims the instance and completes Passkey setup", async ({
    page,
    browserName,
  }) => {
    test.skip(
      browserName !== "chromium",
      "CDP Virtual WebAuthn Authenticator requires Chromium",
    );
    const server = await startE2EServer({
      onboarding: true,
      requireSetupCode: true,
    });
    try {
      await attachVirtualAuthenticator(page);

      // Opening 127.0.0.1 seamlessly redirects to localhost for WebAuthn.
      await page.goto(server.apiURL + "#code=" + server.setupCode);
      await expect(page).toHaveURL(/^http:\/\/localhost:\d+\//);

      // Switch setup method to Passkey and register in one click.
      await page.getByRole("radio", { name: /Passkey/ }).click();
      await page.emulateMedia({ reducedMotion: "no-preference" });
      await page
        .getByRole("button", {
          name: /创建 Passkey 并进入|Create Passkey & enter/,
        })
        .click();

      await expect(
        page.getByRole("textbox", { name: "任务描述" }),
      ).toBeVisible();
      await expect(page.locator("html")).not.toHaveAttribute(
        "data-onboarding-transition",
      );

      // Verify Settings -> Security & Login shows the registered Passkey, device details, and supports sign out + Passkey login.
      await page.goto(`${server.baseURL}/settings#security`);
      await expect(
        page.getByRole("heading", { name: /Passkey 凭据|Passkeys/ }),
      ).toBeVisible();
      await expect(page.getByText("localhost").first()).toBeVisible();
      await expect(
        page.getByText(/IP 地址|IP address/, { exact: true }),
      ).toBeVisible();
      await expect(page.getByText(/^(127\.0\.0\.1|::1)$/)).toBeVisible();
      await expect(
        page.getByText(/最近活跃|Last active/, { exact: true }),
      ).toBeVisible();
      await expect(
        page.getByText(/登录时间|Signed in/, { exact: true }),
      ).toBeVisible();

      await page
        .getByRole("button", { name: /退出当前设备|Sign out this device/ })
        .click();
      await expect(
        page.getByRole("button", {
          name: /使用 Passkey 登录|Sign in with Passkey/,
        }),
      ).toBeVisible();

      await page
        .getByRole("button", {
          name: /使用 Passkey 登录|Sign in with Passkey/,
        })
        .click();
      await expect(
        page.getByRole("heading", { name: /Passkey 凭据|Passkeys/ }),
      ).toBeVisible();

      const hasOverflow = await page.evaluate(
        () =>
          document.documentElement.scrollWidth >
          document.documentElement.clientWidth,
      );
      expect(hasOverflow).toBe(false);

      // Step-Up + Pairing code generation still works smoothly.
      await page
        .getByRole("button", { name: /生成配对码|Generate pairing code/ })
        .click();
      await page
        .getByRole("button", { name: /生成配对码|Create pairing code/ })
        .last()
        .click();
      await expect(
        page.getByRole("button", { name: /复制配对码|Copy code/ }),
      ).toBeVisible();
    } finally {
      await server.close();
    }
  });

  test("requires a local access key and upgrades to password protection in Settings", async ({
    page,
  }) => {
    const server: E2EServer = await startE2EServer({ onboarding: true });
    try {
      await page.goto(server.baseURL);
      await expect(page.locator("#token")).toBeVisible();
      const readKey = () =>
        JSON.parse(
          execFileSync(
            process.env.WEBMUX_E2E_BINARY!,
            ["status", "--config", server.config, "--json", "--reveal-token"],
            { env: server.env, encoding: "utf8" },
          ),
        ).token;
      const accessKey = readKey();
      expect(accessKey).toHaveLength(43);
      await server.restart();
      expect(readKey()).toBe(accessKey);
      await page.goto("about:blank");
      await page.goto(server.baseURL + "/#token=" + accessKey);
      await expect(
        page.getByRole("textbox", { name: "任务描述" }),
      ).toBeVisible();
      await page.reload();
      await expect(page).toHaveURL(server.baseURL + "/");
      await expect(
        page.getByRole("textbox", { name: "任务描述" }),
      ).toBeVisible();

      // Open Settings -> Security & Login and upgrade to password protection.
      await page.goto(`${server.baseURL}/settings#security`);
      await expect(
        page.getByText(/当前访问密钥会立即失效|revokes the current access key/),
      ).toBeVisible();
      await page
        .getByLabel(/访问密码|Password/)
        .first()
        .fill("local-upgrade-pass");
      await page
        .getByLabel(/确认密码|Confirm password/)
        .fill("local-upgrade-pass");
      await page.getByRole("button", { name: /设置密码|Set password/ }).click();

      await expect(
        page.getByRole("heading", { name: /访问密码|Access password/ }),
      ).toBeVisible();

      expect(readKey()).toBeFalsy();
      const old = await page.request.get(server.baseURL + "/api/health", {
        headers: { Authorization: "Bearer " + accessKey },
      });
      expect(old.status()).toBe(401);
      // Sign out and sign back in with the new password.
      await page
        .getByRole("button", { name: /退出当前设备|Sign out this device/ })
        .click();
      await page.getByLabel(/访问密码|Password/).fill("local-upgrade-pass");
      await page
        .getByRole("button", { name: /使用密码登录|Sign in with password/ })
        .click();
      await expect(
        page.getByRole("heading", { name: /访问密码|Access password/ }),
      ).toBeVisible();
    } finally {
      await server.close();
    }
  });

  test("sets up directly with password, keeps session on wrong Step-Up password, and signs in with rotated password", async ({
    page,
  }) => {
    const server = await startE2EServer({
      onboarding: true,
      requireSetupCode: true,
    });
    try {
      await page.goto(server.baseURL + "/#code=" + server.setupCode);

      // Default method is password setup; fill and submit without leaving browser.
      await page
        .getByLabel(/访问密码|Password/)
        .first()
        .fill("initial-pass-123");
      await page
        .getByLabel(/确认密码|Confirm password/)
        .fill("initial-pass-123");
      await page
        .getByRole("button", { name: /设置密码并进入|Set password & enter/ })
        .click();
      await expect(
        page.getByRole("textbox", { name: "任务描述" }),
      ).toBeVisible();

      // Change password in Settings; wrong Step-Up password stays in Settings and lets user retry.
      await page.goto(`${server.baseURL}/settings#security`);
      await page
        .getByRole("button", { name: /修改密码|Change password/ })
        .click();
      await page.getByLabel(/新密码|New password/).fill("rotated-pass-456");
      await page
        .getByLabel(/确认密码|Confirm password/)
        .fill("rotated-pass-456");
      await page
        .getByRole("button", { name: /保存密码|Save password/ })
        .click();

      // Step-Up dialog appears; submit wrong password first and verify session is NOT logged out.
      await expect(
        page.getByRole("heading", {
          name: /验证密码|Verify password/,
        }),
      ).toBeVisible();
      await page.locator("#step-up-password").fill("wrong-step-up");
      await page.getByRole("button", { name: /^确认$|^Confirm$/ }).click();
      await expect(
        page.getByRole("heading", {
          name: /验证密码|Verify password/,
        }),
      ).toBeVisible();

      // Retry with correct current password.
      await page.locator("#step-up-password").fill("initial-pass-123");
      await page.getByRole("button", { name: /^确认$|^Confirm$/ }).click();
      await expect(page.getByText(/密码已更新|Password updated/)).toBeVisible();

      // Sign out and sign back in with rotated password.
      await page
        .getByRole("button", { name: /退出当前设备|Sign out this device/ })
        .click();
      await page.getByLabel(/访问密码|Password/).fill("rotated-pass-456");
      await page
        .getByRole("button", { name: /使用密码登录|Sign in with password/ })
        .click();
      await expect(
        page.getByRole("heading", { name: /访问密码|Access password/ }),
      ).toBeVisible();
    } finally {
      await server.close();
    }
  });
});
