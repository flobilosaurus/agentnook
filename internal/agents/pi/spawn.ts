import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { Type } from "typebox";

export default function (pi: ExtensionAPI): void {
  pi.registerTool({
    name: "nook_spawn",
    label: "Start Nook worktree",
    description: "Start one interactive Nook agent in Herdr on a new branch in this repository. Use only when the user requests a separate worktree or agent.",
    promptSnippet: "Start an interactive Nook agent in a fresh Herdr worktree",
    parameters: Type.Object({
      branch: Type.String({ description: "New Git branch name", minLength: 1, maxLength: 96, pattern: "^[A-Za-z0-9][A-Za-z0-9._/-]*$" }),
      task: Type.Optional(Type.String({ description: "Initial assignment for the child agent (up to 2048 bytes)", maxLength: 2048 })),
    }, { additionalProperties: false }),
    async execute(_id, { branch, task }, signal) {
      const result = await pi.exec("/run/agentnook-spawn/nook-spawn", [branch, task ?? ""], { signal, timeout: 125_000 });
      if (result.code !== 0) throw new Error(result.stderr.trim() || "Spawn did not complete; check Herdr before retrying.");
      return { content: [{ type: "text", text: result.stdout.trim() }], details: {} };
    },
  });
}
