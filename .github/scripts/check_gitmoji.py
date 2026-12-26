#!/usr/bin/env python3
"""Check Gitmoji + conventional commit subjects.

Input lines are either `<sha>\t<subject>` from `git log` or a bare PR title.
Merge commits created by GitHub are ignored.
"""

import re
import sys

TYPES = "feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert"
PREFIX = re.compile(r"^(?:" + TYPES + r")(\([^)]+\))?!?: .+")


def validate(subject):
    parts = subject.split(" ", 1)
    if len(parts) != 2 or not parts[0]:
        return False
    emoji, rest = parts
    # Gitmoji tokens are actual Unicode emoji/symbols, not ASCII aliases.
    if ord(emoji[0]) < 0x2190:
        return False
    return PREFIX.match(rest) is not None


def main():
    failed = False
    for raw in sys.stdin:
        line = raw.rstrip("\r\n")
        if not line:
            continue
        if "\t" in line:
            sha, subject = line.split("\t", 1)
        else:
            sha, subject = "PR", line
        if subject.startswith("Merge "):
            continue
        if not validate(subject):
            print(
                f"::error::Commit {sha[:12]} must use gitmoji + type prefix: {subject}"
            )
            failed = True
    raise SystemExit(1 if failed else 0)


if __name__ == "__main__":
    main()
