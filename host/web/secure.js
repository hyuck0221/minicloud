// The page owns session keys. A worker asks the originating tab for one
// signed GET at a time, so media and downloads can stream with backpressure.
const secure = (() => {
  const bytes = (s) => new TextEncoder().encode(s);
  const encode = (raw) => btoa(String.fromCharCode(...new Uint8Array(raw)));
  const decode = (s) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
  const cryptoAPI = self.crypto.subtle;
  const signing = { name: "ECDSA", hash: "SHA-256" };
  const curve = { name: "ECDSA", namedCurve: "P-256" };
  const derive = async (base, info, salt = new Uint8Array(), length = 256) =>
    cryptoAPI.deriveBits(
      { name: "HKDF", hash: "SHA-256", info: bytes(info), salt },
      base,
      length,
    );
  const hkdf = (raw) =>
    cryptoAPI.importKey("raw", raw, "HKDF", false, ["deriveBits"]);
  let session, prefix, proof;
  const el = (id) => document.getElementById(id);
  async function unseal(res, password) {
    if (!res.ok) return res;
    if (res.headers.get("X-Minicloud-Sealed") !== "age")
      throw Error("암호화되지 않은 응답입니다.");
    const d = new MiniAge.Decrypter();
    d.addPassphrase(password);
    const stream = await d.decrypt(res.body);
    const headers = new Headers(res.headers);
    headers.delete("Content-Length");
    headers.delete("Content-Encoding");
    if (headers.has("X-Original-Length"))
      headers.set("Content-Length", headers.get("X-Original-Length"));
    headers.set(
      "Content-Type",
      headers.get("X-Original-Type") || "application/octet-stream",
    );
    const range = headers.get("X-Original-Range");
    if (range) headers.set("Content-Range", range);
    return new Response(stream, { status: range ? 206 : res.status, headers });
  }
  if (typeof document === "undefined") {
    importScripts("/age.js");
    self.oninstall = (event) => event.waitUntil(self.skipWaiting());
    self.onactivate = (event) => event.waitUntil(self.clients.claim());
    self.onmessage = (event) => {
      if (event.data === "claim") event.waitUntil(self.clients.claim());
      if (event.data === "id") event.ports[0]?.postMessage(event.source.id);
    };
    self.onfetch = (event) => {
      const url = new URL(event.request.url);
      if (
        url.origin !== location.origin ||
        !url.pathname.startsWith("/stream/")
      )
        return;
      event.respondWith(
        (async () => {
          const [, , id, token, action] = url.pathname.split("/");
          if (!["download", "preview", "archive"].includes(action))
            return Response.error();
          const page = await self.clients.get(id);
          if (!page) return Response.error();
          const ch = new MessageChannel();
          const range = event.request.headers.get("Range") || "";
          const path = "/api/" + action + url.search;
          const grant = await new Promise((resolve) => {
            const timeout = setTimeout(() => resolve(null), 10000);
            ch.port1.onmessage = (e) => {
              clearTimeout(timeout);
              resolve(e.data);
            };
            page.postMessage({ token, path, range }, [ch.port2]);
          });
          if (!grant) return Response.error();
          const res = await fetch(path, {
            headers: grant.headers,
            signal: event.request.signal,
            redirect: "error",
          });
          return unseal(res, grant.password);
        })(),
      );
    };
    return;
  }

  async function authorize(path, method, range = "") {
    if (!session) throw Error("연결이 종료되었습니다.");
    const { id, mac, base } = session;
    const now = String(Math.floor(Date.now() / 1000)),
      nonce = crypto.randomUUID();
    const u = new URL(path, location.origin);
    const message = [id, now, nonce, method, u.pathname + u.search, range].join(
      "\n",
    );
    const signature = encode(await cryptoAPI.sign("HMAC", mac, bytes(message)));
    const headers = {
      Authorization: ["Mini", id, now, nonce, signature].join(" "),
      "X-Minicloud": "1",
    };
    if (range) headers.Range = range;
    const keys = await derive(
      base,
      "minicloud/body/" + message,
      undefined,
      512,
    );
    return {
      headers,
      upload: encode(keys.slice(0, 32)),
      password: encode(keys.slice(32)),
    };
  }
  function end() {
    if (!session) return;
    session = null;
    // Clear in-memory previews, pending jobs and any open editor on revocation.
    // Reloading also lets a remembered browser negotiate a fresh session after a restart.
    location.reload();
  }
  async function request(path, body, signal) {
    const method = body === undefined ? "GET" : "POST";
    const { headers, password, upload } = await authorize(path, method);
    if (method === "POST") {
      const e = new MiniAge.Encrypter();
      e.setPassphrase(upload);
      e.setScryptWorkFactor(10);
      body = await e.encrypt(body);
    }
    const res = await fetch(path, {
      method,
      headers,
      body,
      signal,
      redirect: "error",
    });
    if (res.status === 401) end();
    if (
      (res.status !== 200 && res.status !== 206) ||
      path === "/api/events" ||
      path.startsWith("/api/turn?")
    )
      return res;
    return unseal(res, password);
  }
  async function remember(value) {
    const db = await new Promise((resolve, reject) => {
      const op = indexedDB.open("minicloud-device", 1);
      op.onupgradeneeded = () => op.result.createObjectStore("identity");
      op.onsuccess = () => resolve(op.result);
      op.onerror = () => reject(op.error);
    });
    try {
      return await new Promise((resolve, reject) => {
        const tx = db.transaction(
          "identity",
          value === undefined ? "readonly" : "readwrite",
        );
        const store = tx.objectStore("identity");
        const op =
          value === undefined
            ? store.get("key")
            : value === null
              ? store.delete("key")
              : store.put(value, "key");
        tx.oncomplete = () => resolve(op.result);
        tx.onabort = () => reject(tx.error);
      });
    } finally {
      db.close();
    }
  }
  async function device(action, data) {
    const res = await fetch("/api/device/" + action, {
      method: "POST",
      headers: { "X-Minicloud": "1" },
      body: JSON.stringify(data),
      redirect: "error",
    });
    if (!res.ok) throw Error(await res.text());
    return res;
  }
  function showScreen(id) {
    for (const screen of ["connecting", "pair", "app"])
      el(screen).hidden = screen !== id;
  }
  async function connect(known) {
    const persist = !!known || el("remember").checked;
    const identity =
      known?.identity ||
      (await cryptoAPI.generateKey(curve, false, ["sign", "verify"]));
    const ephemeral = await cryptoAPI.generateKey(
      { name: "ECDH", namedCurve: "P-256" },
      false,
      ["deriveBits"],
    );
    const pub = async (pair) =>
      encode(await cryptoAPI.exportKey("raw", pair.publicKey));
    const hello = {
      Reconnect: !!known,
      Public: await pub(identity),
      Ephemeral: await pub(ephemeral),
      Remember: persist,
    };
    const reply = await (await device("start", hello)).json();
    if (known && known.host !== reply.Host)
      throw Error(
        "호스트 키가 변경되었습니다. Mac에서 확인 후 다시 등록하세요.",
      );
    const transcript = [
      "minicloud/v1",
      reply.ID,
      reply.Host,
      reply.Ephemeral,
      hello.Public,
      hello.Ephemeral,
      persist,
    ].join("\n");
    const host = await cryptoAPI.importKey(
      "raw",
      decode(reply.Host),
      curve,
      false,
      ["verify"],
    );
    if (
      !(await cryptoAPI.verify(
        signing,
        host,
        decode(reply.Signature),
        bytes("host/" + transcript),
      ))
    )
      throw Error("호스트 서명을 확인할 수 없습니다.");
    const digest = new Uint8Array(
      await cryptoAPI.digest("SHA-256", bytes(transcript)),
    );
    const code = digest.reduce((n, b) => (n * 256 + b) % 1000000, 0);
    const peer = await cryptoAPI.importKey(
      "raw",
      decode(reply.Ephemeral),
      { name: "ECDH", namedCurve: "P-256" },
      false,
      [],
    );
    const shared = await cryptoAPI.deriveBits(
      { name: "ECDH", public: peer },
      ephemeral.privateKey,
      256,
    );
    const secret = await derive(
      await hkdf(shared),
      "minicloud/session/v1",
      digest,
    );
    const finish = {
      ID: reply.ID,
      Signature: encode(
        await cryptoAPI.sign(signing, identity.privateKey, bytes(transcript)),
      ),
    };
    while ((await device("finish", finish)).status === 202) {
      el("pairTitle").textContent = "Mac에서 연결을 승인하세요";
      el("pairText").textContent =
        "minicloud 앱의 연결 기기 탭에서 아래 번호를 확인하세요. 2분 동안 유효합니다.";
      el("pairCode").textContent = String(code).padStart(6, "0");
      el("pairCode").hidden = false;
      showScreen("pair");
      await new Promise((r) => setTimeout(r, 1000));
    }
    if (!known && persist) await remember({ identity, host: reply.Host });
    const base = await hkdf(secret);
    session = {
      id: reply.ID,
      base,
      mac: await cryptoAPI.importKey(
        "raw",
        await derive(base, "minicloud/request-mac"),
        { name: "HMAC", hash: "SHA-256" },
        false,
        ["sign"],
      ),
    };
    showScreen("app");
  }
  async function worker() {
    if (!cryptoAPI || !navigator.serviceWorker)
      throw Error("로컬 주소 또는 신뢰할 수 있는 HTTPS 주소로 접속하세요.");
    const sw = navigator.serviceWorker;
    await sw.register("/secure.js");
    const registration = await sw.ready;
    // Force reload bypasses an active worker without firing activate again.
    if (!sw.controller) {
      await new Promise((resolve) => {
        sw.addEventListener("controllerchange", resolve, { once: true });
        registration.active.postMessage("claim");
      });
    }
    proof = crypto.randomUUID();
    sw.onmessage = async (event) => {
      const { token, path, range } = event.data;
      if (
        token === proof &&
        /^\/api\/(download|archive|preview)\?/.test(path) &&
        session
      )
        event.ports[0].postMessage(await authorize(path, "GET", range));
    };
    const ch = new MessageChannel();
    const id = await new Promise((resolve) => {
      ch.port1.onmessage = (e) => resolve(e.data);
      sw.controller.postMessage("id", [ch.port2]);
    });
    prefix = "/stream/" + id + "/" + proof + "/";
  }
  function start(ready) {
    // A fast reconnect should paint only the file browser.
    const loading = setTimeout(() => {
      if (el("pair").hidden && el("app").hidden) showScreen("connecting");
    }, 350);
    const failed = (e) => {
      el("pairTitle").textContent = "연결하지 못했습니다";
      el("pairText").textContent = e.message;
      el("pairCode").hidden = true;
      el("pairOptions").hidden = true;
      el("retryPair").hidden = false;
      showScreen("pair");
    };
    el("retryPair").onclick = () => location.reload();
    el("forget").onclick = async () => {
      await remember(null);
      location.reload();
    };
    let timeout;
    const deadline = new Promise((_, reject) => {
      timeout = setTimeout(() => reject(
        Error("브라우저의 파일 전송 기능을 시작하지 못했습니다. 다시 시도해 주세요."),
      ), 10000);
    });
    Promise.race([worker(), deadline])
      .finally(() => clearTimeout(timeout))
      .then(async () => {
        const known = await remember();
        el("forget").hidden = !known;
        if (!known) {
          clearTimeout(loading);
          el("pairOptions").hidden = false;
          showScreen("pair");
          await new Promise((resolve) => (el("pairButton").onclick = resolve));
          el("pairOptions").hidden = true;
          showScreen("connecting");
        }
        await connect(known);
        ready();
      })
      .catch(failed)
      .finally(() => clearTimeout(loading));
  }
  async function events(changed, lost) {
    while (session) {
      try {
        const res = await request("/api/events");
        if (!res.ok) throw Error();
        const reader = res.body
          .pipeThrough(new TextDecoderStream())
          .getReader();
        let pending = "";
        for (;;) {
          const { value, done } = await reader.read();
          if (done) break;
          pending += value;
          const lines = pending.split("\n");
          pending = lines.pop();
          if (lines.some((line) => line.startsWith("data:"))) changed();
        }
      } catch {}
      if (!session) return;
      lost();
      await new Promise((resolve) => setTimeout(resolve, 1500));
    }
  }
  return {
    start,
    request,
    events,
    connected: () => !!session,
    url: (path) => prefix + path,
  };
})();
