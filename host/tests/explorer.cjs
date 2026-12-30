// Run under isolated.cjs with a disposable profile.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const config = JSON.parse(
  fs.readFileSync(process.env.MINICLOUD_HOME + "/config.json"),
);

async function run() {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const page = await browser.newPage();
    page.setDefaultTimeout(9000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const dir = "explorer-" + Date.now();
    const base = config.Path + "/files/" + dir;
    fs.mkdirSync(base);
    fs.writeFileSync(base + "/memo.txt", "sample");
    await page.goto("http://127.0.0.1:" + config.Port);
    await require("./approve.cjs")(page);

    const items = page.locator("#list .item");
    const item = (name) => items.filter({ hasText: name });
    await item(dir).click();
    await item("memo.txt").waitFor();
    const submit = async (name) => {
      await page.fill("#name", name);
      await page.click("#create .primary");
    };
    await page.click("#new");
    await submit("가방");
    await item("가방").waitFor();
    await page.click("#new");
    await submit("가방");
    await page
      .locator("#folderDialog[open] #folderError")
      .filter({ hasText: /\S/ })
      .waitFor();
    assert.equal(await page.inputValue("#name"), "가방");
    await submit("사진");
    await item("사진").waitFor();
    const checks = page.locator("#list .row > input");
    await checks.first().check();
    await checks.last().click({ modifiers: ["Shift"] });
    assert.equal(await page.locator("#list input:checked").count(), 3);
    await page.click("#clearSelection");
    await page.getByRole("button", { name: "memo.txt 즐겨찾기 추가" }).click();
    assert(await page.locator("#details").isHidden());

    const menu = page
      .locator("#list .row")
      .filter({ hasText: "memo.txt" })
      .locator(".rowMenuButton");
    await menu.click();
    await page.locator("#itemActions").waitFor();
    await page.keyboard.press("Escape");
    await page.locator("#itemActions").waitFor({ state: "hidden" });
    assert(await menu.evaluate((el) => el === document.activeElement));
    await item("memo.txt").click();
    await page.click("#edit");
    await page.fill("#filename", "수정 중.txt");
    await menu.click();
    await page.click("#itemDelete");
    await page.click("#yes");
    await page.locator(".drawerFooter output").filter({ hasText: "저장" }).waitFor();
    assert.equal(await page.inputValue("#filename"), "수정 중.txt");
    assert(fs.existsSync(base + "/memo.txt"));
    await page.click("#undoEdit");
    await menu.click();
    await page.click("#itemMove");
    assert(await page.isChecked("#destination #move"));
    await page.locator("#folders button").filter({ hasText: "사진" }).click();
    await page.click("#apply");
    await page.locator("#destination").waitFor({ state: "hidden" });
    await item("memo.txt").waitFor({ state: "hidden" });
    assert(await page.locator("#details").isHidden());
    assert(!fs.existsSync(base + "/memo.txt"));
    assert.equal(fs.readFileSync(base + "/사진/memo.txt", "utf8"), "sample");

    await page.click("#all");
    assert.equal(await page.locator("#list input:checked").count(), 2);
    await page.keyboard.press("Escape");
    assert.equal(await page.locator("#list input:checked").count(), 0);
    await page.click("#tiles");
    await items.first().filter({ hasText: "가방" }).waitFor();
    await page.click(".heading [data-sort=Name]");
    await items.first().filter({ hasText: "사진" }).waitFor();
    assert.deepEqual(errors, []);
    console.log("PASS folder retry / range / favorite / item menu focus and move / Esc / grid sort");
  } finally {
    await browser.close();
  }
}
run().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
