// Tests of the Copilot wake extension (F-0640). Run by TestCopilotWakeExtensionNode.
import test from "node:test";
import assert from "node:assert/strict";
import net from "node:net";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

process.env.CERNE_WAKE_TEST = "1";
const { start } = await import(process.env.CERNE_WAKE_EXT);

// A short root: the socket path must fit the 104-byte limit.
const root = fs.mkdtempSync("/tmp/cw-");
process.env.COPILOT_HOME = root;
fs.mkdirSync(path.join(root, "session-state"), { recursive: true });

async function boot({ sid = "s-test", getMode = async () => ({ mode: "manual" }) } = {}) {
  const ws = path.join(root, "session-state", sid);
  fs.mkdirSync(ws, { recursive: true });
  const sent = [];
  const handlers = {};
  const session = {
    sessionId: sid,
    workspacePath: ws,
    rpc: { permissions: { getMode } },
    on(type, h) { handlers[type] = h; },
    async send(o) { sent.push(o); return "m1"; },
  };
  const ext = await start(async () => session);
  const reg = path.join(ws, "cerne-wake.json");
  const read = () => JSON.parse(fs.readFileSync(reg, "utf8"));
  return { ext, sent, handlers, ws, reg, read };
}

// talk writes raw to the extension's socket, optionally half-closing, and
// resolves once the extension closes the connection.
function talk(sock, raw, { end = true } = {}) {
  return new Promise((resolve) => {
    const c = net.createConnection(sock);
    c.on("connect", () => { c.write(raw); if (end) c.end(); });
    c.on("error", () => resolve());
    c.on("close", () => resolve());
  });
}
const settle = () => new Promise((r) => setTimeout(r, 50));
const line = (o) => JSON.stringify(o) + "\n";
const wake = (content, over = {}) => line({ type: "user", session_id: "s-test", message: { role: "user", content }, ...over });

test("registry and socket folder", async () => { // F-0640 crit. 2
  const { ext, ws, read } = await boot();
  const r = read();
  assert.equal(r.session_id, "s-test");
  assert.equal(r.pid, process.pid);
  assert.equal(r.mode, "manual");
  assert.ok(Buffer.byteLength(r.socket) <= 103, r.socket);
  assert.equal(fs.statSync(path.join(ws, "cerne-wake.json")).mode & 0o777, 0o600);
  assert.equal(fs.statSync(path.dirname(r.socket)).mode & 0o777, 0o700);
  await ext.stop();
});

test("one line, one send", async () => { // F-0640 crit. 4
  const { ext, sent, read } = await boot();
  const content = '<cross-session-message from-name="cerne channel">\ncerne channel:\n#1 Owner (human) wrote: "hi é"\n</cross-session-message>';
  await talk(read().socket, wake(content));
  await settle();
  assert.deepEqual(sent, [{ prompt: content, mode: "enqueue" }]);
  await ext.stop();
});

test("nothing else opens a turn", async () => { // F-0640 crit. 4
  const { ext, sent, read } = await boot();
  const sock = read().socket;
  await talk(sock, "not json\n");
  await talk(sock, wake("x", { session_id: "other" }));
  await talk(sock, wake("x", { message: { role: "assistant", content: "x" } }));
  await talk(sock, wake("x", { type: "assistant" }));
  await talk(sock, wake("x", { message: { role: "user", content: "" } }));
  await talk(sock, wake("x").trimEnd()); // closed without a newline
  await talk(sock, "a".repeat(70 * 1024), { end: false }); // over 64 KiB, no newline
  await settle();
  assert.deepEqual(sent, []);
  await talk(sock, wake("first") + wake("second"));
  await settle();
  assert.deepEqual(sent, [{ prompt: "first", mode: "enqueue" }]);
  await ext.stop();
});

