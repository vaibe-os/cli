---
name: vaibe-start
description: Guide a person through creating a new vAIbe-OS instance step by step, resume setup or help with an existing instance. Works before Core is installed.
---

# Start the setup wizard

For a creation request, **ask the first unanswered question now**. A supplied destination answers only where. Use the user's language. No shell calls, folder inspection, CLI discovery, web search, proposed command or technical preamble before the wizard. Use the CLI reference in the startup instructions.

## Interaction

Call the native question tool for every choice and confirmation. In Codex use `request_user_input`, `request_user_input_async` or its exposed equivalent. In Claude Code use `AskUserQuestion`. Send one question, then wait for the actual answer. Do not copy the options into prose. A receipt, dismissal, timeout or default gives no consent.

Only when no equivalent tool works, keep the same steps in chat. Ask one numbered question with short choices, accept a number or free text and stop for the reply. If the person wants a separate terminal UI, they can open `vaibe tui` outside an instance. Never start a terminal UI the person cannot control.

## New instance

1. **First outcome.** For “Create an instance in ~/Projects/work” the first interaction is a form titled “What would you like to do first in work?” Offer “Organize notes and knowledge”, “Manage projects and tasks”, “Coordinate a team” and “Help me choose”. Translate the form. Accept another goal or cancellation. If the goal is broad, ask about one concrete task before choosing tools.
2. **Fit.** Explain in one sentence how an instance (a folder of shared instructions and work files) helps with that task. Recommend Core for notes, shared rules, skills and checks. For projects, members, tasks or plans recommend adding project-management. Offer only relevant alternatives, including adding packages later. Ask about gitlab or youtrack only for linked issues. For a team, walk through one handoff first. Show who can read each source, decide which materials need separate instances and agree on members and message directions. Keep a local setup separate from publication.
3. **Location and agents.** Keep a supplied path, including a home-relative path, and default the name to the folder name. Ask for a missing folder. Propose the current agent, with a choice to add or change agents. Explain that each enabled agent gets native files in the instance. Use the global reference for supported names. Never reinstall the global profile as part of creation.
4. **Review.** Show the folder, name, agents, packages and what they enable. Ask through the tool: “Create”, “Change settings”, “Cancel”. On change revisit the selected decision and review again. On a question explain, then return to the pending step. Keep choices in conversation only. On pause resume at the first unanswered step. On cancel stop without writing anything.
5. **Create only after explicit approval.** Run `vaibe instance new` with the reviewed options before the destination. Repeat `--harness` and `--package` per selection. Core is included. Expand a leading ~/ using the user's home and quote paths safely. Never replace an existing folder. On conflict return to location and review again. If the CLI is missing, ask before installing it.
6. **Verify.** Use the exact returned root. Change to it and check `vaibe instance info`. Verify the selected agents and skills. A queued editor request does not prove that the correct folder opened. Offer one next step tied to the chosen outcome. Never publish without separate permission.

## Resume or explain

For an existing instance, reuse known state. If needed, run `vaibe instance info` in the intended folder and use `core-setup` when available. For a clone missing packages, check vaibe.yaml and offer `vaibe package install` from its root. Moving an instance requires the manifest, work files and accessible package sources. For a how-to question, answer from the startup reference without running commands.
