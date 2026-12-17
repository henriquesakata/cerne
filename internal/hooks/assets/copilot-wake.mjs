// cerne-managed (F-0640): opens a turn in this Copilot session for a channel
// message addressed to it. It joins the session, listens on a Unix socket in a
// private folder, writes a registry next to the session's state so cerne finds
// the socket, and turns one inbox line into one session.send. It runs nothing
// from the text and opens a turn for no other reason. Rewritten whole by
// `cerne hook install`: put your own extensions in their own folder.
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";

const MAX_LINE = 64 * 1024;
const MAX_SOCKET_BYTES = 103; // macOS sun_path is 104 with the NUL

export async function start(joinSession) {
  if (process.platform === "win32") return { stop() {} };
  const session = await joinSession({});
  const sid = session.sessionId;
  const ws = session.workspacePath;
  let mode = "";
  try { mode = (await session.rpc.permissions.getMode()).mode ?? ""; } catch { mode = ""; }

  const noop = { stop() {} };
  if (!ws) return noop;
  const home = process.env.COPILOT_HOME || path.join(os.homedir(), ".copilot");
  let dir;
  try { dir = fs.mkdtempSync(path.join(home, "session-state", "cerne-")); } catch { return noop; }
  const socket = path.join(dir, "w.sock");
  if (Buffer.byteLength(socket) > MAX_SOCKET_BYTES) {
    fs.rmSync(dir, { recursive: true, force: true });
    return noop;
  }

  const registry = path.join(ws, "cerne-wake.json");
  const writeRegistry = () => {
    const tmp = `${registry}.${process.pid}.tmp`;
    try {
      fs.writeFileSync(tmp, JSON.stringify({ session_id: sid, pid: process.pid, socket, mode }), { mode: 0o600 });
      fs.renameSync(tmp, registry);
    } catch { fs.rmSync(tmp, { force: true }); }
  };

  const server = net.createServer((c) => {
    let buf = "";
    let done = false;
    c.on("error", () => {});
    c.on("data", (d) => {
      if (done) return;
      buf += d;
      const i = buf.indexOf("\n");
      if (i < 0) {
        if (buf.length > MAX_LINE) { done = true; c.destroy(); }
        return;
      }
      done = true;
      let m;
      try { m = JSON.parse(buf.slice(0, i)); } catch { m = null; }
      c.end();
      const content = m?.message?.content;
      if (m?.type === "user" && m.session_id === sid && m.message?.role === "user" && typeof content === "string" && content !== "") {
        Promise.resolve(session.send({ prompt: content, mode: "enqueue" })).catch(() => {});
      }
    });
  });
  try {
    await new Promise((res, rej) => { server.once("error", rej); server.listen(socket, res); });
    fs.chmodSync(socket, 0o600);
  } catch {
    fs.rmSync(dir, { recursive: true, force: true });
    return noop;
  }

  session.on("session.permissions_changed", (ev) => {
    mode = ev?.data?.mode ?? ev?.mode ?? "";
    writeRegistry();
  });
  writeRegistry();

  const onSignal = () => { stop(); process.exit(0); };
  function stop() {
    process.off("SIGTERM", onSignal);
    process.off("SIGINT", onSignal);
    try {
      if (JSON.parse(fs.readFileSync(registry, "utf8")).pid === process.pid) fs.rmSync(registry, { force: true });
    } catch { /* gone or not ours */ }
    server.close();
    fs.rmSync(dir, { recursive: true, force: true });
  }
  process.once("SIGTERM", onSignal);
  process.once("SIGINT", onSignal);
  return { stop };
}

if (process.env.CERNE_WAKE_TEST !== "1") await start((await import("@microsoft/copilot-sdk/extension")).joinSession);
