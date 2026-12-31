// Exercise the real deployable mailbox with an isolated Redis Unix socket.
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
  const { signal } = await import(root + "/lib/mailbox.js");
  const headers = JSON.parse(fs.readFileSync(root + "/vercel.json")).headers[0]
    .headers;
  const socket = temp + "/db";
  const redis = spawn("redis-server", [
    "--port",
    "0",
    "--unixsocket",
    socket,
    "--save",
    "",
    "--dir",
    temp,
  ]);
  const command = async (args) =>
    JSON.parse(
      execFileSync("redis-cli", ["-s", socket, "--json", ...args], {
        encoding: "utf8",
      }),
    );
  let host,
    browser,
    server,
    state,
    leaked = false;
  try {
    for (let i = 0; i < 50 && !fs.existsSync(socket); i++)
      await new Promise((r) => setTimeout(r, 50));
    assert(fs.existsSync(socket));
    server = http
      .createServer(async (req, res) => {
        for (const { key, value } of headers) res.setHeader(key, value);
        const file = req.url === "/" ? "/index.html" : req.url;
        if (file === "/api/signal" && req.method === "POST") {
          let raw = "";
          for await (const chunk of req) raw += chunk;
          const data = JSON.parse(raw);
          if (!state?.Room && data.op !== "take") throw Error("missing Room");
          const [status, payload] = await signal(
            data,
            state?.Room || data.room,
            command,
          );
          res.writeHead(status, { "content-type": "application/json" });
          res.end(JSON.stringify(payload || {}));
          return;
        }
        if (
          !/^\/[a-z.]+$/.test(file) ||
          !fs.existsSync(root + "/public" + file)
        ) {
          leaked = true;
          res.writeHead(404);
          res.end();
          return;
        }
        const types = {
          js: "text/javascript",
          css: "text/css",
          html: "text/html",
          svg: "image/svg+xml",
          webp: "image/webp",
        };
        res.writeHead(200, { "content-type": types[file.split(".").pop()] });
        res.end(fs.readFileSync(root + "/public" + file));
      })
      .listen(0, "127.0.0.1");
    await once(server, "listening");
    const origin = "http://127.0.0.1:" + server.address().port;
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
    const local = http.createServer().listen(0, "127.0.0.1");
    await once(local, "listening");
    const Port = local.address().port;
    local.close();
    fs.mkdirSync(temp + "/storage");
    host = spawn(binary, [temp], { stdio: ["pipe", "pipe", "inherit"] });
    const lines = readline.createInterface({ input: host.stdout });
    lines.on("line", (line) => {
      state = JSON.parse(line);
    });
    host.stdin.write(
      JSON.stringify({
        Path: temp + "/storage",
        Port,
        Encrypted: true,
        Signal: origin,
      }) + "\n",
    );
    await once(lines, "line");
    assert(!state.Error, state.Error);
    assert.equal(state.WebRTCURL, origin + "/#rtc=" + state.Room);
    browser = await chromium.launch({ channel: "chrome" });
    const page = await browser.newPage();
    page.setDefaultTimeout(30000);
    page.on("pageerror", (e) => console.log("page error", e.message));
    page.on("console", (msg) => {
      if (msg.type() === "error") console.log(msg.text().slice(0, 180));
    });
    await page.goto(state.WebRTCURL);
    assert.equal(
      await page.evaluate(
        async () =>
          (await minicloudRTC.fetch("/api/storage", { headers: {} })).status,
      ),
      401,
    );
    const pair = async (Action) => {
      await page.click("#pairButton");
      await page.locator("#pairCode").waitFor();
      const code = await page.textContent("#pairCode");
      for (
        let i = 0;
        !state.Pending?.some((p) => p.Code === code) && i < 100;
        i++
      )
        await page.waitForTimeout(50);
      const ID = state.Pending.find((p) => p.Code === code).ID;
      host.stdin.write(JSON.stringify({ Action, ID }) + "\n");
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
    if (process.env.RTC_EMULATOR) {
      const serial = process.env.RTC_EMULATOR;
      assert(/^emulator-\d+$/.test(serial));
      const port = "tcp:" + server.address().port;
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
            state.WebRTCURL,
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
              !state.Pending?.some((p) => p.Code === code[1]) && i < 100;
              i++
            )
              await page.waitForTimeout(50);
            const ID = state.Pending.find((p) => p.Code === code[1]).ID;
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
    await page.reload();
    await page
      .locator(".item")
      .filter({ hasText: "rtc-sample.bin" })
      .first()
      .waitFor();
    host.stdin.write(
      JSON.stringify({
        Action: "revoke",
        ID: state.Devices.find((d) => d.Remember).ID,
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
    if (host) host.stdin.end();
    server?.close();
    redis.kill();
  }
}
run().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
