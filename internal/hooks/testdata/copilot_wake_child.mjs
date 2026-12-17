// Child process for the exit tests of the Copilot wake extension (F-0640):
// boots the extension on a fake session, prints the registry path, then exits
// on its own ("exit") or waits for the parent's SIGHUP.
import fs from "node:fs";
import path from "node:path";

process.env.CERNE_WAKE_TEST = "1";
const { start } = await import(process.env.CERNE_WAKE_EXT);
const sid = `s-child-${process.argv[2]}`;
const ws = path.join(process.env.COPILOT_HOME, "session-state", sid);
fs.mkdirSync(ws, { recursive: true });
const session = {
  sessionId: sid,
  workspacePath: ws,
  rpc: { permissions: { getMode: async () => ({ mode: "manual" }) } },
  on() {},
  async send() { return "m1"; },
};
await start(async () => session);
const reg = path.join(ws, "cerne-wake.json");
fs.copyFileSync(reg, reg + ".seen");
process.stdout.write(reg + "\n");
if (process.argv[2] === "exit") process.exit(0);
