# Package-owned schemas and upgrades

New instances store one source in `core` and other sources in `dependencies`.
Use `vaibe instance new --core ../core demo` with a local checkout, or pass
a Git source with an explicit revision. The name in the core package controls
its installation directory. The instance selects its role by source. Existing
manifests that list a package named core among dependencies still load.

CLI reads the bootstrap header and package directories before schema loading.
A package may declare `protocol: 1`. Omission supports existing packages.
Only the chosen core may set the effective `protected_rules` list.
For a standalone relay, `vaibe relay init --core ../core` validates the
proposed configuration against a local checkout without creating an instance.

## Register a kind

Declare `package.schemas.directory: ./schemas/` in a package manifest.
Put one Draft 7 YAML document per kind in a flat directory, with filenames
ending in `.schema.yaml`. Declare the literal kind in
`properties.schema.properties.kind.const` and require both schema and kind.
Use document-local JSON pointers for definitions. The loader rejects remote
references and nested IDs. Schema defaults guide writers. Validation never
populates a missing field.

An instance can add a kind in `.vaibe/instance/schemas/` or add fields to
an existing kind using an extension file such as `deadline.schema.yaml`.

```yaml
x-extends: Task
properties:
  deadline:
    type: string
    format: date
```

Fields must be new. A duplicate kind, missing target or duplicate field
fails the build. Installation and explicit rebuilds replace the editor
bundle only after compilation. The CLI loads installed definitions directly
even if a previous editor bundle still exists.

## Inspect and validate

```sh
vaibe schema list
vaibe schema show Task --format json
vaibe schema validate
vaibe schema validate projects/Example/vaibe.yaml
vaibe schema build
```

In an instance, add this association in VS Code or Cursor with YAML support.

```json
{"yaml.schemas": {".vaibe/var/schemas/vaibe.schema.yaml": ["vaibe.yaml", "**/vaibe.yaml"]}}
```

The generated bundle is JSON, a YAML subset. Never edit it by hand.
For the multi-root development workspace use the generated bundle from
a disposable instance containing the local core and the packages under test.

## Migrate a clean checkout

Keep a separate checkout of the original revision for rollback. Install the
compatible CLI first, then select matching core and project-management releases.
Run `vaibe package install`. Review `vaibe schema migrate --format json`,
then use `vaibe schema migrate --apply` on a disposable branch.
The migration moves the legacy core dependency to the root and applies
the exact string mappings in each field's `x-legacy-values`. An unknown
value stops preflight. For an old archived task lacking an outcome, recover
the outcome from its evidence before retrying. No outcome is inferred.
YAML formatting can change. Check the diff, run `vaibe schema validate`,
`vaibe instance guards --format json` and a second preview (expected `[]`).
Reinstall on a clean clone before rollout. A failed write attempts to restore
prior files without overwriting concurrent edits. To revert after a completed
migration, switch back to the original checkout and its pinned CLI and packages.

## Script interface

Declare `package.scripts.directory: ./scripts/` in the package manifest. The package name is the only command namespace.
A named directory holds a Script manifest and a Starlark file.
Use a lowercase kebab-case name matching the directory.

```yaml
schema: {kind: Script, version: 1.0}
name: example
summary: Echo arguments
script:
  runtime: starlark
  main: main.star
  commands:
    echo: {summary: Return arguments}
```

```python
def main(command, input):
    return {"command": command, "arguments": input["args"]}
```

Run `vaibe run <package> example echo hello`. Help is available at each
level. Default output is JSON. Use `--format yaml` before script arguments
for YAML. Commands are discovered from installed packages. Installation and
help do not run code. A Command resource still represents a harness command.

The embedded interpreter has no shell, imports, process environment or
ambient network or filesystem access. Each execution has a 60-second
deadline, five million steps, a 1 MiB source limit, 16 MiB per host result
and 16 MiB final output. These limits do not provide full process isolation.
Install trusted packages only. Script guards declare a script by name in
`guard.script` and use the owning package's guard command. Guard access
is read-only within project and member directories.

The GitLab and YouTrack context commands receive only the selected task's
links and request each issue by index. The host checks endpoints and handles
credentials. Only the selected Core receives server mailbox permissions.
Use `vaibe run core mailbox --help` with the standard Core. Other packages
named core or declaring a mailbox script receive no mailbox capabilities.

On a team server the Core policy runs once per header, using the existing
receipt database. `host("run", package, script, command)` inside that policy
delegates only to the project-management proposal renderer and the configured
MR adapter. The caller cannot supply a URL, shell command, credential or
payload. A child receives scoped data and cannot call another package.
See the [server guide](https://github.com/vaibe-os/core/blob/main/docs/mailbox.md).