test("a permission change rewrites the mode", async () => { // F-0640 crit. 6
  const { ext, handlers, read } = await boot();
  handlers["session.permissions_changed"]({ data: { previousMode: "manual", mode: "allow-all" } });
  assert.equal(read().mode, "allow-all");
  handlers["session.permissions_changed"]({ mode: "assisted" });
  assert.equal(read().mode, "assisted");
  await ext.stop();
});

test("an unreadable mode is empty", async () => { // F-0640 crit. 6
  const { ext, read } = await boot({ getMode: async () => { throw new Error("no rpc"); } });
  assert.equal(read().mode, "");
  await ext.stop();
});

test("stop removes its own registry and socket folder only", async () => { // F-0640 crit. 2
  const a = await boot({ sid: "s-a" });
  const dir = path.dirname(a.read().socket);
  await a.ext.stop();
  assert.equal(fs.existsSync(a.reg), false);
  assert.equal(fs.existsSync(dir), false);

  const b = await boot({ sid: "s-b" });
  const other = { ...b.read(), pid: process.pid + 1 };
  fs.writeFileSync(b.reg, JSON.stringify(other));
  await b.ext.stop();
  assert.equal(fs.existsSync(b.reg), true);
});

test("a socket path over 103 bytes opens nothing", async () => { // F-0640 crit. 2
  const long = path.join(root, "x".repeat(90));
  fs.mkdirSync(path.join(long, "session-state"), { recursive: true });
  const old = process.env.COPILOT_HOME;
  process.env.COPILOT_HOME = long;
  const { ext, reg } = await boot({ sid: "s-long" });
  process.env.COPILOT_HOME = old;
  assert.equal(fs.existsSync(reg), false);
  await ext.stop();
});

test("a character split across two chunks arrives whole", async () => { // F-0640 crit. 4
  const { ext, sent, read } = await boot();
  const raw = Buffer.from(wake("olá, é você?"));
  const cut = raw.indexOf(Buffer.from("é")) + 1; // inside the two bytes of é
  await new Promise((resolve) => {
    const c = net.createConnection(read().socket);
    c.on("connect", () => { c.write(raw.subarray(0, cut)); setTimeout(() => { c.end(raw.subarray(cut)); }, 30); });
    c.on("error", resolve);
    c.on("close", resolve);
  });
  await settle();
  assert.deepEqual(sent, [{ prompt: "olá, é você?", mode: "enqueue" }]);
  await ext.stop();
});

test("a line over 64 KiB opens nothing, even with its newline", async () => { // F-0640 crit. 2
  const { ext, sent, read } = await boot();
  await talk(read().socket, wake("a".repeat(70 * 1024)));
  await settle();
  assert.deepEqual(sent, []);
  await ext.stop();
});

test("a connection that never ends its line is dropped", async () => { // F-0640 crit. 2
  const { ext, read } = await boot();
  const t0 = Date.now();
  await talk(read().socket, '{"type":"user"', { end: false });
  assert.ok(Date.now() - t0 < 8000, "the extension kept a stalled connection open");
  await ext.stop();
});

for (const how of ["exit", "SIGHUP"]) {
  test(`${how} removes the registry and socket folder`, async () => { // F-0640 crit. 2
    const child = await import("node:child_process");
    const p = child.spawn(process.execPath, [new URL("./copilot_wake_child.mjs", import.meta.url).pathname, how], {
      env: { ...process.env, COPILOT_HOME: root }, stdio: ["ignore", "pipe", "inherit"],
    });
    let out = "";
    p.stdout.on("data", (d) => { out += d; if (how === "SIGHUP" && out.includes("\n")) p.kill("SIGHUP"); });
    await new Promise((resolve) => p.on("close", resolve));
    const reg = out.trim();
    assert.ok(reg.endsWith("cerne-wake.json"), out);
    const sock = JSON.parse(fs.readFileSync(reg + ".seen", "utf8")).socket;
    assert.equal(fs.existsSync(reg), false);
    assert.equal(fs.existsSync(path.dirname(sock)), false);
  });
}

test.after(() => fs.rmSync(root, { recursive: true, force: true }));
