export function register(on) {
  on("session.start", async ($, event, next) => {
    await $.tool.register({
      name: "nook_spawn",
      description: "Start one interactive Nook agent in Herdr on a new branch in this repository. Use only when the user requests a separate worktree or agent.",
      inputSchema: {
        type: "object",
        properties: {
          branch: { type: "string", description: "New Git branch name", minLength: 1, maxLength: 96, pattern: "^[A-Za-z0-9][A-Za-z0-9._/-]*$" },
          task: { type: "string", description: "Initial assignment for the child agent (up to 2048 bytes)", maxLength: 2048 },
        },
        required: ["branch"],
        additionalProperties: false,
      },
    });
    return next(event);
  });

  on("tool.call", { tool: "mcp__agentnook-spawn__nook_spawn" }, async ($, event) => {
    try {
      const result = await $.process.run(["/run/agentnook-spawn/nook-spawn", event.branch, event.task ?? ""], { timeoutMs: 125_000 });
      if (result.exitCode !== 0) return { deny: result.stderr.trim() || "Spawn did not complete; check Herdr before retrying." };
      return { result: result.stdout.trim() };
    } catch {
      return { deny: "Spawn did not complete; check Herdr before retrying." };
    }
  });
}
