"""Aggregate explicitly selected local transcripts. No transcript content in reports."""
import argparse
import json
import re
from collections import Counter
from datetime import datetime
from pathlib import Path
from statistics import median


def elapsed(intervals):
    end = total = 0
    for start, finish in sorted(intervals):
        total += max(0, finish - max(end, start))
        end = max(end, finish)
    return round(total, 3)


def kodik(text, first, last):
    sections = re.split(r"(?m)^\*\*Пользователь\*\*\s*$", text)[1:]
    blocks = re.split(r"(?m)^\[Использование инструмента: ", "\n".join(sections[first-1:last]))[1:]
    calls, failures = [], 0
    for block in blocks:
        head = block.split("\n---", 1)[0]
        tool = head.split("]", 1)[0]
        failures += int("Статус: Ошибка" in head)
        target = re.search(r"(?ms)^Цель: (.+)", head)
        calls.append((tool, target[1].strip() if target else len(calls)))
    return dict(tools=len(calls), shell=sum(t == "shell" for t, _ in calls),
                repeated=len(calls)-len(set(calls)), errors=failures, model_responses=None,
                questions=None, tool_seconds=None, turn_seconds=None, user_wait_seconds=None)


def codex(text, first, last):
    active, tools, turns, waits, signatures = {}, [], [], [], []
    counts = Counter()
    seen = set()
    turn = 0
    question = start = None
    for line in text.splitlines():
        event = json.loads(line)
        p = event.get("payload") or {}
        k = p.get("type")
        if k == "task_started":
            turn += 1
        if turn < first or last and turn > last:
            continue
        t = datetime.fromisoformat(event["timestamp"].replace("Z", "+00:00")).timestamp()
        if k == "task_started":
            start = t
        elif k == "task_complete" and start is not None:
            turns.append((start, t))
            start = question = None
        elif k == "raw_response_completed":
            rid = p.get("response_id")
            if not rid or rid not in seen:
                counts["responses"] += 1
                seen.add(rid)
        elif k == "user_message" and question is not None and "<send_user_message_question_reply>" in p["message"]:
            waits.append((question, t))
            question = None
        elif k in ("function_call", "custom_tool_call"):
            name = p["name"]
            if name in ("request_user_input", "request_user_input_async"):
                counts["questions"] += 1
                question = t
            elif name != "sleep":
                body = p.get("input", p.get("arguments", ""))
                signatures.append((name, body))
                counts["exec"] += name == "exec"
                counts["shell"] += name == "exec_command"
                counts["shell"] += len(re.findall(r"\btools\.exec_command\s*\(", body))
                active[p["call_id"]] = t
        elif k in ("custom_tool_call_output", "function_call_output") and p["call_id"] in active:
            tools.append((active.pop(p["call_id"]), t))
            counts["failures"] += bool(re.search(r'Process exited with code [1-9]|"exit_code":\s*[1-9]|Script failed', str(p.get("output"))))
    return dict(tools=len(signatures), exec=counts["exec"], shell_sites=counts["shell"],
                repeated=len(signatures)-len(set(signatures)), observed_errors=counts["failures"],
                model_responses=counts["responses"] or None, questions=counts["questions"],
                tool_seconds=None if active else elapsed(tools),
                turn_seconds=elapsed(turns) if turns and start is None else None,
                user_wait_seconds=elapsed(waits) if waits else None)


def aggregate(rows):
    return {k: median(r[k] for r in rows) if all(r[k] is not None for r in rows) else None for k in rows[0]}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("format", choices=("codex", "kodik"))
    parser.add_argument("files", nargs="+", type=Path)
    parser.add_argument("--baseline", nargs="+", type=Path)
    parser.add_argument("--first", type=int, default=1)
    parser.add_argument("--last", type=int)
    args = parser.parse_args()
    if args.first < 1 or args.last is not None and args.last < args.first:
        parser.error("invalid inclusive turn range")
    parse = codex if args.format == "codex" else kodik

    def summarize(files):
        if len(set(f.resolve() for f in files)) != len(files):
            parser.error("use distinct runs")
        try:
            rows = [parse(f.read_text(encoding="utf-8-sig"), args.first, args.last) for f in files]
        except (OSError, ValueError, KeyError, TypeError, AttributeError):
            parser.error("unreadable or invalid local log")
        if not all(r["tools"] for r in rows):
            parser.error("no tool events in the selected range")
        return {"runs": len(rows), "median": aggregate(rows)}

    report = summarize(args.files)
    if args.baseline:
        if len(args.files) < 3 or len(args.baseline) < 3:
            parser.error("comparison requires at least three runs per group")
        if {f.resolve() for f in args.files} & {f.resolve() for f in args.baseline}:
            parser.error("overlapping groups")
        report["baseline"] = summarize(args.baseline)
        report["tool_reduction_percent"] = round(100*(1-report["median"]["tools"]/report["baseline"]["median"]["tools"]), 1)
    print(json.dumps(report, indent=2))
