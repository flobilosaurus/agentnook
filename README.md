<p align="center">
  <img src="docs/design/logo/agentnook.svg" alt="agentnook" width="160">
</p>

# agentnook

A nook of its own for your coding agent. `nook` runs **Pi**, **OpenCode v2**, or **Claude Code** in a short-lived [smolvm](https://github.com/smol-machines/smolvm) VM. Logins, settings, skills, and extensions persist after the VM exits.

## Quick start

Requirements: macOS on Apple Silicon or Linux with KVM, and **smolvm ≥ 1.36.1** on your `PATH`.

```sh
curl -qfsS https://raw.githubusercontent.com/flobilosaurus/agentnook/main/install.sh | sh
```

Then run `nook` from your project directory.

## Start without mounting your project

```sh
nook --no-workspace
```

The agent starts in a fresh, writable `/workspace` on the VM's own disk. The
project and any saved extra directory shares aren't mounted. Files written
there disappear when the VM exits. Your agent profile stays mounted, so
logins, settings and skills still persist.

This mode is saved per project directory and agent. Use `nook --workspace`
to restore the writable project mount and saved extra shares. New `--mount`
options require direct workspace mode. Use `--clear-mounts` if you want to
remove saved shares rather than temporarily skip them.

## Work in an isolated Git checkout

```sh
nook --clone
```

From a Git checkout, this copies the current `HEAD` commit and its reachable
history into a fresh `/workspace` in the VM, checked out at detached HEAD.
Uncommitted changes, untracked files, other branches, and local Git config
aren't copied. Neither the source checkout nor saved extra directory shares
are mounted. Git must be installed on the host and the history must be
available locally. Submodules and Git LFS content aren't fetched automatically.
Anything committed in the copied history, including old secrets, is visible
to the agent.

If the source has an `origin` with one credential-free HTTPS or SSH URL,
the clone gets that URL and its separate push URL, if configured. Local
paths, custom transports, embedded credentials and ambiguous multi-URL
origins are not copied. Host URL rewrites, credential helpers and keys aren't
copied either; authenticate inside the VM as needed. If `origin` wasn't
copied, add it manually. To keep your work, commit and push before exiting:

```sh
git push origin HEAD:refs/heads/nook-changes
```

Nothing is synced back to your host. The checkout is deleted when the VM
exits; your agent profile still persists. Like `--no-workspace`, `--clone` is
saved per project directory and agent. Use `--workspace` to restore the
writable host mount or `--no-workspace` for an empty guest workspace.

## Publish TCP ports on the host

```sh
nook --port 8080:3000 --port 8443:443
```

`--port HOST:GUEST` publishes a guest TCP port on the host loopback only, for this VM run. The guest service must listen on `0.0.0.0`, not only on guest loopback. Host ports must be 1024–65535; guest ports can be 1–65535. Bindings are not saved and do not change outbound network rules. Other processes on the host can reach the published port, so only publish services you intend to share.

## Forward environment variables

```sh
nook --env GITHUB_TOKEN --env OPENAI_API_KEY
```

`--env` replaces the saved list for this project directory and agent. `config.toml` stores names only, never values. On later launches, `nook` reuses the list and reads current values from the host. `nook --clear-env` clears the list for future launches.

Export the variables on the host before launching. If a variable is missing, launch fails. `--env` does not accept `NAME=VALUE` assignments. `--dry-run` shows names only and does not change configuration.

**Forward only what you intend to share:** The agent and its child processes can read and pass on these values on every launch.

## Restrict outbound access to specific hosts

```sh
nook --allow-host api.openai.com --allow-host api.github.com
```

Repeat `--allow-host` to replace the saved list for this project directory and agent.
Subsequent launches reuse it. Names match exactly, not their subdomains.

- **`full` (default):** smolvm filters DNS and permits the IP addresses of listed names.
  `--clear-allow-hosts` restores unrestricted public egress.
- **`ask`:** `nook --network ask --allow-host api.openai.com` automatically
  approves TCP to the public IPs that the host resolves for the listed names at
  launch. Other public TCP destinations still prompt in Watch. If DNS fails or
  an address changes, an unmatched IP still prompts. `--clear-allow-hosts` turns
  off automatic approvals. `--credential` is not supported in this mode.

Both modes authorize IPs, not HTTP/TLS hostnames, ports or paths. Other
services on the same allowed IP may also be reachable. The list can't be used
with `--allow-private`; Host/LAN stays blocked. Image builds aren't subject to
this launch policy.

## Bind API credentials without forwarding their values

```sh
# Export OPENAI_API_KEY on the host first.
nook --allow-host api.openai.com --credential 'openai=OPENAI_API_KEY@api.openai.com'
```

Unlike `--env`, `--credential` gives the agent a placeholder. When the workload sends it in an HTTPS request header to a listed host, smolvm substitutes the real value on the host. The agent can still make authenticated requests with the key's permissions; use narrowly scoped keys and name only hosts you trust. Clients must trust smolvm's credential CA and support HTTP/1.1.

Repeat `--credential` to replace the saved binding list for this project directory and agent. `config.toml` stores the binding names, environment variable names, target hosts, and modifiers, never the secret values. Later launches reuse the bindings and read current values from the host. A missing or empty value blocks launch. Use `nook --clear-credentials` to remove the saved list. `--dry-run` shows bindings, not values, and saves nothing.

If a bound variable is already forwarded via `--env`, replace the forward list or use `--clear-env`. Credential bindings require `full` network mode (the default). To switch to `ask` with saved bindings, use `nook --network ask --clear-credentials`. Host/LAN protection stays on by default.

With an active host allowlist, list every credential host explicitly with
`--allow-host`. Bindings don't add destinations to the list, and wildcard
credential bindings aren't supported with an active list.

For multiple hosts or the optional `:body` and `:set-header=HEADER` modifiers, see [smolvm's credential documentation](https://github.com/smol-machines/smolvm/blob/v1.36.1/docs/credential-substitution.md).

## Images and tools

`nook images build` uses [mise](https://mise.jdx.dev/) to install extra tools into the image.

**`--tool NAME@VERSION`** specifies a tool directly. Repeat the flag to add more tools:

```sh
nook images build pi-dev --agent pi --tool rg@14.1.1 --tool fd@10.3.0
```

**`--mise-config PATH`** reads the `[tools]` section of a mise TOML file without running tasks or hooks:

```sh
nook images build pi-dev --agent pi --mise-config ./mise.toml
```

You can combine both flags. See built images and their tools in the [Images tab](#4-images).

## Customize agent settings, skills, and extensions

A **profile**, such as `work` or `private`, stores logins, settings, skills, and extensions separately for each agent. This data survives VM shutdown and is shared across projects that use the same profile and agent.

On the host, agent data lives at `~/.agentnook/profiles/<profile>/<agent>/`. If `AGENTNOOK_HOME` is set, `profiles/` lives there instead. Inside the VM, the agent's directory is its home directory (`~`).

**Settings and skills:** If you change settings or add a skill in a Pi VM using the `work` profile, other Pi sessions with `work` use the same files. In running sessions, `/reload` picks up changes; new Pi sessions read them automatically. Some settings, such as the default thinking level, apply only at startup. Other profiles are unaffected.

| Agent | Settings file in the VM | Skills directory in the VM |
| --- | --- | --- |
| Pi | `~/.pi/agent/settings.json` | `~/.pi/agent/skills/` |
| OpenCode v2 | `~/.config/opencode/opencode.json` | `~/.config/opencode/skills/` |
| Claude Code | `~/.claude/settings.json` | `~/.claude/skills/` |

**Install extensions:** Replace the placeholders with package or plugin names:

```sh
nook --agent pi --profile work -- install npm:PACKAGE </dev/null
nook --agent opencode --profile work -- plugin add PACKAGE
nook --agent claude --profile work -- plugin install PLUGIN@MARKETPLACE --scope user
```

Inside the VM, put local Pi extensions in `~/.pi/agent/extensions/` and OpenCode plugins in `~/.config/opencode/plugins/`. Then restart the agent.

## `nook watch`

Open `nook watch` in a separate terminal. Watch covers all projects in the current `AGENTNOOK_HOME` without starting or stopping VMs. At 80 columns or wider, the list and details appear side by side.

- `1`–`4`, `Tab`, or `Shift+Tab`: switch tabs.
- `↑`/`↓` or `j`/`k`: select an entry.
- `q`: close Watch. Running VMs stay active.

### 1 VMs

Running agent VMs, grouped by profile. Details show VM status and agent activity separately, along with launch limits, mounts, and the names of variables forwarded at launch, never their values. **Workspace** tells you whether the project is mounted. **Outbound host allowlist** shows the list configured at launch, if any. **Port bindings** lists configured host-to-guest mappings, not whether a guest service is listening. Press `Enter` to open the audit for the selected VM.

![Watch VMs tab: four sample VMs in two profiles, with the VM list on the left and details on the right](docs/screenshots/watch.png)

### 2 Approvals

Pending TCP requests in `--network ask` mode and recent manual decisions. Automatic host approvals appear in Audit instead. Select a request and press `a` to allow it once, `s` to allow that exact destination IP and port for the current VM run, or `d` to deny it. Unanswered requests are denied after 12 seconds. `nook network` opens this tab directly.

![Watch Approvals tab: two pending TCP requests and details for the selected request](docs/screenshots/network.png)

### 3 Audit

Read-only network history, including VMs that have stopped. `ask` records both allowed and blocked decisions; `full` records only blocked ones. Use `PgUp`/`PgDn` to page through history, `f` to toggle between all VMs and running VMs only, and `x` to clear a single-VM filter.

`nook network --machine NAME` opens the audit for that VM. `nook network --json` outputs the data without opening the TUI.

![Watch Audit tab: allowed and blocked decisions for running and stopped VMs](docs/screenshots/network-history.png)

### 4 Images

Managed images, installed tools, and saved project assignments. Assignment details show configured environment variable names, never values. Press `Enter` to expand or collapse an image's assignments and `r` to refresh. `nook images status` opens this tab in a terminal and prints plain text otherwise.

![Watch Images tab: a Pi image with mise tools and expanded project assignments](docs/screenshots/images-status.png)

## Herdr

When you run `nook` interactively in [Herdr TUI or Herdr Desktop](https://herdr.dev/), it reports the status of Pi, OpenCode v2, or Claude Code to that terminal: `idle`, `working`, or `blocked`. TUI uses the pane API; Desktop uses OSC 7501 on the host terminal and does not require the `herdr` CLI. Status is cleared when `nook` exits. The agent keeps its usual icon in Desktop and gets a `[nook] <project>` label (for example, `[nook] bla` for `/tmp/bla`). Desktop uses the terminal title, so a manually named tab can override it. The VM still works in `/workspace`. Set `AGENTNOOK_HERDR=0` to disable status forwarding and the label.

Herdr can notify you when a background terminal needs attention or finishes work.

### Let an agent start one child in a worktree

From the Git checkout in a **local Herdr Desktop or Herdr TUI terminal**, start:

```sh
nook --workspace --allow-spawn
# Or keep a writable, isolated copy of HEAD in the parent VM:
nook --clone --allow-spawn
```

In the parent VM the agent can call the native `nook_spawn` tool with a new `branch` and optional `task`. It is loaded for interactive Pi, OpenCode v2, and Claude Code ≥ 2.1.287 runs with `--allow-spawn`, without an MCP server. Claude Code lists it as `mcp__agentnook-spawn__nook_spawn`. If native extensions or mods are unavailable, the agent can use the shell command instead:

```sh
nook-spawn feat/my-task 'Implement the parser and add tests'
```

This requests a new branch at the parent's committed host `HEAD` at launch. Uncommitted parent changes and commits made only inside the VM are not included. Herdr TUI creates the worktree and workspace with `herdr worktree create`. Herdr Desktop uses `herdr-core` to create the worktree and opens it with `herdr-app`. Both use their configured worktree directory (default `~/.herdr/worktrees/`) and start an interactive `nook` without stealing focus. There is no headless fallback. The branch and host worktree are kept when the VM exits or if the terminal launch fails.

`--allow-spawn` is for this run only. It allows one request for a child; the child cannot spawn again. With a direct workspace, the parent's project mount becomes read-only, and writable extra shares are rejected. Only use this with a trusted host Git checkout: Herdr TUI uses host Git and can run configured checkout hooks. The VM gets a dedicated spawn socket, not Herdr's socket or a host shell.

The child uses the same agent, image, profile, resource limits, network mode, and outbound host allowlist. It does not inherit extra mounts, forwarded environment variables, or credential bindings by default. To opt in, repeat `--spawn-inherit` for the categories you want to share:

```sh
nook --workspace --allow-spawn \
  --credential api=API_KEY@api.example.com --spawn-inherit credentials \
  --env BUILD_TOKEN --spawn-inherit env \
  --mount ../docs:/mnt/docs:ro --spawn-inherit mounts
```

Only the host can opt in, and only for the current launch. The child gets the parent's effective grants in the selected categories; they are not saved to the child's settings. Saved credential bindings for the child worktree are cleared rather than reused. Credential values stay host-side and keep their HTTPS binding. Forwarded environment values are readable by the child agent. Extra mounts stay read-only; a clone-mode parent has no active extra mounts to pass on. Private-network exceptions are never inherited.

The child's worktree is writable, but the shared Git metadata is not mounted: edit in the VM, commit from the host.
