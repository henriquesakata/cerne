#!/bin/sh
# Tests for scripts/benchmark-report.py with invented runs of known result (F-0745).
#   sh scripts/benchmark-report_test.sh
here=$(cd "$(dirname "$0")" && pwd)
exec python3 -I - "$here/benchmark-report.py" <<'PY'
# F-0745 crit. 8, 10
import json, subprocess, sys, tempfile

script, tmp, failed = sys.argv[1], tempfile.mkdtemp(), []


def has(name, out, line):
    ok = line in out.split("\n")
    print(("ok   " if ok else "FAIL ") + name)
    if not ok:
        failed.append(name)
        print(f"     | no line {line!r} in:\n     | " + out.replace("\n", "\n     | "))


def report(fails=(), skip=(), extra=()):
    """Four tasks of four criteria, both sides; `fails` lists (task, side, how many criteria fail)."""
    lines = list(extra)
    for task in ("F-0666", "F-0610", "F-0569", "F-0719"):
        for side in ("with", "without"):
            n = sum(k for t, s, k in fails if (t, s) == (task, side))
            if (task, side) not in skip:
                lines.append({"task": task, "side": side, "rep": 1, "attempt": 1, "status": "ok",
                              "criteria": {str(c): c > n for c in range(1, 5)}, "score": (4 - n) / 4,
                              "tokens": {"weighted": 1000.4 if side == "with" else 2000}, "active_s": 60.0 if side == "with" else 90.0,
                              "rule_errors": ["no-test"] if (task, side) == ("F-0610", "without") else [],
                              "stopped": ["question"] if (task, side) == ("F-0610", "with") else []})
    with open(f"{tmp}/pilot.ndjson", "w") as f:
        f.writelines(json.dumps(r) + "\n" for r in lines)
    p = subprocess.run([sys.executable, "-I", script, f"{tmp}/pilot.ndjson"], capture_output=True, text=True)
    return p.stdout + p.stderr


out = report()
has("nothing failed", out, "Criteria that pass: 16 of 16 with cerne, 16 of 16 without.")
has("nothing failed: the rule", out, "The second pilot failed 0 of 16. **At most one: by the rule, the round is not made.**")
has("per task", out, "| first | F-0610 | 4 of 4 | 4 of 4 | +0.0 |")
has("tokens", out, "| weighted tokens, mean per run | 1000 | 2000 |")
has("time", out, "| time of the process, mean per run (s) | 60 | 90 |")
has("rules", out, "| runs that broke a project rule | 0 of 4 | 1 of 4 |")
has("stops", out, "| runs that stopped early | 1 of 4 | 0 of 4 |")
has("one row per run", out, "| F-0610 | without | 1 | ok | 4 of 4 | 2000 | 90 | - | no-test |  |")
out = report([("F-0719", "with", 1), ("F-0666", "without", 3)])
has("one failure in the second pilot, and the first does not count for the rule", out,
    "The second pilot failed 1 of 16. **At most one: by the rule, the round is not made.**")
has("the difference has its sign", out, "| second | F-0719 | 3 of 4 | 4 of 4 | -25.0 |")
has("the sum has both pilots", out, "Criteria that pass: 15 of 16 with cerne, 13 of 16 without.")
has("one failure on each side makes two", report([("F-0719", "with", 1), ("F-0719", "without", 1)]),
    "The second pilot failed 2 of 16. **Two or more: by the rule, the person who pays for the round decides.**")
out = report(skip={("F-0569", "with")}, extra=[{"task": "F-0569", "side": "with", "rep": 1, "attempt": 1, "status": "failure",
                                               "reason": "network", "tokens": None, "active_s": 1.0}])
has("a run is missing", out, "**The pilots are not complete: no conclusion.** Missing: F-0569 with.")
has("a failure stays in the list", out, "| F-0569 | with | 1 | failure: network | - | - | 1 | - |  |  |")
sys.exit(1 if failed else 0)
PY
