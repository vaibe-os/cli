# vAIbe-OS CLI

[![Latest release](https://img.shields.io/github/v/release/vaibe-os/cli)](https://github.com/vaibe-os/cli/releases/latest) [![Package CLI](https://github.com/vaibe-os/cli/actions/workflows/package.yml/badge.svg?branch=main)](https://github.com/vaibe-os/cli/actions/workflows/package.yml)

vAIbe-OS is an open-source operating system for working with AI. You set the goal and decide which results to accept. The `vaibe` CLI sets up a folder where your AI agent can read project decisions, work on tasks and save results for review. We call that folder an **instance**. Open it in your editor, start another chat or inspect the files yourself. You can use one locally or connect separate team instances through a server.

[Website](https://os.vaibe.studio/) · [По-русски](https://os.vaibe.studio/ru/) · [Install](#install-the-cli) · [Personal walkthrough](#try-a-personal-task) · [Team walkthrough](#try-a-team-handoff) · [Support](https://github.com/vaibe-os/cli/issues)

**Choose a build.** CLI v0.2.1 supports both walkthroughs with the v0.2.0 packages. Install Git and use the same CLI version on the workstation and team server. Use `main` to try development builds. Check the [package schemas and migration guide](docs/package-schemas.md) before upgrading an existing instance.

**Upgrading from v0.1.0?** The `relay`, `team` and `network` commands have been removed. Keep your old checkout and data for reference. The [team server](docs/network.md) uses a new PostgreSQL database and cannot import the previous SQLite mailboxes. Enroll each device separately.

## Install the CLI

### Linux and macOS

Supports Debian or Ubuntu amd64 and macOS Apple Silicon.

Latest stable release

```sh
curl -fsSL https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.sh | bash
```

Install a specific release

```sh
curl -fsSL https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.sh | bash -s -- --revision v0.2.1
```

Install the current build of a branch

```sh
curl -fsSL https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.sh | bash -s -- --revision main
```

### Windows x64

Run in PowerShell.

Latest stable release

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.ps1)))
```

Install a specific release

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.ps1))) -Revision v0.2.1
```

