// Run with isolated.cjs. Stand in for the Android message port and Keystore.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const { generateKeyPairSync, sign } = require("node:crypto");
const fs = require("node:fs");

async function run() {
  if (!process.send) throw Error("Use node tests/isolated.cjs qr");
  const config = JSON.parse(
    fs.readFileSync(process.env.MINICLOUD_HOME + "/config.json"),
  );
  const url = "http://127.0.0.1:" + config.Port;
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const { publicKey, privateKey } = generateKeyPairSync("ec", {
      namedCurve: "prime256v1",
    });
    const key = publicKey
      .export({ type: "spki", format: "der" })
      .toString("base64");
    const app = await browser.newPage({
      userAgent: "Android MinicloudAndroid/1",
      viewport: { width: 720, height: 780 },
    });
    app.setDefaultTimeout(7000);
    await app.goto(url);
    await app.evaluate((key) => {
      const { port1, port2 } = new MessageChannel();
      window.messages = [];
      port1.onmessage = (e) => messages.push(JSON.parse(e.data));
      window.nativeSend = (data) => port1.postMessage(JSON.stringify(data));
      window.postMessage("minicloud", location.origin, [port2]);
      nativeSend({ type: "init", key });
    }, key);
    const next = async () => {
      await app.waitForFunction(() => messages.length);
      return app.evaluate(() => messages.shift());
    };
    await require("./approve.cjs")(app);
    assert.deepEqual(await next(), { type: "ready", approval: true });

    const page = await browser.newPage();
    page.setDefaultTimeout(7000);
    for (const action of ["deny", "approve"]) {
      await page.goto(url);
      const start = page.waitForResponse((r) =>
        r.url().endsWith("/device/start"),
      );
      await page.click("#pairButton");
      const { ID } = await (await start).json();
      await page.locator("#pairQR").waitFor();
      const ask = (Action, Signature) =>
        app.evaluate((data) => nativeSend(data), {
          type: "qr",
          ID,
          Action,
          Signature,
        });
      await ask("inspect");
      const info = await next();
      assert.equal(info.Code, await page.locator("#pairCode").textContent());
      assert.equal(info.Remember, false);
      const signature = sign(
        "sha256",
        Buffer.from(info.Challenge + "\n" + action),
        privateKey,
      ).toString("base64");
      await ask(action === "approve" ? "deny" : "approve", signature);
      assert.match((await next()).text, /서명/);
      await ask(action, signature);
      assert.match(
        (await next()).text,
        action === "approve" ? /승인했습니다/ : /거절했습니다/,
      );
      await ask(action, signature);
      assert.match((await next()).text, /만료/);
      await page
        .locator(action === "approve" ? "#app" : "#retryPair")
        .waitFor();
    }
    const contents = Buffer.alloc(150000, 42);
    await app
      .locator("input[type=file]")
      .first()
      .setInputFiles({
        name: "fold.txt",
        mimeType: "text/plain",
        buffer: contents,
      });
    await app.locator("#list .item").filter({ hasText: "fold.txt" }).click();
    await app.locator("#details").waitFor();
    assert(
      await app.evaluate(
        () =>
          !document.getElementById("app").inert &&
          document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await app.setViewportSize({ width: 360, height: 760 });
    await app.waitForFunction(() => document.getElementById("app").inert);
    await app.click("#getOne");
    const file = await next();
    assert.equal(file.name, "fold.txt");
    await app.evaluate((path) => nativeSend({ type: "save", path }), file.path);
    const chunks = [];
    for (;;) {
      const part = await next();
      if (part.type === "end") break;
      assert.equal(part.type, "chunk");
      chunks.push(Buffer.from(part.data, "base64"));
      await app.evaluate(() => nativeSend({ type: "next" }));
    }
    assert.deepEqual(Buffer.concat(chunks), contents);
    console.log(
      "PASS QR deny, approval, signature, replay, fold resize, encrypted upload and download",
    );
  } finally {
    await browser.close();
  }
}
run().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
