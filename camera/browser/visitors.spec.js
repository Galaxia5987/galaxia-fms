// The watch page for another network: turned on here, opened with the code there, and the cameras gone when they are turned off.

const { expect, test } = require("@playwright/test");
const { Stack, VISITORS } = require("./stack.js");

const stack = new Stack();

test.beforeAll(async () => {
  test.setTimeout(300_000);
  await stack.start();
});
test.afterAll(() => stack.stop());

test("somebody with the code watches until the cameras are turned off", async ({ page, browser }) => {
  test.setTimeout(90_000);
  const errors = [];
  page.on("pageerror", error => errors.push(error));
  await expect(async () => {
    await page.goto(stack.address + "/visitors");
    await expect(page.locator("#cameras input")).not.toHaveCount(0, { timeout: 2000 });
  }).toPass({ timeout: 60_000 });
  await page.click("#on");
  await expect(page.locator("#state")).toContainText("It is on");
  await page.check("#with-cameras");

  const visitor = await (await browser.newContext()).newPage();
  visitor.on("pageerror", error => errors.push(error));
  await expect(async () => { await visitor.goto(VISITORS); }).toPass({ timeout: 10_000 });
  await visitor.fill("input", "1");
  await visitor.click("button");
  await expect(visitor.locator("#says")).toHaveText("That is not the code.");
  await visitor.fill("input", await page.textContent("#code"));
  await visitor.click("button");
  await expect(visitor.locator(".camera video").first()).toBeVisible({ timeout: 20_000 });
  await expect(page.locator("#state")).toContainText("1 device is watching", { timeout: 10_000 });

  await page.uncheck("#with-cameras");
  await expect(visitor.locator(".camera")).toHaveCount(0, { timeout: 10_000 });
  await expect(visitor.locator("#says")).toHaveText("No camera is shown now");
  expect(errors).toEqual([]);
});
