// Run through isolated.cjs with a disposable store.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const config = JSON.parse(
  fs.readFileSync(process.env.MINICLOUD_HOME + "/config.json"),
);

async function run() {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const page = await browser.newPage({
      viewport: { width: 375, height: 760 },
      isMobile: true,
      hasTouch: true,
    });
    page.setDefaultTimeout(9000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.goto("http://127.0.0.1:" + config.Port);
    await require("./approve.cjs")(page);
    const files = config.Path + "/files/";
    fs.mkdirSync(files + "여행 사진");
    for (const name of [
      "여름 휴가 계획.pdf",
      "한강 노을.jpg",
      "기록.mp4",
      "녹음.m4a",
      "긴 파일명".repeat(15) + ".txt",
    ])
      fs.writeFileSync(files + name, "sample");
    const tap = (selector) => page.locator(selector).tap();
    const fits = async () => {
      const controls = await page
        .locator(".heading > :visible")
        .evaluateAll((els) =>
          els.map((el) => el.getBoundingClientRect().toJSON()),
        );
      assert.equal(controls.length, 5);
      assert.equal(
        controls[0].y + controls[0].height / 2,
        controls[1].y + controls[1].height / 2,
      );
      for (let i = 1; i < controls.length; i++)
        assert(controls[i - 1].right <= controls[i].left);
      assert(
        await page.evaluate(
          () =>
            document.documentElement.scrollWidth <= innerWidth &&
            [
              ...document.querySelectorAll("#list .row, dialog[open], #bulk"),
            ].every((el) => el.scrollWidth <= el.clientWidth),
        ),
      );
    };
    await page.getByText("한강 노을.jpg", { exact: true }).waitFor();
    for (const width of [375, 320, 430, 768]) {
      await page.setViewportSize({ width, height: 760 });
      await fits();
      await tap("#tiles");
      await fits();
      await tap("#rows");
      const tools = page.locator(".tools");
      const right = await tools.evaluate(
        (el) => el.getBoundingClientRect().right,
      );
      await tap("#all");
      assert.equal(
        await tools.evaluate((el) => el.getBoundingClientRect().right),
        right,
      );
      await page.locator("#download").waitFor();
      await fits();
      await tap("#clearSelection");
      await tap("#more");
      await page.locator("#trash").waitFor();
      await fits();
      await tap("#moreMenu [data-close]");
    }
    await tap("#new");
    await page.fill("#name", "새 여행");
    await tap("#create .primary");
    await page.getByText("새 여행", { exact: true }).tap();
    await page.locator(".empty").waitFor();
    await tap("#home");
    await tap("#more");
    await tap('[data-kind="image"]');
    await page.locator("#list small").first().waitFor();
    assert(await page.locator("#moreMenu").isHidden());
    await tap("#list .rowTools button:first-child");
    await tap("#favorites");
    await page.locator("#favorites.active").waitFor();
    await page.getByText("한강 노을.jpg").first().waitFor();
    const noSorting = async () => {
      assert(await page.locator("#searchSummary").isHidden());
      assert.equal(await page.locator(".heading [data-sort]:visible").count(), 0);
      assert(await page.locator(".heading label").isVisible());
    };
    await noSorting();
    await tap("#recent");
    await noSorting();
    await tap("#more");
    await tap("#trash");
    await noSorting();
    await page.setViewportSize({ width: 1024, height: 760 });
    for (const selector of ["#categoryNav", "#recent", "#favorites", "[data-kind=image]"]) {
      await tap(selector);
      await noSorting();
    }
    await tap("aside #home");
    await page.locator("header #upload:enabled").waitFor();
    assert.equal(await page.locator(".heading [data-sort]:visible").count(), 3);
    assert(await page.locator("#bulk").isHidden());
    await tap("#all");
    await page.locator(".bar #download:enabled").waitFor();
    assert.deepEqual(errors, []);
    console.log(
      "PASS mobile navigation, selection, grid, folders and desktop resize",
    );
  } finally {
    await browser.close();
  }
}
run().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
