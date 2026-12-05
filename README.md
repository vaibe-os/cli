# vaibe

Command-line utility for vAIbe OS.

## Install the CLI

Choose **Latest stable** for the most recent tagged release. Choose the
development build for the latest changes from `main`. For browser downloads, see
[Releases](https://github.com/vaibe-os/cli/releases) or the
[main build](https://github.com/vaibe-os/cli/releases/tag/cli-main).

### Debian or Ubuntu amd64

**Latest stable**

```sh
(d=$(mktemp -d) && trap 'rm -rf "$d"' EXIT && chmod 755 "$d" && curl -fsSL https://github.com/vaibe-os/cli/releases/latest/download/vaibe-linux-amd64.deb -o "$d/vaibe-linux-amd64.deb" && sudo apt install "$d/vaibe-linux-amd64.deb")
```

**Development build from `main`**

```sh
(d=$(mktemp -d) && trap 'rm -rf "$d"' EXIT && chmod 755 "$d" && curl -fsSL https://github.com/vaibe-os/cli/releases/download/cli-main/vaibe-linux-amd64.deb -o "$d/vaibe-linux-amd64.deb" && sudo apt install "$d/vaibe-linux-amd64.deb")
```

APT may report a downgrade if you switch from a stable release to `main`.

### macOS (Apple Silicon)

**Latest stable**

```sh
(d=$(mktemp -d) && trap 'rm -rf "$d"' EXIT && curl -fsSL https://github.com/vaibe-os/cli/releases/latest/download/vaibe-macos-arm64.pkg -o "$d/vaibe-macos-arm64.pkg" && sudo installer -pkg "$d/vaibe-macos-arm64.pkg" -target /)
```

**Development build from `main`**

```sh
(d=$(mktemp -d) && trap 'rm -rf "$d"' EXIT && curl -fsSL https://github.com/vaibe-os/cli/releases/download/cli-main/vaibe-macos-arm64.pkg -o "$d/vaibe-macos-arm64.pkg" && sudo installer -pkg "$d/vaibe-macos-arm64.pkg" -target /)
```

The unsigned package installs to `/usr/local/bin`.

### Windows x64 (PowerShell)

**Latest stable**

```powershell
& { $ErrorActionPreference = 'Stop'; $d = (New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid().ToString()))).FullName; try { Invoke-WebRequest -UseBasicParsing 'https://github.com/vaibe-os/cli/releases/latest/download/vaibe-windows-amd64.zip' -OutFile "$d\vaibe.zip"; Expand-Archive "$d\vaibe.zip" -DestinationPath $d; powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$d\install.ps1"; if ($LASTEXITCODE -ne 0) { throw 'vaibe installation failed.' } } finally { Remove-Item -LiteralPath $d -Recurse -Force } }
```

**Development build from `main`**

```powershell
& { $ErrorActionPreference = 'Stop'; $d = (New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid().ToString()))).FullName; try { Invoke-WebRequest -UseBasicParsing 'https://github.com/vaibe-os/cli/releases/download/cli-main/vaibe-windows-amd64.zip' -OutFile "$d\vaibe.zip"; Expand-Archive "$d\vaibe.zip" -DestinationPath $d; powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$d\install.ps1"; if ($LASTEXITCODE -ne 0) { throw 'vaibe installation failed.' } } finally { Remove-Item -LiteralPath $d -Recurse -Force } }
```

The installer adds `%LOCALAPPDATA%\vAIbe OS\bin` to your user PATH. The
execution-policy setting applies only to the installer process. Open a new
terminal after installation.

Run `vaibe --version` to check the installed version.

Git-backed packages require Git on your PATH. The same installers are
available as OCI artifacts in GitHub Packages for automation, under
`ghcr.io/vaibe-os/cli:main`, `:vX.Y.Z`, and `:dev-vX.Y.Z`.

## Build from source

Use Go 1.27 or later.

```sh
make build
make test
```

## Create an instance

```sh
vaibe instance new my-instance
vaibe instance new --name "My Workspace" --core ../core my-workspace
```

Run `instance new` with a folder that does not exist yet. The instance name defaults to the
folder name. The default core dependency is
`github.com/vaibe-os/core@1.0.0`. Git sources require Git on your PATH. Append
`@<tag-or-branch>` to select a revision, or omit it to use the repository's default
branch. Local directories without a revision are copied from disk. Relative
local paths are entered from the current directory and saved relative to the
instance directory.

The instance manifest is saved as `vaibe.yaml`. Put instance-specific skills,
rules, agents, MCPs, and commands in `.vaibe/instance/`. The core package is
copied into `.vaibe/packages/core/`, which is covered by the instance's
`.gitignore`.

## Install packages

Run these commands inside an instance:

```sh
vaibe package install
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
Both forms regenerate native files if the instance has any enabled harnesses.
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
warnings. The project-manager package checks projects and tasks. Exit code `0` means
the run completed without errors, `1` means a guard found an error-level
violation, and `2` means a check could not run or a definition was invalid.
Warning-level findings alone use exit code `0`.

Use `--verbose` to see each guard's status (`passed`, `warning`, `failed`, or
`incomplete`), its manifest path, and its finding count. In JSON, these details
appear in the `checks` array.

## Connect instances

Use `vaibe network join` to connect an instance, `vaibe message send` to
send a message, and `vaibe message inbox` to review incoming messages. See [Inter-instance networking](docs/network.md) for
direct, relay, and full-mesh setup, package-defined types, and task proposals.
Use the [shared team mailbox](docs/network.md#share-a-team-mailbox-across-git-clones)
when several Git clones work under one network identity.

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
and name. The core `ontology`, `manifesto`, `guards`, and
`interactive-patterns` rules are reserved for core. Only enabled harnesses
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
Markdown links from skills to canonical rule entry files are rewritten to
relative links to the rule rendered for that harness.

## Project information

See the [changelog](CHANGELOG.md), [contribution guide](CONTRIBUTING.md), and
[MIT license](LICENSE).
