// Run only under isolated.cjs. No test-only endpoint exists in the service.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const { once } = require("node:events");
async function run() {
  if (!process.send) throw Error("Use node tests/isolated.cjs access");
  const root = process.env.MINICLOUD_HOME;
  const config = JSON.parse(fs.readFileSync(root + "/config.json"));
  const url = "http://127.0.0.1:" + config.Port;
  for (const route of [
    "files",
    "search",
    "storage",
    "trash",
    "categories",
    "events",
    "preview?path=a",
    "download?path=a",
    "archive?item=a",
  ]) {
    assert.equal((await fetch(url + "/api/" + route)).status, 401);
  }
  assert.equal(
    (
      await fetch(url + "/api/folder?name=denied", {
        method: "POST",
        headers: { "X-Minicloud": "1" },
      })
    ).status,
    401,
  );
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const page = await browser.newPage();
    page.setDefaultTimeout(10000);
    await page.goto(url);
    await page.click("#pairButton");
    await page.locator("#pairCode").waitFor();
    process.send({
      code: await page.locator("#pairCode").textContent(),
      deny: true,
    });
    await page.locator("#retryPair").waitFor();
    assert(await page.locator("#app").isHidden());
    await page.reload();
    await page.check("#remember");
    await require("./approve.cjs")(page);
    await page.locator("#connection").getByText("호스트 연결됨").waitFor();
    // A force reload can bypass the active worker even on a remembered device.
    await page.addInitScript(() => {
      window.pairShown = false;
      new MutationObserver(() => {
        if (document.getElementById("pair")?.hidden === false)
          window.pairShown = true;
      }).observe(document, {
        childList: true,
        subtree: true,
        attributeFilter: ["hidden"],
      });
    });
    const cdp = await page.context().newCDPSession(page);
    for (const ignoreCache of [false, true]) {
      await Promise.all([
        page.waitForEvent("load"),
        cdp.send("Page.reload", { ignoreCache }),
      ]);
      await page.locator("#app").waitFor();
      assert.equal(await page.evaluate(() => window.pairShown), false);
      assert(await page.locator("#connecting").isHidden());
      assert(await page.evaluate(() => !!navigator.serviceWorker.controller));
    }
    const upload = page.waitForRequest((r) => r.url().includes("/api/upload?"));
    const marker = Buffer.from(
      "minicloud private upload body sample".repeat(2000),
    );
    await page.setInputFiles("#picker", {
      name: "verify.txt",
      mimeType: "text/plain",
      buffer: marker,
    });
    const req = await upload;
    assert(!req.postDataBuffer().includes(marker.subarray(0, 48)));
    assert(
      req
        .postDataBuffer()
        .toString("ascii", 0, 21)
        .startsWith("age-encryption.org"),
    );
    await page.locator(".item").filter({ hasText: "verify.txt" }).waitFor();
    const replay = await fetch(req.url(), {
      method: "POST",
      headers: {
        "X-Minicloud": "1",
        Authorization: req.headers().authorization,
      },
      body: req.postDataBuffer(),
    });
    assert.equal(replay.status, 401);
    const wire = page.waitForResponse((res) =>
      res.url().includes("/api/preview?"),
    );
    await page.locator(".item").filter({ hasText: "verify.txt" }).click();
    const res = await wire;
    assert.equal(res.headers()["x-minicloud-sealed"], "age");
    assert(!(await res.body()).includes(marker.subarray(0, 48)));
    await page.locator("#content").waitFor();
    assert.equal(
      await page.locator("#content").textContent(),
      marker.toString(),
    );
    await page.goto("about:blank");
    process.send({ restart: true });
    await once(process, "message");
    await page.goto(url);
    await page.locator(".item").filter({ hasText: "verify.txt" }).waitFor();
    process.send({ revoke: true });
    await page.locator("#retryPair").waitFor();
    assert(await page.locator("#app").isHidden());
    assert((await page.locator("#pairText").textContent()).includes("해제"));
    console.log(
      "PASS unauthorized / denial / remembered restart / sealed bodies / replay rejection / revocation",
    );
  } finally {
    await browser.close();
  }
}
run().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