Install the current build of a branch

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.ps1))) -Revision main
```

### Verify the installation

Open a new terminal. Check the version and available commands.

```sh
vaibe --version
```

```sh
vaibe --help
```

If the wrong executable starts, check `command -v vaibe` or `Get-Command vaibe`. For team work look for `device` and `message`. If a development branch package is unavailable or out of date, [build from source](#build-from-source) and use `bin/vaibe` from that checkout.

### Optional user setup

The commands above install the CLI without changing agent profiles. If you want an agent to recognize vAIbe-OS in an empty folder, run one of these commands **after** installation, as your regular user. Skip this step if you only need the CLI.

**Codex**

```sh
vaibe agent install codex
```

**Claude Code**

```sh
vaibe agent install claude
```

**Both profiles**

```sh
vaibe agent install codex claude
```

This writes a marked block in the selected profile's `AGENTS.md` (Codex) or `CLAUDE.md` (Claude Code) and installs the `vaibe-start` skill. Profile roots are `CODEX_HOME` or `~/.codex` and `CLAUDE_CONFIG_DIR` or `~/.claude`. The block lists commands and flags so the agent can answer CLI questions before loading any skill or running a command.

Open a new session and ask “Create a vAIbe-OS instance in ~/Projects/work”. The wizard should first ask what you want to do in work through the agent's question tool. If the session has no working question tool, it walks through numbered choices in chat. You can change the folder, name, agents and packages or cancel before creation. For a terminal menu outside the agent, run `vaibe tui` outside an instance.

After upgrading the CLI, repeat the install command for your chosen profiles and open a new session. This updates unmodified managed instructions and skills while preserving text outside the block. The v0.2.0 binary still writes the previous instructions. Use the same or a newer CLI to update or remove a profile.

To uninstall, use `vaibe agent uninstall codex` or `vaibe agent uninstall claude`. Personal text outside the block stays intact. A modified block or skill stops the change so you can save your edits.

To recreate a Codex profile after upgrading from v0.2.0, run these commands with v0.2.1 and open a fresh Codex session.

```sh
vaibe agent uninstall codex
vaibe agent install codex
```

The offline Windows installer bundled in the v0.2.0 ZIP still asks about agent setup. Press Enter there to skip it.

## Try a personal task

Use Git and a Codex-enabled editor. From a parent directory, create a new folder with the v0.2.0 packages. No server is required.

```sh
vaibe instance new --harness codex --core github.com/vaibe-os/core@v0.2.0 --package github.com/vaibe-os/project-management@v0.2.0 personal
```

Open the entire `personal` folder in the editor. In its terminal, run the following command and look for `codex` marked `enabled`.

```sh
vaibe harness list
```

1. Ask your agent to create a project called **Workshop** with a task called **outline**. Open the task and check the goal together.
2. Ask it to work on the task. “Plan a 20-minute workshop on giving feedback. Reserve the last five minutes for questions. Save a timed agenda in `results/v1/agenda.md` inside the task and wait for my review.”
3. Open `projects/Workshop/tasks/001-outline/results/v1/agenda.md` if this is your first task. Check that the activities take 15 minutes and questions take five.
4. Start a new chat in the same folder. Ask the agent to read the decision and the agenda, shorten the workshop to 15 minutes and save a separate v2. Check that v2 still leaves five minutes for questions and v1 is unchanged. Anyone with the files can compare the two versions.

## Try a team handoff

Use CLI v0.2.1 with the v0.2.0 packages. Start with one question and two projects, Support and Engineering. Decide who may read the question, who will check the evidence and who may respond to the customer. Each enrolled member of either instance can read the exchange. Keep personal notes and credentials out of it.

1. An operator [deploys the server](docs/network.md#deploy-with-docker-compose). A maintainer of both GitLab projects registers the two instances, enables both directions, checks each employee's GitLab membership and matching member card, and privately issues a separate invitation per device. Follow [access and onboarding](docs/network.md#access-and-onboarding). A grant to view the panel is separate from enrollment.
2. In each local instance folder, run `vaibe device join` and paste the invitation at the hidden prompt. Run `vaibe device status` and check the project and member.
3. In Support, save “R-104 shows no payment. What can we confirm before replying?” in `request.md`. Send it with `vaibe message send --to 2 --file request.md`. Replace 2 with Engineering's project ID.
4. In Engineering, run `vaibe message inbox --pending`. Use the actual message ID in place of 101. Run `vaibe message read 101`. Put the reason for taking the request in `reason.md` and run `vaibe message decide --decision accepted --file reason.md 101`.
5. Check the tracker with your own access. In this example a consultant reports that the last sync ran at 10:12, before payment. Save that source, the unknown cause and the next check in `result.md`. Run `vaibe message reply --file result.md 101`.
6. In Support, run `vaibe message inbox`. Check that the result refers to the original request, then review the wording before replying to the customer. The timestamp alone explains neither the cause nor the fix date.

See [message commands](#connect-instances) for clarification, retries and revocation.

## More installation options

### Manual downloads

Download stable installers from [GitHub Releases](https://github.com/vaibe-os/cli/releases).
Branch installers are downloaded from the public GitHub package
`ghcr.io/vaibe-os/cli-installer` once CI has published the current commit.
On Linux and macOS, branch installation uses `python3` or `jq` to read registry
metadata.
Git-backed packages require Git on your PATH.

### Docker

The public Linux amd64 image includes the full CLI and Git.

```sh
docker run --rm ghcr.io/vaibe-os/cli:latest --version
docker run --rm ghcr.io/vaibe-os/cli:main --version
```

Use a release tag such as `v0.2.1` once its image has been published to pin
the Docker version. To operate on files in a checkout, mount it at
`/workspace`. See [Deploy with Docker Compose](docs/network.md#deploy-with-docker-compose)
for the team service.

## YouTrack for an active task

With the matching packages installed, `vaibe run youtrack context get --task projects/Example/tasks/001-review` reads linked issues and comments. A partial failure retains verified records. `vaibe youtrack --task projects/Example/tasks/001-review` previews a single employee action from JSON on stdin. The separate `--confirm` flag authorizes that specific write. The interpreter has no write capability. See [employee actions](https://github.com/vaibe-os/youtrack/blob/main/skills/youtrack-context/references/actions.md) for the input format, operation markers and reconciliation limits.

## Build from source

Check out the [CLI repository](https://github.com/vaibe-os/cli) at the same revision as the server. In the repository root, use Go 1.27 or later and Make.

```sh
make build
make test
```

## Use the terminal interface

```sh
vaibe tui
```

Choose **Create an instance** in an ordinary directory. Review the folder, name, agents and packages. Select a field to edit it, press Esc to cancel or choose **Create instance** to write the files. In an instance,
use **Harnesses**, **Packages** or **Advanced**. Team setup lives in the web panel.

Use the arrow keys to choose an action and **Enter** to continue. Use **Esc**
to go back and **Ctrl+C** to cancel a running operation. Press **q** or **й**
outside text fields to quit. Terminals that report physical keys also support
the same key in other layouts.

## Create an instance

```sh
vaibe instance new my-instance
vaibe instance new --harness cursor --harness codex --package project-management my-workspace
vaibe instance new --name "My Workspace" --core ../core my-workspace
```

Core supplies shared skills, rules and checks. Add `project-management` for projects, tasks, people and plans now or later. Open the exact folder printed on success. Run `vaibe instance info` in its terminal to verify the root, agents, available skills and a first prompt. When moving the workspace, keep your data, the manifest and access to its package sources. In a clone run `vaibe package install` from the root to restore missing files.

Run `instance new` with a folder that does not exist yet. The instance name defaults to the
folder name. The default core dependency is
`github.com/vaibe-os/core@main`. Git sources require Git on your PATH. Append
`@<tag-or-branch>` to select a revision, or omit it to use the repository's default
branch. Local directories without a revision are copied from disk. Relative
local paths are entered from the current directory and saved relative to the
instance directory.

Repeat `--harness` and `--package` to select several harnesses or packages.
`project-management` installs the official project management package from
`vaibe-os/project-management` and creates the built-in agent's member
card at `members/vaibe-os/` if it is missing. The package flag also accepts local or
Git sources. Enabled harnesses are generated after the selected packages
are installed.

The instance manifest is saved as `vaibe.yaml`. Put instance-specific skills,
rules, agents, MCPs, and commands in `.vaibe/instance/`. The selected core is
copied into `.vaibe/packages/<package-name>/`, which is covered by the instance's
`.gitignore`.

## Install packages

Run these commands inside an instance:

```sh
vaibe package install
vaibe package install project-management
vaibe package install ../shared-skills
vaibe package install https://github.com/example/shared-skills.git@v1.0.0
```

With no source, the command installs missing dependencies from `vaibe.yaml` and
refreshes installed packages that track a Git branch, including the default
branch when the Git source has no revision. Packages pinned to tags keep their
installed copy.
With a source, it installs the package and adds the dependency to the manifest.
To switch revisions, install the same source with the new tag or branch. The
manifest entry is updated in place.
Both forms build editor schemas and regenerate native files if the instance has any enabled harnesses. The command reports which harnesses were refreshed or that none are enabled. If activation fails, the dependency may already be installed. Inspect `vaibe instance guards --format json` before retrying. Review nested Git repositories and hand edits before replacement. During creation an optional GETTING_STARTED.md from the selected core is copied once to the instance root. Updates leave it alone.
The package's own `vaibe.yaml` supplies its name under `.vaibe/packages/`.
Relative sources in the manifest are resolved from the instance root. When
adding a package, the path you enter is relative to your current directory.

Run `vaibe package list` offline to see versions and the Git commits recorded at installation. Local directories without a revision have a SHA-256 snapshot of the copied files. Older caches can show an unrecorded revision. Resolving a pinned remote tag during installation may still need network access.

## Check an instance

```sh
vaibe instance guards
vaibe instance guards --format json
vaibe instance guards --verbose
vaibe instance guards --format json --verbose
```

The command runs declarative checks from the active packages and
`.vaibe/instance/guards/` without modifying the workspace. Core checks resource
entrypoints, skill frontmatter, links, harness drift, and tracked paths. It
reports changes to knowledge, source freshness, and glossary coverage as
warnings. The project-management package checks projects and tasks. Exit code `0` means
the run completed without errors, `1` means a guard found an error-level
violation, and `2` means a check could not run or a definition was invalid.
Warning-level findings alone use exit code `0`. No guard definitions means incomplete execution (exit 2). The optional JSON field `recommendation` is a hint, never a command. Resolve `review` conflicts first. For trusted missing dependencies use `vaibe package install` (`package-install`). Otherwise use `vaibe schema build` (`schema-build`) or `vaibe harness install` (`harness-install`) as indicated, then rerun guards.

Git checks require no remote. Without a worktree both path checks skip. After `git init`, stage the paths you want checked. `portable-paths` only sees the index under the instance root. `knowledge-deletions` compares tracked knowledge against HEAD after the first local commit. A parent worktree counts. A broken Git marker causes a run error. Expected skips appear with reasons in text and in the JSON `skipped` array, outside `checks_run`, and do not cause failure.

Use `--verbose` to see each guard's status (`passed`, `skipped`, `warning`, `failed`, or
`incomplete`), its manifest path, and its finding count. In JSON, these details
appear in the `checks` array.

## Prepare team repositories

Create the instance folders first. Run `vaibe repository init team engineering` to initialize local Git repositories. Existing worktrees and edits stay intact. Review `git status` and commit selected files locally on `main`. You can pause here. Preview each destination without contacting the hosting service.

```sh
vaibe repository publish --provider gitlab team https://gitlab.example.org/studio/team
```

Only after a person approves the destination and commit, repeat with `--confirm` before the folder. Use `--provider github` for `gh`, `--provider gitlab` for `glab` or `--provider gitea --login NAME` for `tea` with `tea api` support. Configure the hosting CLI and Git HTTPS credentials. Each invocation returns one verified project URL. The client checks private visibility, permission and the origin address, pushes only the committed revision without force, then verifies remote `main`. If creation succeeded but setup stopped before adding origin, inspect the project and resume with `--existing --confirm`. Uncommitted edits stay local.

## Connect instances

Run `vaibe server` with a separate PostgreSQL database and persistent checkouts.
See [Server configuration, access and recovery](docs/network.md). Local instance
commands require neither a running server nor a database.

Open the intended instance folder. Run `vaibe device join` and paste its personal invitation at the hidden prompt. Use `vaibe device status` to check the locally registered project, card and device. Keep invitation links out of commands and shell history. Use HTTPS except on loopback. A lost enrollment response can be retried with the same link within 15 minutes. Revoke a lost device in the panel. Use `vaibe device forget --confirm` to discard the local credential before reconnecting.

```sh
vaibe message inbox --pending
vaibe message inbox
vaibe message send --to 2 --file request.txt
vaibe message comment --file question.txt 101
vaibe message read 103
vaibe message decide --decision accepted --file reason.txt 101
vaibe message reply --file result.txt 101
```

Start with `--pending` for routine checks. The [server guide](docs/network.md#device-protocol) describes pending comments and maintainer commands for drafts and links. Use actual project and message IDs. Text defaults to standard input. The JSON inbox shows both directions, comments, decisions and linked results. Only `read` marks an entry. Use `rejected` to decline with a reason. The device secret and operation keys stay under `vaibe/devices` in the OS user configuration directory, outside Git, scoped to the absolute instance folder. After a move enroll the new location. No local database is needed.

Repeating the same operation with identical input on that device reuses its saved UUID, including after a lost response. To intentionally repeat identical content, supply a fresh UUID with `--key` before the positional ID and retain it. To retry from a second device of the same member, supply the original UUID and exact input. Check [the protocol](docs/network.md#device-protocol) on conflict.

## Configure harnesses

```sh
vaibe harness available
vaibe harness add cursor
vaibe harness list
vaibe harness install
vaibe harness del cursor
```

`available` lists Claude Code, Codex, Cursor, Kilo, Kimi Code, Kodik, OpenCode,
and Qwen Code. The other commands
operate on the current instance. `add` enables a harness and preserves its
options. Set `enabled: false` in `vaibe.yaml` to pause it. `del` removes its
configuration.

Omitted options default to `use_rules: false` and `use_full: false`.
`install` creates the default instructions file for an enabled harness even
when the instance provides only skills. With native rules enabled, each
canonical rule generates a native rule file.

```yaml
harnesses:
  cursor:
    enabled: true
    options:
      use_rules: true
  kilo:
    enabled: false
    options:
      use_rules: true
      use_full: true
