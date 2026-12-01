import { execFile } from "node:child_process";
import { promisify } from "node:util";

const run = promisify(execFile);

// A plain plugin object avoids a separate plugin SDK dependency in the image.
export default {
  id: "agentnook.spawn",
  async setup(ctx) {
    await ctx.tool.transform(editor => {
      editor.add({
        name: "nook_spawn",
        description: "Start one interactive Nook agent in Herdr on a new branch in this repository. Use only when the user requests a separate worktree or agent.",
        input: {
          type: "object",
          properties: {
            branch: { type: "string", description: "New Git branch name", minLength: 1, maxLength: 96, pattern: "^[A-Za-z0-9][A-Za-z0-9._/-]*$" },
            task: { type: "string", description: "Initial assignment for the child agent (up to 2048 bytes)", maxLength: 2048 },
          },
          required: ["branch"],
          additionalProperties: false,
        },
        options: { codemode: false },
        async execute({ branch, task }, { signal }) {
          try {
            const { stdout } = await run("/run/agentnook-spawn/nook-spawn", [branch, task ?? ""], { signal, timeout: 125_000 });
            return { content: stdout.trim() };
          } catch (error) {
            throw new Error(error.stderr?.trim() || "Spawn did not complete; check Herdr before retrying.");
          }
        },
      });
    });
  },
};
