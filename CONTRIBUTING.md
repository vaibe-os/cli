# Contributing to vaibe

Use Go 1.27 or later and Git. Fork the repository, create a branch from
`main`, and open a pull request against `main`.

## Develop and verify

```sh
make build
make test
go vet ./...
```

Format changed Go files with `gofmt`. For CLI changes, check the affected
command's help and run it using the binary from `make build`. Use a temporary
directory for instance or network experiments. See [AGENTS.md](AGENTS.md) for
the repository layout and conventions.

## Open a pull request

Describe the user-visible change and how you verified it. Update the README
or relevant documentation when command syntax or behavior changes. For a bug
report, include the output of `vaibe --version`, your platform, and the steps
to reproduce it. Remove credentials and invitation tokens from examples and
logs.
