// Exercise WebSockets and Durable Objects with the local Workers runtime.
// No cloud services, real user profile, browser credentials or public listener.
const { spawn, execFileSync } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const path = require("node:path");
const http = require("node:http");
const os = require("node:os");
const readline = require("node:readline");
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const { randomBytes, createHash } = require("node:crypto");
const root = path.resolve(__dirname, "../../../minicloud-signaling-server");
const temp = fs.mkdtempSync(path.join(os.tmpdir(), "minicloud-test-"));
async function run() {
  const { startWorker } = await import(root + "/test/local.mjs");
  let worker = await startWorker();
  const { origin } = worker;
  const hosts = [];
  let browser;
  let leaked = false;
  try {
    const binary = path.join(temp, "minicloud-server");
    execFileSync(
      "go",
      [
        "build",
        "-trimpath",
        "-ldflags",
        "-X main.signalingOrigin=" + origin,
        "-o",
        binary,
        ".",
      ],
      { cwd: path.resolve(__dirname, "..") },
    );
    async function startHost(dir) {
      const local = http.createServer().listen(0, "127.0.0.1");
      await once(local, "listening");
      const Port = local.address().port;
      local.close();
      fs.mkdirSync(dir + "/storage", { recursive: true });
      const child = spawn(binary, [dir], {
        stdio: ["pipe", "pipe", "inherit"],
      });
      hosts.push(child);
      const lines = readline.createInterface({ input: child.stdout });
      lines.on("line", (line) => {
        child.state = JSON.parse(line);
      });
      child.stdin.write(
        JSON.stringify({
          Path: dir + "/storage",
          Port,
          Encrypted: true,
          Signal: origin,
        }) + "\n",
      );
      for (let i = 0; i < 200 && !child.state?.Signaling; i++) {
        if (child.state?.Error) throw Error(child.state.Error);
        await new Promise((resolve) => setTimeout(resolve, 50));
      }
      assert(child.state?.Signaling);
      assert.equal(child.state.WebRTCURL, origin + "/#rtc=" + child.state.Room);
      return child;
    }
    const host = await startHost(temp);
    const second = await startHost(temp + "/second");
    assert.notEqual(host.state.Room, second.state.Room);
    browser = await chromium.launch({ channel: "chrome" });
    const page = await browser.newPage();
    page.setDefaultTimeout(50000);
    page.on("request", (request) => {
      if (new URL(request.url()).pathname.startsWith("/api/")) leaked = true;
    });
    page.on("pageerror", (e) => console.log("page error", e.message));
    page.on("console", (msg) => {
      if (msg.type() === "error") console.log(msg.text().slice(0, 180));
    });
    await page.goto(host.state.WebRTCURL);
    assert.equal(
      await page.evaluate(
        async () =>
          (await minicloudRTC.fetch("/api/storage", { headers: {} })).status,
      ),
      401,
    );
    const pair = async (Action, target = host) => {
      await page.click("#pairButton");
      await page.locator("#pairCode").waitFor();
      const code = await page.textContent("#pairCode");
      for (
        let i = 0;
        !target.state.Pending?.some((p) => p.Code === code) && i < 100;
        i++
      )
        await page.waitForTimeout(50);
      const ID = target.state.Pending.find((p) => p.Code === code).ID;
      target.stdin.write(JSON.stringify({ Action, ID }) + "\n");
    };
    await pair("deny");
    await page.locator("#retryPair").waitFor();
    console.log("PASS WebRTC unauthorized + denial");
    await page.reload();
    await page.check("#remember");
    await pair("approve");
    await page.locator("#app").waitFor();
    await page.locator(".empty").first().waitFor();
    console.log("PASS approval and listing");
    const original = randomBytes(
      Number(process.env.RTC_TEST_MIB || 3) * 1024 * 1024 + 11,
    );
    const chooser = page.waitForEvent("filechooser");
    await page.click("#upload");
    await (
      await chooser
    ).setFiles({
      name: "rtc-sample.bin",
      mimeType: "application/octet-stream",
      buffer: original,
    });
    await page
      .locator(".item")
      .filter({ hasText: "rtc-sample.bin" })
      .first()
      .click();
    const result = page.waitForEvent("download");
    await page.click("#getOne");
    const dl = await result;
    assert.equal(dl.suggestedFilename(), "rtc-sample.bin");
    assert(fs.readFileSync(await dl.path()).equals(original));
    assert(
      !fs.readFileSync(temp + "/storage/files/rtc-sample.bin").equals(original),
    );
    console.log(
      "PASS multi-chunk encrypted upload and streamed browser download",
    );
    async function waitForSignaling(ready) {
      for (
        let i = 0;
        i < 200 && hosts.some((h) => h.state.Signaling !== ready);
        i++
      )
        await page.waitForTimeout(100);
      assert(hosts.every((h) => h.state.Signaling === ready));
    }
    await worker.close();
    await waitForSignaling(false);
    assert.equal(
      await page.evaluate(
        async () =>
          (await fetch(secure.url("archive?item=rtc-sample.bin"))).status,
      ),
      200,
    );
    worker = await startWorker(Number(new URL(origin).port));
    await waitForSignaling(true);
    console.log(
      "PASS signaling outage, existing peer transfer and automatic host reconnect",
    );
    if (process.env.RTC_EMULATOR) {
      const serial = process.env.RTC_EMULATOR;
      assert(/^emulator-\d+$/.test(serial));
      const port = "tcp:" + new URL(origin).port;
      execFileSync("adb", ["-s", serial, "reverse", port, port]);
      try {
        const child = spawn(
          "adb",
          [
            "-s",
            serial,
            "shell",
            "am",
            "instrument",
            "-w",
            "-r",
            "-e",
            "origin",
            host.state.WebRTCURL,
            "-e",
            "digest",
            createHash("sha256").update(original).digest("hex"),
            "org.minicloud.android.test/org.minicloud.android.RTCProbe",
          ],
          { timeout: 110000 },
        );
        const output = readline.createInterface({ input: child.stdout });
        let passed = false;
        for await (const line of output) {
          const code = line.match(/pair=(\d{6})/);
          if (code) {
            for (
              let i = 0;
              !host.state.Pending?.some((p) => p.Code === code[1]) && i < 100;
              i++
            )
              await page.waitForTimeout(50);
            const ID = host.state.Pending.find((p) => p.Code === code[1]).ID;
            host.stdin.write(JSON.stringify({ Action: "approve", ID }) + "\n");
          } else if (line.includes("rtc=passed")) passed = true;
          else console.log(line);
        }
        assert(passed);
        console.log(
          "PASS Android emulator approval, browser file digest and upload/download",
        );
      } finally {
        execFileSync("adb", ["-s", serial, "reverse", "--remove", port]);
      }
    }
    const zip = await page.evaluate(async () => {
      const response = await fetch(secure.url("archive?item=rtc-sample.bin"));
      return Array.from(
        new Uint8Array(await response.arrayBuffer()).slice(0, 4),
      );
    });
    assert.deepEqual(zip, [80, 75, 3, 4]);
    console.log("PASS streamed ZIP");
    // Both links share an origin, but each host must authorize this browser.
    await page.goto(second.state.WebRTCURL);
    await page.locator("#pairButton").waitFor();
    assert.equal(
      await page.evaluate(() => minicloudRTC.room),
      second.state.Room,
    );
    await pair("approve", second);
    await page.locator("#app").waitFor();
    await page.locator(".empty").first().waitFor();
    assert.equal(
      await page.getByText("rtc-sample.bin", { exact: true }).count(),
      0,
    );
    console.log(
      "PASS two hosts, same tab, independent approval and file lists",
    );
    await page.goto(host.state.WebRTCURL);
    await page
      .locator(".item")
      .filter({ hasText: "rtc-sample.bin" })
      .first()
      .waitFor();
    host.stdin.write(
      JSON.stringify({
        Action: "revoke",
        ID: host.state.Devices.find((d) => d.Remember).ID,
      }) + "\n",
    );
    await page.locator("#retryPair").waitFor();
    assert(await page.locator("#app").isHidden());
    assert.equal(leaked, false);
    console.log(
      "PASS remembered reconnect, SSE revocation, no file HTTP requests",
    );
  } finally {
    if (browser) await browser.close();
    for (const child of hosts) child.stdin.end();
    await worker.close();
  }
}
run().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
