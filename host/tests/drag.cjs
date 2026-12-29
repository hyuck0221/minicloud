// Run under isolated.cjs with a disposable profile.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const config = JSON.parse(
  fs.readFileSync(process.env.MINICLOUD_HOME + "/config.json"),
);

async function run() {
  const browser = await chromium.launch(
    process.env.TEST_BROWSER_PATH
      ? { executablePath: process.env.TEST_BROWSER_PATH }
      : { channel: "chrome" },
  );
  try {
    const page = await browser.newPage({
      viewport: { width: 1060, height: 640 },
    });
    page.setDefaultTimeout(8000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.goto("http://127.0.0.1:" + config.Port);
    await require("./approve.cjs")(page);
    await page.evaluate(() => {
      window.nativeDrags = 0;
      document.addEventListener("dragstart", () => window.nativeDrags++, true);
    });
    const root = config.Path + "/files/";
    fs.mkdirSync(root + "보관함");
    fs.mkdirSync(root + "여행");
    fs.writeFileSync(root + "일정표.pdf", "sample");
    fs.writeFileSync(root + "예약 내역.txt", "sample");
    const item = (name) => page.locator(".item").filter({ hasText: name });
    const preview = page.locator("#dragPreview");
    const begin = async (src, dest) => {
      await item(src).hover();
      await page.mouse.down();
      await item(dest).hover({ steps: 10 });
      await item(dest).hover();
      await preview.waitFor();
    };
    await item("일정표.pdf").waitFor();
    const tableY = async () => (await page.locator("#list").boundingBox()).y;
    const y = await tableY();
    await begin("보관함", "여행");
    await item("보관함").hover();
    await item("보관함").hover({ position: { x: 25, y: 20 } });
    await page.locator("#list .blocked").waitFor();
    await page.mouse.up();
    await page.locator("#error").waitFor();
    assert.equal(await tableY(), y);
    await page.click("#dismissError");
    await begin("일정표.pdf", "여행");
    await page.keyboard.press("Escape");
    await page.mouse.up();
    await preview.waitFor({ state: "hidden" });
    assert.equal(
      await page.locator("#list :is(.moving,.target,.blocked)").count(),
      0,
    );
    for (const name of ["일정표.pdf", "예약 내역.txt"])
      await page.getByRole("checkbox", { name: name + " 선택" }).check();
    await begin("일정표.pdf", "보관함");
    assert.equal(await page.locator("#dragCount").textContent(), "2");
    assert.equal(await page.locator(".moving").count(), 2);
    await page.locator(".target").waitFor();
    await page.mouse.up();
    await item("일정표.pdf").waitFor({ state: "hidden" });
    assert(fs.existsSync(root + "보관함/예약 내역.txt"));
    assert(fs.existsSync(root + "보관함/일정표.pdf"));
    await page.click("#tiles");
    await begin("보관함", "여행");
    await page.mouse.up();
    await item("보관함").waitFor({ state: "hidden" });
    assert(fs.existsSync(root + "여행/보관함/일정표.pdf"));
    // Open an ancestor, then a sibling and its child without releasing.
    fs.mkdirSync(root + "정리/완료", { recursive: true });
    await item("정리").waitFor();
    await item("여행").click();
    await item("보관함").click();
    await page.click("#rows");
    const source = root + "여행/보관함/일정표.pdf";
    const home = page.locator("#crumbs button").first();
    await item("일정표.pdf").hover();
    await page.mouse.down();
    await home.hover({ steps: 8 });
    await page.locator("#crumbs .opening").waitFor();
    await item("정리").waitFor();
    await preview.waitFor();
    assert(fs.existsSync(source));
    await item("정리").hover();
    await item("완료").waitFor();
    await item("완료").hover();
    await page.locator(".empty").waitFor();
    assert(fs.existsSync(source));
    await page.locator(".empty").hover();
    await page.mouse.up();
    await item("일정표.pdf").waitFor();
    assert(!fs.existsSync(source));
    assert(fs.existsSync(root + "정리/완료/일정표.pdf"));

    // Hover navigation alone never moves the file, including on Escape.
    await item("일정표.pdf").hover();
    await page.mouse.down();
    await home.hover({ steps: 8 });
    await item("여행").waitFor();
    await page.keyboard.press("Escape");
    await page.mouse.up();
    await preview.waitFor({ state: "hidden" });
    assert(fs.existsSync(root + "정리/완료/일정표.pdf"));
    // A direct drop onto the parent breadcrumb should not wait for navigation.
    await item("정리").click();
    await item("완료").click();
    await item("일정표.pdf").dragTo(page.locator("#crumbs button").last());
    await item("일정표.pdf").waitFor({ state: "hidden" });
    assert(fs.existsSync(root + "정리/일정표.pdf"));
    await home.click();
    await item("여행").waitFor();
    assert.equal(await page.evaluate(() => window.nativeDrags), 0);
    const dataTransfer = await page.evaluateHandle(() => {
      const data = new DataTransfer();
      data.items.add(new File(["upload"], "외부 파일.txt"));
      return data;
    });
    await page.dispatchEvent("#list", "dragover", { dataTransfer });
    await page.locator("main.dragging").waitFor();
    await page.dispatchEvent("#list", "drop", { dataTransfer });
    await item("외부 파일.txt").waitFor();
    assert.equal(await page.locator("main.dragging").count(), 0);
    assert.deepEqual(errors, []);
    console.log(
      "PASS table stability / invalid drop / cancel / multi-file and grid move / hover navigation / breadcrumb drop / external upload",
    );
  } finally {
    await browser.close();
  }
}
run().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
