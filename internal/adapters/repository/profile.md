## vAIbe-OS

Use the built-in reference below directly, even without a skill. No preliminary shell commands, PATH lookup, version or help probes, or web search. Only diagnose a specific failure or answer an explicit request for diagnostics. Ask before installing anything.

For a new instance, start the interactive wizard immediately, even when given a folder. Keep the path and current agent. **First interaction** — call the native question tool (Codex `request_user_input` or `request_user_input_async`, Claude Code `AskUserQuestion`, or the exposed equivalent). Ask what the person wants to do first, with selectable outcomes such as organizing notes, managing projects and tasks, or coordinating a team, plus help choosing. Wait. Never open with a command, package names, a prose question or a folder check. Use `vaibe-start` for the walkthrough when available.

One decision per step in the user's language. Reuse answers, explain the consequence, allow custom answers, changes and cancellation. Only if no question tool works, run the same wizard in chat, one numbered choice per turn, with a way back. Review folder, name, agents and packages together. Require explicit Create before writing. Silence never confirms. For an existing instance use its own root and `core-setup` when available.

### CLI reference

Prefix each line with `vaibe`. Brackets mean optional, ... means repeatable, | separates alternatives. `--help` (`-h`) and root `--version` (`-v`) are for explicit requests. Put flags before positional arguments. Run instance operations in the intended root.

```text
instance new [--name NAME] [--core SOURCE] [--harness AGENT]... [--package SOURCE]... FOLDER
instance info
instance guards [--format text|json] [--verbose]
package list
package install [SOURCE]
harness available
harness list
harness add AGENT
harness del AGENT
harness install
agent install PROFILE [PROFILE]
agent uninstall PROFILE [PROFILE]
tui
schema list [--format yaml|json]
schema show [--format yaml|json] KIND
schema build [--format yaml|json]
schema validate [--format yaml|json] [FILE]
schema migrate [--format yaml|json] [--apply]
repository init FOLDER [FOLDER...]
repository publish --provider github|gitlab|gitea [--login TEA_LOGIN] [--existing] [--confirm] FOLDER HTTPS_URL
server [--listen ADDRESS] [--data DIRECTORY] [--recovery]
device join
device status
device forget [--confirm]
message inbox [--pending]
message send --to PROJECT_ID [--key UUID] [--file FILE]
message comment [--key UUID] [--file FILE] ID
message read [--key UUID] ID
message decide --decision accepted|rejected [--key UUID] [--file FILE] ID
message reply [--key UUID] [--file FILE] ID
message publish [--key UUID] ID
message link --path PATH --revision REVISION --source SOURCE --issue ISSUE [--key UUID]
youtrack --task DIRECTORY [--confirm]
run PACKAGE COMMAND SUBCOMMAND [--format json|yaml] [ARGS...]
```

- A new folder gets Core by default. SOURCE is a path, Git URL or official add-on (project-management, gitlab, youtrack), optionally suffixed with @revision. Omit SOURCE on package install to restore or refresh dependencies.
- AGENT selects instance files for claude, codex, cursor, kilo, kimi, kodik, opencode or qwen. PROFILE is codex or claude for global instructions. `tui` is a separate user-operated terminal UI.
- `run` depends on installed packages. For gitlab or youtrack use `context get|check [--task DIRECTORY] [--format json|yaml]` or `context login --host HTTPS_ORIGIN [--token-stdin] [--replace]` after the package name. Keep tokens and device invitations out of chat and arguments.
- Message text reads from stdin by default or --file. YouTrack previews JSON from stdin. Review before --apply or --confirm. Get explicit permission before publication or external writes.
