"""brood dev eval: compare swarm reports against a private answer key (docs/EVAL.md).

brood dev eval prompt KEY > prompt.txt
brood dev eval compare KEY solo.json pair.json

Share only the prompt. Save each team's JSON response with optional operator
measurements (seconds, usd, interventions) alongside the answers field.
"""
import argparse
import json
import os
from pathlib import Path

from brood.dev.evaluation import challenge, score, validate_answers


def unique_fields(pairs):
    fields = dict(pairs)
    if len(fields) != len(pairs):
        raise ValueError("remove duplicate JSON fields")
    return fields


def read(path):
    data = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=unique_fields)
    if not isinstance(data, dict) or not data:
        raise ValueError("supply a nonempty JSON object")
    return data


def main(argv):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    actions = parser.add_subparsers(required=True, dest="action")
    actions.add_parser("prompt").add_argument("key", type=Path)
    compare = actions.add_parser("compare")
    compare.add_argument("key", type=Path)
    compare.add_argument("runs", nargs="+", type=Path)
    args = parser.parse_args(argv)
    if args.action == "prompt":
        prompt, key = challenge()
        try:
            fd = os.open(args.key, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        except FileExistsError:
            raise RuntimeError(f"{args.key} already exists. Nothing changed; choose a new key path.") from None
        with os.fdopen(fd, "w", encoding="utf-8") as file:
            json.dump(key, file)
        print(prompt)
        return

    path = args.key
    rows = []
    try:
        key = read(path)
        validate_answers(key)
        for path in args.runs:
            rows.append({"team": path.stem, **score(key, read(path))})
    except (ValueError, RecursionError) as exc:
        raise RuntimeError(f"Cannot compare {path}: {exc}. Check the input and retry.") from exc
    print(*rows[0], sep="\t")
    for row in rows:
        print(*row.values(), sep="\t")
