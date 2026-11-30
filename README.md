# vaibe

Command-line utility for vAIbe OS. Requires Go 1.27 or later.

```sh
make build
./bin/vaibe --help
make test
```

## Create an instance

```sh
./bin/vaibe new my-instance
./bin/vaibe new --name "My Workspace" --core ../core my-workspace
```

Run `new` with a folder that does not exist yet. The instance name defaults to the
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
