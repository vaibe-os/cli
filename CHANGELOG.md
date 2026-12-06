# Changelog

## v0.10.0 — 2026-12-06

- Add `vaibe tui` with guided instance and relay setup. The available actions follow the current workspace, with choices for harnesses and packages and a list of installed packages.
- Let `vaibe instance new` select harnesses and packages during setup. Resolve official package names through the catalog and leave installed packages out of the add-package choices.
- Add one-line installers for the latest stable release or a revision selected with `--revision` on Linux and macOS or `-Revision` on Windows. Stable installers are GitHub Release assets. Branch builds come from `ghcr.io/vaibe-os/cli-installer`.
- Publish the Linux amd64 CLI Docker image to `ghcr.io/vaibe-os/cli` under the release tag and `latest`. Development builds use the `main` image tag.
- Keep relay configuration in `vaibe.yaml` and runtime data in a separate directory. Start a relay with `--listen` and `--endpoint` or their environment variables. Startup saves the addresses and preserves the existing relay identity.

## v0.9.0 — 2026-12-05

First versioned release of the vAIbe OS CLI.

- Create instances and install packages from Git or local directories. Refresh branch dependencies and regenerate configured harnesses.
- Generate native rules, skills, agents, MCP settings, and commands for supported AI harnesses. Run declarative instance guards with per-check results.
- Connect instances directly or through an HTTPS relay. Relay offices control peer discovery and message delivery.
- Send encrypted messages and share a team inbox and outbox across Git clones. Team administrators can enroll and revoke devices and publish member names to relay peers.
- Install from GitHub Releases on Debian and Ubuntu amd64, macOS Apple Silicon, and Windows x64. Release assets include SHA-256 checksums.