```

Run `install` after changing the manifest or canonical resources. It reads
`core` first, the other declared and installed packages in alphabetical order, then
`.vaibe/instance/`. Later resources override earlier resources of the same kind
and name. The selected core declares reserved rule names in `protected_rules`. Only enabled harnesses
produce files.

Rules are emitted in layer order: `core` (0), other packages (1), then the
instance (2). Set `rule.order` in a rule's `vaibe.yaml` to place it within
its layer. Lower numbers come first. The range is 0–999 and the default is
999. Rules with the same order are sorted by name. Native rule filenames
encode both values, for example `0-001-ontological-laws.mdc` or
`1-000-project-structure.md`. The same order applies to shared instructions
and to generated Kilo and OpenCode `instructions` arrays.

Resources live in named subdirectories under `rules/`, `skills/`, `agents/`,
`mcps/`, and `commands/`. The default entry files are `RULE.md`, `SKILL.md`,
`AGENT.md`, `MCP.json`, and `COMMAND.md`. A resource's `vaibe.yaml` can set
`name`, `summary`, and `<kind>.main`. An MCP file describes one server with
`command`, optional `args` and `env`, or with `url` and optional `headers`.

The harness determines where rules and other resources are written:

| Harness | Default instructions | With `use_rules: true` | MCP |
| --- | --- | --- | --- |
| Claude Code (`claude`) | `CLAUDE.md` | `.claude/rules/*.md` | `.mcp.json` |
| Codex (`codex`) | `AGENTS.md` | `AGENTS.md` | `.codex/config.toml` |
| Cursor (`cursor`) | `AGENTS.md` | `.cursor/rules/*.mdc` | `.cursor/mcp.json` |
| Kilo (`kilo`) | `AGENTS.md` | `.kilo/rules/*.md` | `.kilo/kilo.json` |
| Kimi Code (`kimi`) | `.kimi-code/AGENTS.md` | `.kimi-code/AGENTS.md` | `.kimi-code/mcp.json` |
| Kodik (`kodik`) | `AGENTS.md` | `.kodik/rules/*.md` | `.vaibe/var/harnesses/kodik/mcp.json` (import into the Kodik profile) |
| OpenCode (`opencode`) | `AGENTS.md` | `.opencode/rules/*.md` | `.opencode/opencode.json` |
| Qwen Code (`qwen`) | `QWEN.md` | `.qwen/rules/*.md` | `.qwen/settings.json` |

Kilo and OpenCode register their rule files under `instructions` in the same
configuration as their MCP servers. Codex stores skills under `.agents/skills/`
and agents as TOML under `.codex/agents/`. Codex, Kimi Code, and Kodik expose
canonical commands as skills. An explicit `type: "sse"` on a remote MCP source
selects SSE in harnesses that expose this transport.

See the native format references for [Claude Code](https://code.claude.com/docs/en/memory),
[Codex](https://learn.chatgpt.com/docs/agent-configuration/subagents),
[Kimi Code](https://moonshotai.github.io/kimi-code/en/customization/agents),
[Kodik](https://docs.kodik.ru/mcp/configuring.html),
[OpenCode](https://opencode.ai/docs/config),
and [Qwen Code](https://qwenlm.github.io/qwen-code-docs/en/users/features/rules/).

By default, rules include a summary and a reference to the rendered rule in
`.vaibe/var/harnesses/<harness>/rules/`. Set `options.use_full: true` to
include the rendered rule text directly. Cursor uses the canonical rule
`summary` as the `description` in generated `.mdc` frontmatter in both modes.
When two harnesses need different
content in the shared `AGENTS.md`, it points each harness to its own
`AGENTS.md` under `.vaibe/var/harnesses/`.
The installer adds the generated files
and its local index at `.vaibe/var/harness-files.json` to the instance's
`.gitignore`. Commit the canonical
resources, `vaibe.yaml`, and `.gitignore` so others can regenerate the files.
Kilo's `.kilo/kilo.json` is merged with existing settings. vAIbe updates its
rule references and managed MCP entries while preserving other settings.
Installation stops on a conflicting MCP entry or edited generated file.

### Harness-specific Markdown

Use standalone HTML comments to include Markdown only for a particular harness.
Text outside conditional blocks is included for every harness. Blocks can be
nested, and `ELSE` is optional. Comments inside fenced code blocks remain
literal examples.

```markdown
This instruction applies everywhere.

<!-- IF harness == cursor -->
This instruction applies in Cursor.
<!-- ELSE -->
This instruction applies in other harnesses.
<!-- ENDIF -->
```

Conditions apply to rules, skills and their Markdown assets, agents, and
commands. The generator strips the directive comments from rendered content.
Markdown links from rules and skills to canonical rule entry files point to
the active rule rendered for that harness, including instance overrides.
Paths are relative to each generated file, even when multiple harnesses
need separate copies of `AGENTS.md`. Link fragments are preserved.

## Project information

See the [changelog](CHANGELOG.md), [contribution guide](CONTRIBUTING.md), and
[MIT license](LICENSE).
