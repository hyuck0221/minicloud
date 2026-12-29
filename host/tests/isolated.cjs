const { spawn, fork } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const net = require("node:net");
const readline = require("node:readline");
const { once } = require("node:events");
async function run() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "mc-access-"));
  fs.mkdirSync(dir + "/store");
  const server = net.createServer().listen(0, "127.0.0.1");
  await once(server, "listening");
  const Port = server.address().port;
  server.close();
  let host, report, code, deny, approve;
  async function boot() {
    host = spawn(
      path.join(
        __dirname,
        "../build/minicloud.app/Contents/MacOS/minicloud-server",
      ),
      [dir],
    );
    const lines = readline.createInterface({ input: host.stdout });

    approve = () => {
      const pending = report?.Pending?.find((p) => p.Code === code);
      if (!pending) return;
      code = null;
      host.stdin.write(
        JSON.stringify({ Action: deny ? "deny" : "approve", ID: pending.ID }) +
          "\n",
      );
    };
    lines.on("line", (line) => {
      report = JSON.parse(line);
      approve();
    });
    host.stdin.write(
      JSON.stringify({
        Path: dir + "/store",
        Port,
        Encrypted: process.env.ENCRYPT === "1",
      }) + "\n",
    );
    await once(lines, "line");
    if (report.Error) throw Error(report.Error);
  }
  try {
    await boot();
    console.log("isolated", Port, report.Encrypted);
    for (const test of process.argv.slice(2)) {
      const child = fork(path.join(__dirname, test + ".cjs"), [], {
        env: { ...process.env, MINICLOUD_HOME: dir },
      });
      child.on("message", async (msg) => {
        if (msg.restart) {
          host.stdin.end();
          await once(host, "exit");
          await boot();
          child.send("ready");
          return;
        }
        if (msg.revoke) {
          const entry = report.Devices.find((d) => d.Remember);
          host.stdin.write(
            JSON.stringify({ Action: "revoke", ID: entry.ID }) + "\n",
          );
          return;
        }
        code = msg.code;
        deny = msg.deny;
        approve();
      });
      if ((await once(child, "exit"))[0] !== 0) throw Error(test + " failed");
    }
  } finally {
    host.stdin.end();
  }
}
run().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
