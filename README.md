# vaibe

[![Latest release](https://img.shields.io/github/v/release/vaibe-os/cli)](https://github.com/vaibe-os/cli/releases/latest) [![Package CLI](https://github.com/vaibe-os/cli/actions/workflows/package.yml/badge.svg?branch=main)](https://github.com/vaibe-os/cli/actions/workflows/package.yml)

Command-line utility for vAIbe OS.

See [package schemas and migration](docs/package-schemas.md) for the new core field, schema commands and upgrade procedure.

## Install the CLI

### Linux and macOS

Supports Debian or Ubuntu amd64 and macOS Apple Silicon.

```sh
# Latest stable release
curl -fsSL https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.sh | bash

# Install a specific release
curl -fsSL https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.sh | bash -s -- --revision v0.1.0

# Install the current build of a branch
curl -fsSL https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.sh | bash -s -- --revision main
```

### Windows x64

Run in PowerShell.

```powershell
# Latest stable release
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.ps1)))

# Install a specific release
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.ps1))) -Revision v0.1.0

# Install the current build of a branch
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/vaibe-os/cli/main/scripts/install.ps1))) -Revision main
```

Run `vaibe --version` to check the installed version.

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

Use a release tag such as `v0.1.0` once its image has been published to pin
the Docker version. To operate on files in a checkout, mount it at
`/workspace`. See [Deploy with Docker Compose](docs/network.md#deploy-with-docker-compose)
for a relay service.

## Build from source

Use Go 1.27 or later.

```sh
make build
make test
```

## Use the terminal interface

```sh
vaibe tui
```

In an ordinary directory, choose **Create an instance** or **Set up a relay**.
The instance wizard lets you choose harnesses and packages during setup.

In an instance, choose **Network**, **Harnesses**, or **Packages**. Connect
instances with an invitation link, manage the AI tools used by the workspace,
or install packages from the catalog, a Git URL, or a local directory.
Choose **Installed packages** under **Packages** to see what is available in
the current instance.

In a relay directory, choose **Relay status**, **Invitations**, or **Offices**.
Use `vaibe tui --state-dir <dir>` for a relay with a custom state directory.
The instance and relay menus also have **Advanced** for their CLI commands
and flags.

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

Use `--verbose` to see each guard's status (`passed`, `warning`, `failed`, or
`incomplete`), its manifest path, and its finding count. In JSON, these details
appear in the `checks` array.

## Connect instances

Use `vaibe network join` to connect an instance, `vaibe message send` to
send a message, and `vaibe message inbox` to review incoming messages. See [Inter-instance networking](docs/network.md) for
direct, relay, and full-mesh setup, package-defined types, and task proposals.
Use the [shared team mailbox](docs/network.md#share-a-team-mailbox-across-git-clones)
when several Git clones work under one network identity. On a server already
registered with a managed relay, run `vaibe team serve` and keep
`vaibe message sync --watch` running separately for inter-instance delivery.
Create a single-use link with `vaibe team invite "Alice"`. In the member's
clone, `vaibe network join "$INVITE"` recognizes the team link and enrolls
that device through the same relay. No public mailbox endpoint is needed.
In the server checkout, `vaibe message inbox` and `vaibe message show`
report the current audience and assignee in `team_address` for team mail.
A managed relay can start from `vaibe.yaml` or from addresses supplied through
flags or environment variables. Preserve its runtime directory across deployments.
See [Deploy a relay from Git](docs/network.md#deploy-a-relay-from-git)
and [Deploy with Docker Compose](docs/network.md#deploy-with-docker-compose).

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

## Task clarification

Send new proposals with `vaibe message send --package project-management --type task.proposal --version 2 --visibility assigned --member <member> --file - <peer>`.
Supply title, expected_outcome, requirements and acceptance_criteria as JSON.
The rendered description must fit GitLab. The signed envelope limit is 16 MiB.
A publishing scan of the selected Core tracks explicit clarification comments
on existing drafts. Use `vaibe message inbox` and `vaibe message show` in the
author's own instance. Claim the question, then pass approved JSON with a
text field to `vaibe message decide --package project-management --type task.proposal.answer --version 1 --sender <sender> --lease <lease> --file - <question-id>`.
Question and answer types are linked replies. Only a separate decision
on the root proposal finishes its review. Upgrade the relay before clients.
