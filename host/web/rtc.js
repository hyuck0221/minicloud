// Included only by the dedicated signaling deployment. No file HTTP fallback.
window.minicloudRTC = (() => {
  const room = location.hash.match(/^#rtc=([A-Za-z0-9_-]{43})$/)?.[1];
  const origin = "https://minicloud.hshim.dev";
  const local =
    location.protocol === "http:" && location.hostname === "127.0.0.1";
  if (location.origin !== origin && !local) {
    location.replace(origin + "/" + (room ? location.hash : ""));
    return;
  }
  // A pasted room link can change only the fragment in the current tab.
  window.addEventListener("hashchange", () => location.reload());
  const bytes = (s) => new TextEncoder().encode(s);
  const decode = (s) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
  const digest = async (data) =>
    btoa(
      String.fromCharCode(
        ...new Uint8Array(await crypto.subtle.digest("SHA-256", data)),
      ),
    )
      .replaceAll("+", "-")
      .replaceAll("/", "_")
      .replace(/=+$/, "");
  const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  const failure = () =>
    Error(
      "Mac에 직접 연결할 수 없습니다. Mac의 WebRTC 상태와 네트워크를 확인하세요.",
    );
  let pending;
  async function establish() {
    const pc = new RTCPeerConnection({
      iceServers: local ? [] : [{ urls: "stun:stun.cloudflare.com:3478" }],
    });
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 45000);
    const signal = controller.signal;
    const id = crypto.randomUUID().replaceAll("-", "");
    function negotiate(sdp) {
      return new Promise((resolve, reject) => {
        const url = new URL("/api/signal", location.origin);
        url.protocol = local ? "ws:" : "wss:";
        const socket = new WebSocket(url, "mc1.peer." + room);
        function finish(answer) {
          signal.removeEventListener("abort", abort);
          socket.onclose =
            socket.onerror =
            socket.onmessage =
            socket.onopen =
              null;
          socket.close();
          if (answer) resolve(answer);
          else reject(failure());
        }
        const abort = () => finish();
        socket.onopen = () =>
          socket.send(JSON.stringify({ op: "offer", id, sdp }));
        socket.onclose = socket.onerror = abort;
        socket.onmessage = ({ data }) => {
          try {
            if (typeof data !== "string" || data.length > 65536) return abort();
            const answer = JSON.parse(data);
            if (answer.op !== "answer" || answer.id !== id) return abort();
            finish(answer);
          } catch {
            abort();
          }
        };
        signal.addEventListener("abort", abort, { once: true });
        if (signal.aborted) abort();
      });
    }
    try {
      const control = pc.createDataChannel("control");
      await pc.setLocalDescription(await pc.createOffer());
      const until = Date.now() + 6000;
      while (pc.iceGatheringState !== "complete" && Date.now() < until)
        await pause(100);
      const offer = pc.localDescription.sdp;
      const reply = await negotiate(offer);
      const raw = decode(reply.pub);
      const key = await crypto.subtle.importKey(
        "raw",
        raw,
        { name: "ECDSA", namedCurve: "P-256" },
        false,
        ["verify"],
      );
      const message = [
        "minicloud/rtc/v1",
        "answer",
        id,
        await digest(bytes(offer)),
        reply.sdp,
      ].join("\n");
      if (
        (await digest(raw)) !== room ||
        !(await crypto.subtle.verify(
          { name: "ECDSA", hash: "SHA-256" },
          key,
          decode(reply.sig),
          bytes(message),
        ))
      )
        throw Error("Mac의 서명과 접속 주소가 일치하지 않습니다.");
      await pc.setRemoteDescription({ type: "answer", sdp: reply.sdp });
      while (control.readyState !== "open") {
        if (signal.aborted || ["closed", "failed"].includes(pc.connectionState))
          throw failure();
        await pause(60);
      }
      const reset = () => {
        window.removeEventListener("pagehide", reset);
        if (pending === current) {
          pending = null;
          pc.close();
        }
      };
      const current = pending;
      control.onclose = reset;
      pc.onconnectionstatechange = () => {
        if (["closed", "failed"].includes(pc.connectionState)) reset();
      };
      window.addEventListener("pagehide", reset, { once: true });
      return pc;
    } catch (e) {
      pc.close();
      pending = null;
      throw signal.aborted ? failure() : e;
    } finally {
      clearTimeout(timer);
    }
  }
  function exchange(pc, path, options) {
    return new Promise((resolve, reject) => {
      const dc = pc.createDataChannel("api");
      dc.binaryType = "arraybuffer";
      const { signal, headers, method = "GET", body } = options;
      let head = false,
        done = false,
        controller;
      const queue = [];
      let timer;
      const arm = () => {
        clearTimeout(timer);
        timer = setTimeout(() => finish(failure()), 120000);
      };
      const abort = () =>
        finish(new DOMException("취소되었습니다.", "AbortError"));
      function cleanup() {
        clearTimeout(timer);
        signal?.removeEventListener("abort", abort);
        dc.close();
      }
      function finish(err) {
        if (done) return;
        done = true;
        cleanup();
        if (err) {
          reject(err);
          controller?.error(err);
        } else if (controller && !queue.length) controller.close();
      }
      function pump() {
        while (controller.desiredSize > 0 && queue.length) {
          controller.enqueue(queue.shift());
          if (dc.readyState === "open") dc.send("ack");
        }
        if (done && !queue.length) controller.close();
      }
      dc.onmessage = ({ data }) => {
        if (done) return;
        arm();
        try {
          if (!head) {
            const { Status: status, Headers: fields } = JSON.parse(data);
            head = true;
            const stream = [204, 205, 304].includes(status)
              ? null
              : new ReadableStream({
                  start(c) {
                    controller = c;
                  },
                  pull: pump,
                  cancel() {
                    controller = null;
                    finish();
                  },
                });
            resolve(new Response(stream, { status, headers: fields }));
          } else if (data === "end") finish();
          else if (
            controller &&
            data instanceof ArrayBuffer &&
            queue.length < 64
          ) {
            queue.push(new Uint8Array(data));
            pump();
          } else finish(failure());
        } catch (e) {
          finish(e);
        }
      };
      dc.onerror = dc.onclose = () => finish(failure());
      dc.onopen = async () => {
        try {
          dc.send(
            JSON.stringify({
              Path: path,
              Method: method,
              Authorization: headers.Authorization || "",
              Range: headers.Range || "",
              Agent: navigator.userAgent,
            }),
          );
          const data = typeof body === "string" ? bytes(body) : body;
          for (let i = 0; i < (data?.length || 0); i += 16384) {
            while (dc.bufferedAmount > 512 * 1024 && !done) await pause(10);
            if (done) return;
            dc.send(data.subarray(i, i + 16384));
          }
          dc.send("end");
        } catch (e) {
          finish(e);
        }
      };
      arm();
      signal?.addEventListener("abort", abort, { once: true });
      if (signal?.aborted) abort();
    });
  }
  return {
    room,
    async fetch(path, options) {
      if (!room || !path.startsWith("/api/")) throw failure();
      const pc = await (pending ??= establish());
      const url = new URL(path, location.origin);
      return exchange(pc, url.pathname + url.search, options);
    },
  };
})();
