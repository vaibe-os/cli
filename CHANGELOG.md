# Changelog

## [Unreleased]

## [0.2.1] — 2026-12-24

### Changed

- Start instance creation with interactive choices in Codex and Claude Code. Include the CLI command and flag reference in the global startup instructions and upgrade unmodified v0.2.0 profiles on repeat agent install.
- Rename the agent profile removal command to `vaibe agent uninstall`. It accepts codex, claude or both names and recognizes profiles installed by v0.2.0.
- Finish CLI installation without prompting for an agent or modifying user profiles. Run `vaibe agent install` separately with the desired profile names. Show full examples in CLI help and on missing or invalid arguments.

## [0.2.0] — 2026-12-24

### Added

- Read linked YouTrack comments and support separate employee previews and verified writes for corrections, comments and status conflicts.
- Select pending conversations on the server before reading message text. Keep UTF-8 documents intact and expose maintainer operations for draft requests and task links.
- Check links in member records and detect empty result files during review.
- Choose Codex or Claude Code startup help, review settings before creation and inspect the active root, skills and installed revisions.
- Prepare local Git repositories and preview private publication through GitHub, GitLab or Gitea CLIs.
- Join a device from a private link and use the team API for messages, comments, read receipts, decisions and linked results.

### Changed

- Link to the English and Russian guides at os.vaibe.studio.
- Guide new users from installation to a reviewed personal task or a verified team exchange, with separate stable and development instructions.
- Replace relay, team and mailbox processes with one PostgreSQL-backed server, encrypted discussions, scoped devices and a status panel. The old SQLite files and commands are not supported.
- Report skipped Git checks separately from completed checks and execution errors.

## [0.1.0] — 2026-12-23

### Added

- Create and check instances, install packages and exchange messages through a relay.
