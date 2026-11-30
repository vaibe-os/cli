# Agent instructions for vaibe-os/cli

## Project layout

- Use Go 1.27 and `urfave/cli/v3`. Follow the Go layout used by `vaibe-digest` and `vaibe-listener`.
- Keep the executable entry point, root command, and subcommand registration in `cmd/main.go`. Define command names, flags, and help text there.
- Put each subcommand's handler and dependency wiring in its own package under `internal/app/`. Register the package's `Main` function as the command action.
- Put workflows and the interfaces they consume in `internal/usecase/`. Keep domain types in `internal/entity/` free of CLI, YAML, and infrastructure dependencies.
- Put persistence implementations in `internal/adapters/repository/` and integrations such as Git package installation in `internal/drivers/`. Wire concrete implementations from the app layer. Use the `instance new` command as the reference.
- The sibling `vaibe-os/core` repository defines the core package. Check its `vaibe.yaml` and directory layout when changing how the CLI installs core.

## Writing conventions

- Write README content, Go comments, CLI help, and CLI error messages in English.
- Update the README when command usage, flags, or generated files change.

## Verification

- Format changed Go files with `gofmt`.
- Run `make test`, `make build`, and `go vet ./...` after changing Go code.
- For changes to a command, check its help and run it through `bin/vaibe`. Use a temporary destination and a local core package when checking `vaibe instance new`.
