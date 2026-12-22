import { test, expect } from "@playwright/test";
import { origin, setupCode, signIn } from "./owner.mjs";

// Chromium's virtual authenticator stands in for the device: the pages, the browser's own passkey calls and
// the server all run as they are.
async function device(page) {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  const { authenticatorId } = await cdp.send("WebAuthn.addVirtualAuthenticator", { options: {
    protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } });
  return { verified: (isUserVerified) => cdp.send("WebAuthn.setUserVerified", { authenticatorId, isUserVerified }),
    count: async () => (await cdp.send("WebAuthn.getCredentials", { authenticatorId })).credentials.length };
}
const button = (page, name) => page.getByRole("button", { name, exact: true });

test("a setup code makes a passkey, which then signs in", async ({ page, browserName }) => {
  test.skip(browserName !== "chromium", "only Chromium has a virtual authenticator");
  const phone = await device(page);
  await page.goto("/signin");
  // Other tests may have made passkeys here; a library without any starts at the code.
  await expect(page.locator("#signin form")).toBeVisible();
  if (await button(page, "Use a setup code").isVisible()) await button(page, "Use a setup code").click();
  await page.getByLabel("Setup code").fill("WRNG-WRNG-WRNG-WRNG");
  await button(page, "Make a passkey").click();
  await expect(page.locator("#signin .err")).toContainText("setup code isn’t right");
  await page.getByLabel("Setup code").fill((await setupCode()).toLowerCase().replaceAll("-", " "));
  await button(page, "Make a passkey").click();
  await expect(button(page, "Add book")).toBeVisible();
  expect(await phone.count()).toBe(1);

  await button(page, "Sign out").click();
  await expect(button(page, "Add book")).toBeHidden();
  await button(page, "Sign in").click();
  await phone.verified(false); // the wrong face
  await button(page, "Sign in with a passkey").click();
  await expect(page.locator("#signin .err")).toContainText("No passkey was used");
  await phone.verified(true);
  await button(page, "Sign in with a passkey").click();
  await expect(button(page, "Add book")).toBeVisible();
  expect((await page.context().cookies()).find((c) => c.name === "bookshelf_session")).toMatchObject({ httpOnly: true, sameSite: "Strict" });
});

test("passkeys are named, added and removed in Settings", async ({ page, browserName }) => {
  test.skip(browserName !== "chromium", "only Chromium has a virtual authenticator");
  await signIn(page); // with a passkey this browser doesn't hold
  await device(page);
  await page.goto("/settings/about");
  const rows = page.locator(".passkeys li"), names = rows.locator("input");
  await expect(rows.filter({ hasText: "signed in here" })).toHaveCount(1);
  const before = await rows.count();
  await button(page, "Add a passkey").click();
  await expect(rows).toHaveCount(before + 1);
  await expect(names.last()).not.toHaveValue("Test");
  await names.last().fill("My laptop");
  await names.last().press("Enter");
  await page.reload();
  await expect(names.last()).toHaveValue("My laptop");
  await names.last().fill("");
  await names.last().press("Enter");
  await expect(names.last()).toHaveValue("My laptop");
  await button(page, "Add a passkey").click();
  await expect(page.getByText("This device already has a passkey for this library.")).toBeVisible();

  await rows.last().getByRole("button", { name: "Remove" }).click();
  await expect(page.getByText("signs out every device that signed in with it")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(button(page, "Remove it")).toHaveCount(0);
  await rows.last().getByRole("button", { name: "Remove" }).click();
  await button(page, "Remove it").click();
  await expect(rows).toHaveCount(before);
});

test("an old sign-in asks for the passkey again before adding or removing one", async ({ page, browserName }) => {
  test.skip(browserName !== "chromium", "only Chromium has a virtual authenticator");
  const phone = await device(page);
  await page.goto("/signin");
  await expect(page.locator("#signin form")).toBeVisible();
  if (await button(page, "Use a setup code").isVisible()) await button(page, "Use a setup code").click();
  await page.getByLabel("Setup code").fill(await setupCode());
  await button(page, "Make a passkey").click();
  await expect(button(page, "Add book")).toBeVisible();
  // The server says so once, as it does ten minutes after signing in.
  let asked = 0;
  const signedIn = page.waitForResponse((r) => r.url() === origin + "/api/session" && r.request().method() === "POST");
  await page.route("**/api/passkeys/*", (route) => (asked++ ? route.continue() : route.fulfill({ status: 403, json: { error: "Use your passkey again.", confirm: true } })));
  await page.goto("/settings/about");
  const rows = page.locator(".passkeys li");
  await expect(rows.filter({ hasText: "signed in here" })).toHaveCount(1); // the list is there
  const before = await rows.count();
  await button(page, "Add a passkey").click();
  expect((await signedIn).status()).toBe(204);
  await expect(page.getByText("Now make the new passkey.")).toBeVisible();
  await expect(button(page, "Make the passkey")).toBeEnabled();
  await expect(rows).toHaveCount(before);
  expect(await phone.count()).toBe(1);
});

test("where passkeys don't work the page says where they do", async ({ page }) => {
  await page.goto("http://127.0.0.1:18323/signin");
  await expect(page.locator("#signin")).toContainText("browsers allow only at a secure address");
  await expect(page.locator("#signin button")).toHaveCount(0);
});
