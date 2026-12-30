// Disposable profile only. Exercise external changes, pagination and navigation.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const root = process.env.MINICLOUD_HOME;
const config = JSON.parse(fs.readFileSync(root + "/config.json"));
async function run() {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const page = await browser.newPage({
      viewport: { width: 1120, height: 750 },
    });
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    page.setDefaultTimeout(9000);
    await page.goto("http://127.0.0.1:" + config.Port);
    await require("./approve.cjs")(page);
    const dir = "여행" + Date.now(),
      base = config.Path + "/files/" + dir;
    fs.mkdirSync(base);
    for (let i = 0; i < 57; i++)
      fs.writeFileSync(
        base + "/제주_" + String(i).padStart(2, "0") + "_정산.pdf",
        "test",
      );
    const el = (id) => page.locator("#" + id);
    await page.locator(".item").filter({ hasText: dir }).first().waitFor();
    await page.keyboard.press("Control+k");
    await el("search").fill(dir + " ㅈㅈ 정산");
    await page.getByText("검색 결과 57개", { exact: true }).waitFor();
    assert.equal(await page.locator("#list .item").count(), 50);
    await el("filterButton").click();
    await el("filterDialog").waitFor();
    await el("extension").fill("jpg");
    await page.waitForTimeout(300);
    assert.equal(await page.locator("#list .item").count(), 50);
    await page.keyboard.press("Escape");
    await el("filterButton").click();
    assert.equal(await el("extension").inputValue(), "");
    await el("extension").fill("PDF");
    assert.equal(await el("sizeUnit").inputValue(), "MB");
    await el("sizeMin").fill("4");
    for (const max of ["", "4", "3"]) {
      await el("sizeMax").fill(max);
      await el("applyFilters").click();
      assert(await el("filterDialog").isVisible());
      assert(await el("sizeMax").evaluate(input => !input.validity.valid));
    }
    await el("sizeMax").fill("5");
    await el("sizeUnit").selectOption("B");
    await el("applyFilters").click();
    await el("filterDialog").waitFor({ state: "hidden" });
    await el("order").selectOption("NameAsc");
    await el("nextPage").click();
    await page.getByText("2 / 2", { exact: true }).waitFor();
    assert.equal(await page.locator("#list .item").count(), 7);
    await page
      .locator(".rowTools button[title='즐겨찾기 추가']")
      .first()
      .click();
    await page
      .locator(".rowTools button[title='원본 폴더 열기']")
      .first()
      .click();
    await el("backResults").click();
    await page.getByText("2 / 2", { exact: true }).waitFor();
    await el("filterButton").click();
    assert.equal(await el("extension").inputValue(), "PDF");
    assert.equal(await el("sizeMin").inputValue(), "4");
    assert.equal(await el("sizeMax").inputValue(), "5");
    assert.equal(await el("sizeUnit").inputValue(), "B");
    await el("sizeMax").fill("1");
    await page.getByRole("button", { name: "해제", exact: true }).click();
    assert(await el("filterDialog").isHidden());
    assert.equal(await el("search").inputValue(), dir + " ㅈㅈ 정산");
    await page.getByText("1 / 2", { exact: true }).waitFor();
    await el("filterButton").click();
    assert.equal(await el("sizeMin").inputValue(), "");
    assert.equal(await el("sizeMax").inputValue(), "");
    assert.equal(await el("sizeUnit").inputValue(), "MB");
    assert.equal(await el("extension").inputValue(), "");
    await el("cancelFilters").click();
    await el("filterButton").click();
    await el("extension").fill("pdf");
    await el("applyFilters").click();
    await el("searchScope").filter({ hasText: "pdf" }).waitFor();
    await el("resetResults").click();
    assert(await el("resetResults").isHidden());
    assert.equal(await el("search").inputValue(), dir + " ㅈㅈ 정산");
    await el("favorites").click();
    await page
      .locator(".rowTools button[title='즐겨찾기 해제']")
      .first()
      .waitFor();
    await el("home").click();
    await page.setViewportSize({ width: 375, height: 760 });
    await el("search").fill(dir + " ㅈㅈ");
    await page.getByText("검색 결과 57개", { exact: true }).waitFor();
    await el("filterButton").click();
    await el("sizeUnit").selectOption("KB");
    await el("sizeMin").fill("0.5");
    await el("sizeMax").fill("2");
    const pending = page.waitForRequest(r => r.url().includes("min=512&max=2048"));
    await el("applyFilters").click();
    await pending;
    await page.getByText("검색 결과가 없습니다").waitFor();
    await el("filterButton").click();
    await el("clearFilters").click();
    assert(await el("filterDialog").isHidden());
    await page.getByText("검색 결과 57개", { exact: true }).waitFor();
    await el("filterButton").click();
    await el("scope").selectOption("direct");
    await el("applyFilters").click();
    await page.getByText("검색 결과가 없습니다").waitFor();
    await el("filterButton").click();
    await el("scope").selectOption("pick");
    await el("scopeFolders").getByText(dir).click();
    await el("useScope").click();
    assert.equal(await el("filterDialog").isVisible(), true);
    await el("period").selectOption("custom");
    assert(
      await el("filterDialog").evaluate((d) => d.scrollWidth <= d.clientWidth),
    );
    await el("period").selectOption("");
    await el("applyFilters").click();
    await page.getByText("검색 결과 57개", { exact: true }).waitFor();
    assert.equal(await page.evaluate(() => document.body.scrollWidth), 375);
    await el("filterButton").click();
    await el("clearFilters").click();
    assert(await el("filterDialog").isHidden());
    await page.locator("#filterButton:not(.active)").waitFor();
    await el("exitSearch").click();
    assert.deepEqual(errors, []);
    console.log(
      "PASS mobile scope / filters / Hangul / stars / back / paging / Finder",
    );
  } finally {
    await browser.close();
  }
}
run().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
