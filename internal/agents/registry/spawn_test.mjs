import assert from "node:assert/strict";
import childProcess from "node:child_process";
import { syncBuiltinESMExports } from "node:module";
import { pathToFileURL } from "node:url";

const branch = "feat/child";
const task = "line 1\n' $(touch example)";
const command = "/run/agentnook-spawn/nook-spawn";
const success = { stdout: "Interactive nook requested in Herdr for feat/child.\n", stderr: "", exitCode: 0 };
const failure = { stdout: "", stderr: "nook-spawn: this nook run already requested a child\n", exitCode: 1 };
let response = success;
let argv, signal;
childProcess.execFile = (file, args, options, cb) => {
  argv = [file, ...args];
  signal = options.signal;
  if (response.exitCode) cb(Object.assign(new Error("failed"), response));
  else cb(null, response);
};
syncBuiltinESMExports();
const { default: plugin } = await import(pathToFileURL(process.argv[2]));
let tool;
await plugin.setup({ tool: { transform(fn) { fn({ add(definition) { tool = definition; } }); } } });
assert.equal(tool.name, "nook_spawn");
assert.deepEqual(tool.input.required, ["branch"]);
assert.equal(tool.input.additionalProperties, false);
const controller = new AbortController();
assert.deepEqual(await tool.execute({ branch, task }, controller), { content: success.stdout.trim() });
assert.deepEqual(argv, [command, branch, task]);
assert.equal(signal, controller.signal);
response = failure;
await assert.rejects(() => tool.execute({ branch }, controller), /already requested a child/);
assert.deepEqual(argv, [command, branch, ""]);

const { register } = await import(pathToFileURL(process.argv[3]));
const hooks = new Map();
register((event, matcher, fn) => hooks.set(event, { matcher, fn: fn ?? matcher }));
let registered;
const dollar = {
  tool: { register(spec) { registered = spec; } },
  process: { run(args) { argv = args; return response; } },
};
const startEvent = { surface: "terminal" };
assert.equal(await hooks.get("session.start").fn(dollar, startEvent, e => e), startEvent);
assert.equal(registered.name, "nook_spawn");
assert.deepEqual(registered.inputSchema, tool.input);
const call = hooks.get("tool.call");
assert.deepEqual(call.matcher, { tool: "mcp__agentnook-spawn__nook_spawn" });
response = success;
assert.deepEqual(await call.fn(dollar, { branch, task }), { result: success.stdout.trim() });
assert.deepEqual(argv, [command, branch, task]);
response = failure;
assert.deepEqual(await call.fn(dollar, { branch }), { deny: failure.stderr.trim() });
assert.deepEqual(argv, [command, branch, ""]);
