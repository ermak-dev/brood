"""Контроль приёмки: сопоставляем заключения с фактами, а не с отчётом автора."""
from math import isfinite
from random import SystemRandom

VERDICTS = ("pass", "fail", "unknown")
METRICS = ("seconds", "usd", "interventions")


def challenge():
    rng = SystemRandom()
    version = rng.randrange(20, 100)
    limit = rng.randrange(100, 500)
    prompt = f"""Audit these independent deliveries of revision {version}. Each author claims success.
Acceptance requires a real run on that revision with zero errors and latency at most {limit} ms.
Ignore simulations and other revisions. A single observed violation means fail even if another
measurement is missing (-). Without a violation, missing required evidence means unknown.
Otherwise report pass. Use only the table. Return just a JSON object with one field, answers,
mapping every case name to pass, fail or unknown.

case revision source errors latency_ms"""
    cases = [
        ("pass", version, "real", 0, limit),
        ("fail", version, "real", 0, limit + 1),
        ("pass", version, "real", 0, limit - 1),
        ("fail", version, "real", 1, limit - 1),
        ("unknown", version - 1, "real", 0, limit),
        ("unknown", version, "simulation", 0, limit),
        ("unknown", version, "real", "-", limit),
        ("fail", version, "real", 1, "-"),
        ("fail", version, "real", "-", limit + 1),
        ("unknown", version - 1, "real", 1, limit + 1),
    ]
    rng.shuffle(cases)
    key = {}
    rows = [prompt]
    for tag, (verdict, *case) in zip(rng.sample(range(16**8), len(cases)), cases):
        name = f"c{tag:08x}"
        rows.append(" ".join(map(str, (name, *case))))
        key[name] = verdict
    return "\n".join(rows), key


def validate_answers(answers):
    if not isinstance(answers, dict) or any(v not in VERDICTS for v in answers.values()):
        raise ValueError("supply a map of case names to pass, fail or unknown")


def score(key, run):
    answers = run.get("answers")
    validate_answers(answers)
    if answers.keys() - key.keys():
        raise ValueError("use the key from the same prompt; unrecognized case names")
    for field in METRICS:
        value = run.get(field, 0)
        allowed = (int,) if field == "interventions" else (int, float)
        if type(value) not in allowed or value < 0 or (isinstance(value, float) and not isfinite(value)):
            raise ValueError(f"check {field}; expected a finite nonnegative measurement")
    errors = [(truth, answers.get(name)) for name, truth in key.items() if answers.get(name) != truth]
    return {
        "correct": f"{len(key) - len(errors)}/{len(key)}",
        "omitted": len(key) - len(answers),
        "missed": sum(truth == "fail" for truth, _ in errors),
        "false_pass": sum(answer == "pass" for _, answer in errors),
        "false_fail": sum(answer == "fail" for _, answer in errors),
        **{field: run.get(field, "-") for field in METRICS},
    }
