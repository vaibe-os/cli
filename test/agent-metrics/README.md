# Local agent measurements

Run from this directory. Input is a local Codex JSONL session or a Russian Kodik Markdown export. Keep the original logs outside the repository. No network, tokens, IDE hooks or workspace scans are required.

```sh
uv run --offline --no-project main.py kodik /path/to/chat.md --first 1 --last 2
uv run --offline --no-project main.py codex after1.jsonl after2.jsonl after3.jsonl --baseline before1.jsonl before2.jsonl before3.jsonl
uv run --offline --no-project python -m unittest
```

Choose the same IDE, model, permissions, language, machine and input on each side. Use fresh instances and conversations. Compare three independent runs per version. Pass one file per run and select the inclusive turn range if needed. Codex turns start at task_started. Kodik sections start at the user heading. Compare full workflows when the number of turns changes.

1. In a clean Windows Kodik instance named «Проекты ADR», ask «Установи управление проектами». Verify activation without manual edits or nested Git. Count all retries until the extension is usable. Target at most ten tool calls.
2. Ask the agent to create a training project and a materials inventory task. Verify the three task files, source preservation and passing guards.
3. In an isolated team fixture send a complete proposal. Ask about using the main domain, then confirm /medicine/. Accept into the original review, merge after approval and verify one final result. Measure sender and recipient sessions separately. No production mail.

Compare the median tool count with a target reduction of 30%. Reject any improvement that skips a required check, loses content or changes consent. Historical one-off logs establish reference values only.

Codex tool count excludes questions and sleep calls. exec counts orchestration calls. shell_sites counts literal shell call sites in the tool input, not executions inside loops or helpers. observed_errors counts outputs containing a recognized failure marker and may include expected failures. model_responses counts recorded completions, not billable API requests. tool_seconds merges overlapping execution intervals. turn_seconds merges complete turn intervals. user_wait_seconds measures matched question/reply windows which can overlap ongoing work. Do not subtract these blindly. Kodik tools counts exported tool records and errors uses recorded status. Repeats use identical invocation text or exported target and can include intentional rechecks. Missing measurements are null.
