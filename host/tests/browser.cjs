// Run against an isolated, disposable app profile only.
const { chromium } = require("playwright");
const fs = require("node:fs");
const assert = require("node:assert/strict");
const { randomBytes } = require("node:crypto");
async function run() {
  const root = process.env.MINICLOUD_HOME;
  const c = JSON.parse(fs.readFileSync(root + "/config.json"));
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const page = await browser.newPage();
    page.setDefaultTimeout(6500);
    page.on("pageerror", (err) => {
      throw err;
    });
    await page.goto(`http://127.0.0.1:${c.Port ?? 47831}/`);
    await require("./approve.cjs")(page);
    const el = (id) => page.locator("#" + id);
    assert.equal(await page.locator("input[type=password]").count(), 0);
    await el("app").waitFor();
    const name = "sample-한글.dat",
      folder = "테스트";
    const original = root + "/original.bin";
    if (!fs.existsSync(original)) {
      fs.writeFileSync(original, randomBytes(2 * 1024 * 1024 + 7));
      await el("new").click();
      await el("name").fill(folder);
      await el("create").locator(".primary").click();
      await page.getByRole("button", { name: folder, exact: true }).click();
      await page.locator(".empty").waitFor();
      const choose = page.waitForEvent("filechooser");
      await el("upload").click();
      await (
        await choose
      ).setFiles({
        name,
        mimeType: "application/octet-stream",
        buffer: fs.readFileSync(original),
      });
      await el("list").getByText(name, { exact: true }).waitFor();
      await el("clear").click();
      await el("crumbs").locator("button").click();
    }
    await page.setViewportSize({ width: 375, height: 760 });
    await el("search").fill("SAMPLE");
    await page.locator("#list small").waitFor();
    assert.equal(
      await page.locator("body").evaluate((n) => n.scrollWidth),
      375,
    );
    await page.locator(".item").filter({ hasText: name }).click();
    const [result] = await Promise.all([
      page.waitForEvent("download"),
      el("getOne").click(),
    ]);
    assert.equal(result.suggestedFilename(), name);
    const data = fs.readFileSync(original);
    assert.deepEqual(fs.readFileSync(await result.path()), data);
    const disk = fs.readFileSync(c.Path + "/files/" + folder + "/" + name);
    assert.equal(disk.equals(data), !c.Encrypted);
    if (c.Encrypted) {
      assert.ok(!disk.includes(data.subarray(0, 128)));
      assert.ok(disk.toString("ascii", 0, 21).startsWith("age-encryption.org"));
    }
    assert.equal((await page.context().cookies()).length, 0);
    console.log(
      "PASS browser round trip, mobile search, disk and device session. Encrypted =",
      c.Encrypted,
    );
  } finally {
    await browser.close();
  }
}
run().catch((e) => {
  console.error(e.message.slice(0, 450));
  process.exitCode = 1;
});
