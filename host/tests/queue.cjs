// Disposable browser test. Limit one browser's bandwidth to exercise both cancel paths.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
async function test() {
  const root = process.env.MINICLOUD_HOME;
  const c = JSON.parse(fs.readFileSync(root + "/config.json"));
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const a = await browser.newPage({ viewport: { width: 1180, height: 760 } }),
      b = await browser.newPage();
    for (const p of [a, b]) {
      p.setDefaultTimeout(12000);
      await p.goto(`http://127.0.0.1:${c.Port ?? 47831}/`);
      await require("./approve.cjs")(p);
      await p.locator("#connection").getByText("호스트 연결됨").waitFor();
    }
    const client = await a.context().newCDPSession(a);
    await client.send("Network.enable");
    await client.send("Network.emulateNetworkConditions", {
      offline: false,
      latency: 10,
      downloadThroughput: 1000000,
      uploadThroughput: 350000,
    });
    const prefix = Date.now() + "-";
    const file = (name, n = 100) => ({
      name: prefix + name,
      mimeType: "application/octet-stream",
      buffer: Buffer.alloc(n, 17),
    });
    await a.setInputFiles("#picker", [
      file("video.mp4", 5000000),
      file("stop.txt"),
      file("after.txt"),
    ]);
    await a.waitForFunction(
      () => document.querySelector(".job progress")?.value >= 5,
    );
    await b.setInputFiles("#picker", [file("other.txt")]);
    await b.locator(".job").waitFor();
    for (const page of [a, b]) {
      await page.locator("#uploadNotice").waitFor();
      await page.locator("#fold").click();
      const warning = new Promise((resolve) => {
        page.once("dialog", async (dialog) => {
          await dialog.dismiss();
          resolve(dialog.type());
        });
      });
      const session = await page.context().newCDPSession(page);
      await session.send("Page.close");
      assert.equal(await warning, "beforeunload");
      await session.detach();
      await page.locator("#fold").click();
    }
    await a.locator(".job").nth(1).locator("button").click();
    await a.locator(".job").nth(1).getByText("중지됨").waitFor();
    assert.equal(await b.locator(".job").getAttribute("data-state"), "대기 중");
    if (process.env.SNAPSHOT)
      await a.screenshot({ path: process.env.SNAPSHOT });
    await a.locator(".job").first().locator("button").click();
    await a.locator(".job").first().getByText("중지됨").waitFor();
    await a.locator('.job[data-state="완료"]').waitFor();
    await b.locator('.job[data-state="완료"]').waitFor();
    await a
      .locator("#list")
      .getByText(prefix + "other.txt")
      .waitFor();
    for (const page of [a, b]) {
      assert(await page.locator("#uploadNotice").isHidden());
      assert(await page.evaluate(() =>
        window.dispatchEvent(new Event("beforeunload", { cancelable: true })),
      ));
    }
    const files = fs.readdirSync(c.Path + "/files");
    assert.deepEqual(files.filter((x) => x.startsWith(prefix)).sort(), [
      prefix + "after.txt",
      prefix + "other.txt",
    ]);
    assert(!files.some((x) => x.startsWith(".upload-")));
    await a.locator("#clear").click();
    assert.equal(await a.locator(".job").count(), 2);
    console.log(
      "PASS queue / active and waiting cancellation / two browser clients",
      c.Encrypted,
    );
  } finally {
    await browser.close();
  }
}
test().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
