# vaibe

Command-line utility for vAIbe OS. Requires Go 1.27 or later.

```sh
make build
./bin/vaibe --help
make test
```

## Create an instance

```sh
./bin/vaibe instance new my-instance
./bin/vaibe instance new --name "My Workspace" --core ../core my-workspace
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
The package's own `vaibe.yaml` supplies its name under `.vaibe/packages/`.
Relative sources in the manifest are resolved from the instance root. When
adding a package, the path you enter is relative to your current directory.
