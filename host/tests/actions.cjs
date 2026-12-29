// Run only against a disposable, isolated host. All mutations are under a unique test directory.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
async function test() {
  const root = process.env.MINICLOUD_HOME;
  const c = JSON.parse(fs.readFileSync(root + "/config.json"));
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const a = await browser.newPage({ viewport: { width: 1120, height: 760 } }),
      b = await browser.newPage();
    const fatal = [];
    for (const p of [a, b]) {
      p.setDefaultTimeout(8000);
      p.on("pageerror", (e) => fatal.push(e));
      await p.goto(`http://127.0.0.1:${c.Port ?? 47831}/`);
      await require("./approve.cjs")(p);
    }
    const click = (s) => a.locator(s).click();
    const item = (name, p = a) => p.locator(".item").filter({ hasText: name });
    const wait = (name, p = a) => item(name, p).waitFor();
    const check = (name) =>
      a.getByRole("checkbox", { name: name + " 선택", exact: true }).check();
    async function folder(name) {
      await click("#new");
      await a.fill("#name", name);
      await click("#create .primary");
      await wait(name);
    }
    const dir = "work-" + Date.now();
    await folder(dir);
    await wait(dir, b);
    for (const p of [a, b]) await item(dir, p).click();
    await folder("copyhere");
    await folder("movehere");
    const file = (name, body) => ({
      name,
      mimeType: "application/octet-stream",
      buffer: Buffer.from(body),
    });
    const video = await a.evaluate(async () => {
      const canvas = document.createElement("canvas"),
        ctx = canvas.getContext("2d");
      const stream = canvas.captureStream(10);
      const recorder = new MediaRecorder(stream, { mimeType: "video/webm" });
      const data = [];
      recorder.ondataavailable = (e) => data.push(e.data);
      const done = new Promise((resolve) => (recorder.onstop = resolve));
      recorder.start();
      for (let i = 0; i < 5; i++) {
        ctx.fillRect(5 * i, 10, 20, 20);
        await new Promise((resolve) => setTimeout(resolve, 110));
      }
      recorder.stop();
      await done;
      return Array.from(new Uint8Array(await new Blob(data).arrayBuffer()));
    });
    const wav = Buffer.alloc(8044);
    wav.write("RIFF");
    wav.writeUInt32LE(8036, 4);
    wav.write("WAVEfmt ", 8);
    wav.writeUInt32LE(16, 16);
    wav.writeUInt16LE(1, 20);
    wav.writeUInt16LE(1, 22);
    wav.writeUInt32LE(8000, 24);
    wav.writeUInt32LE(8000, 28);
    wav.writeUInt16LE(1, 32);
    wav.writeUInt16LE(8, 34);
    wav.write("data", 36);
    wav.writeUInt32LE(8000, 40);
    wav.fill(128, 44);
    const png = await a.locator("#app .brand").screenshot();
    await a.setInputFiles("#picker", [
      file("first.txt", "hello"),
      file("second.txt", "world"),
      file("brand.png", png),
      file("clip.webm", video),
      file("sound.wav", wav),
    ]);
    await wait("sound.wav", b);
    await wait("sound.wav");
    assert.equal(await a.locator('.job[data-state="완료"]').count(), 5);
    await click("#clear");
    await check("first.txt");
    await check("second.txt");
    const download = a.waitForEvent("download");
    await click("#download");
    const archive = await download;
    assert.equal(archive.suggestedFilename(), "minicloud.zip");
    const zip = fs.readFileSync(await archive.path());
    assert(
      zip.includes(Buffer.from("hello")) && zip.includes(Buffer.from("world")),
    );
    await click("#copy");
    await click("#folders button:has-text('copyhere')");
    await click("#apply");
    await item("copyhere").click();
    await wait("second.txt");
    await wait("first.txt");
    assert.equal(await a.locator(".heading #all").count(), 1);
    await click("#all");
    await click("#delete");
    await click("#yes");
    await a.locator(".empty").waitFor();
    const original = c.Path + "/files/" + dir + "/copyhere/first.txt";
    const ino = fs.statSync(original).ino;
    await a.getByText(/% 남음/).waitFor();
    await click("#trash");
    await wait("first.txt");
    await check("first.txt");
    await click("#restore");
    await item("first.txt").waitFor({ state: "hidden" });
    assert.equal(fs.statSync(original).ino, ino);
    await check("second.txt");
    await click("#purge");
    await click("#yes");
    await item("second.txt").waitFor({ state: "hidden" });
    assert(!fs.existsSync(original.replace("first.txt", "second.txt")));
    await click("#home");
    await item(dir).click();
    await check("second.txt");
    await click("#copy");
    await click("#folders button:has-text('movehere')");
    await click("#move");
    await click("#apply");
    await item("second.txt", b).waitFor({ state: "hidden" });
    await item("first.txt").click();
    assert.equal(await a.locator("dialog#details").count(), 0);
    assert.equal(
      await a
        .locator("#details input:visible, #details textarea:visible")
        .count(),
      0,
    );
    assert.equal(
      await a.locator("#details input[type=file],#replace").count(),
      0,
    );
    assert.equal(await a.locator("#info dd").first().textContent(), ".txt");
    await a
      .locator("#details")
      .evaluate((el) =>
        Promise.all(el.getAnimations().map((animation) => animation.finished)),
      );
    const box = await a.locator("#details").boundingBox();
    assert.equal(box.x + box.width, 1120);
    assert.equal(box.height, 760);
    await a.locator("#content").waitFor();
    await a.setViewportSize({ width: 1440, height: 760 });
    await a.locator("#details").evaluate((el) => {
      new MutationObserver(() => (el.dataset.reopened = "true")).observe(el, {
        attributes: true,
        attributeFilter: ["hidden"],
      });
    });
    await item("brand.png").click();
    await a.locator("#media img").waitFor();
    assert.equal(await a.locator("#displayName").textContent(), "brand.png");
    await item("first.txt").click();
    await a.locator("#content").waitFor();
    assert.equal(
      await a.locator("#details").getAttribute("data-reopened"),
      null,
    );
    await a.setViewportSize({ width: 1120, height: 760 });
    const layout = () =>
      a
        .locator("#details")
        .evaluate((el) =>
          ["#textPreview", "#fileTitle", "#info"].map(
            (id) => el.querySelector(id).getBoundingClientRect().top,
          ),
        );
    const before = await layout();
    assert(!(await a.locator("#tagInput").isVisible()));
    assert(!(await a.locator("#memo").isVisible()));
    await click("#edit");
    assert.deepEqual(await layout(), before);
    const tagInput = a.locator("#tagInput");
    await tagInput.focus();
    const keyboard = await a.context().newCDPSession(a);
    await keyboard.send("Input.imeSetComposition", {
      text: "가", selectionStart: 1, selectionEnd: 1,
    });
    await keyboard.send("Input.insertText", { text: "가," });
    await a.getByRole("button", { name: "가 카테고리 삭제" }).waitFor();
    await keyboard.send("Input.imeSetComposition", {
      text: "나,", selectionStart: 2, selectionEnd: 2,
    });
    await a.getByRole("button", { name: "나 카테고리 삭제" }).waitFor();
    assert.equal(await tagInput.inputValue(), "");
    await keyboard.detach();
    const [field, title, memoField, tagList] = await a.locator("#details").evaluate((drawer) =>
      ["#tagInput", "#fileTitle", "#memo", "#tagList"].map((selector) =>
        drawer.querySelector(selector).getBoundingClientRect().toJSON(),
      ),
    );
    assert(tagList.y > field.y);
    assert.equal(field.x, title.x);
    assert.equal(field.width, title.width);
    assert.equal(memoField.x, title.x);
    assert.equal(memoField.width, title.width);
    await a.fill("#memo", "업무 메모\n두 번째 줄");
    await click("#saveEdit");
    await a.locator("#memoDisplay").waitFor();
    assert.equal(await a.locator("#memoDisplay").textContent(), "업무 메모\n두 번째 줄");
    assert(!(await tagInput.isVisible()));
    assert(!(await a.getByRole("button", { name: "가 카테고리 삭제" }).isVisible()));
    await click("#edit");
    await a.fill("#filename", "discard.txt");
    await a.fill("#memo", "저장하지 않을 메모");
    await click("#undoEdit");
    assert.equal(await a.locator("#displayName").textContent(), "first.txt");
    assert.equal(await a.locator("#memoDisplay").textContent(), "업무 메모\n두 번째 줄");
    await click("#edit");
    await a.fill("#filename", "renamed.txt");
    await click("#saveEdit");
    await wait("renamed.txt", b);
    await item("renamed.txt").click();
    await a.locator("#memoDisplay").waitFor();
    assert.equal(await a.locator("#memoDisplay").textContent(), "업무 메모\n두 번째 줄");
    await click("#edit");
    await a.fill("#editor", "edited");
    await click("#saveEdit");
    await click("#yes");
    await a.locator("#details").waitFor({ state: "hidden" });
    await item("renamed.txt").click();
    await click("#edit");
    await a.waitForFunction(
      () => document.querySelector("#editor").value === "edited",
    );
    await click("#closeDetails");
    await item("renamed.txt").dragTo(item("copyhere"));
    await item("renamed.txt", b).waitFor({ state: "hidden" });
    for (const name of ["brand.png", "clip.webm", "sound.wav"]) {
      await item(name).click();
      await a.waitForFunction(() => {
        const m = document.querySelector("#media :is(img,video,audio)");
        return m && (m.naturalWidth > 0 || m.readyState >= 1);
      });
      await click("#closeDetails");
    }
    await item("brand.png").click();
    await click("#removeOne");
    await click("#yes");
    await item("brand.png", b).waitFor({ state: "hidden" });
    await folder("archive");
    await click("#tiles");
    await check("copyhere");
    await check("sound.wav");
    await click("#copy");
    assert(
      await a.locator("#folders button:has-text('copyhere')").isDisabled(),
    );
    await click("#folders button:has-text('archive')");
    await click("#apply");
    await item("archive").click();
    await wait("copyhere");
    await wait("sound.wav");
    await click("#all");
    assert.equal(await a.locator("#list input:checked").count(), 2);
    const bundle = a.waitForEvent("download");
    await click("#download");
    const bytes = fs.readFileSync(await (await bundle).path());
    assert(bytes.includes(Buffer.from("copyhere/renamed.txt")));
    assert(bytes.includes(Buffer.from("edited")));
    await click("#delete");
    assert((await a.locator("#warning").textContent()).includes("하위 폴더"));
    await click("#yes");
    await a.locator(".empty").waitFor();
    await a.locator("#crumbs button").last().click();
    await click("#rows");
    await item("copyhere").dragTo(item("movehere"));
    await item("copyhere", b).waitFor({ state: "hidden" });
    await check("archive");
    const single = a.waitForEvent("download");
    await click("#download");
    assert.equal((await single).suggestedFilename(), "minicloud.zip");
    assert.deepEqual(fatal, []);
    console.log(
      "PASS SSE / batch / archive / copy / move / drag / rename / edit / delete / media",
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
