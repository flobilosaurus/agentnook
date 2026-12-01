#!/usr/bin/env node
// Installed as a standalone executable by the host for opted-in VM runs only.
const net = require("node:net");
const args = process.argv.slice(2);
if (args.length === 1 && ["--help", "-h"].includes(args[0])) {
  console.log("Usage: nook-spawn NEW_BRANCH [TASK]");
} else if (args.length < 1 || args.length > 2 || !/^[A-Za-z0-9][A-Za-z0-9._/-]{0,95}$/.test(args[0]) || Buffer.byteLength(args[1] ?? "") > 2048) {
  console.error("Usage: nook-spawn NEW_BRANCH [TASK] (task up to 2048 bytes)");
  process.exitCode = 2;
} else {
  const conn = net.createConnection("/run/agentnook-spawn.sock");
  let response = "";
  let finished = false;
  const timer = setTimeout(() => fail("timed out waiting for Herdr; check for a created worktree before retrying"), 120_000);
  function fail(message) {
    if (finished) return;
    finished = true;
    clearTimeout(timer);
    conn.destroy();
    console.error(`nook-spawn: ${message}`);
    process.exitCode = 1;
  }
  conn.setEncoding("utf8");
  conn.on("connect", () => conn.write(JSON.stringify({ branch: args[0], task: args[1] }) + "\n"));
  conn.on("error", () => fail("could not reach the host spawn broker"));
  conn.on("end", () => fail("host closed the spawn connection"));
  conn.on("data", (data) => {
    response += data;
    if (response.length > 4096) return fail("invalid host response");
    if (!response.endsWith("\n")) return;
    let result;
    try { result = JSON.parse(response); } catch { return fail("invalid host response"); }
    if (typeof result?.error === "string") return fail(result.error);
    if (result?.branch !== args[0]) return fail("invalid host response");
    finished = true;
    clearTimeout(timer);
    conn.destroy();
    console.log(`Interactive nook requested in Herdr for ${result.branch}.`);
  });
}
