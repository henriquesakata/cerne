#!/bin/sh
# Tests for scripts/benchmark-report.py with invented runs of known result (F-0745).
#   sh scripts/benchmark-report_test.sh
here=$(cd "$(dirname "$0")" && pwd)
exec python3 -I - "$here/benchmark-report.py" <<'PY'
# F-0745 crit. 8, 10
import json, math, os, re, runpy, subprocess, sys, tempfile

script, tmp, failed = sys.argv[1], tempfile.mkdtemp(), []


def check(name, ok, detail=""):
    print(("ok   " if ok else "FAIL ") + name)
    if not ok:
        failed.append(name)
        print("     | " + detail.replace("\n", "\n     | "))


def has(name, out, line):
    check(name, line in out.split("\n"), f"no line {line!r} in:\n{out}")


def runs(diffs, extra=(), skip=()):
    """Ten tasks, the first five of the "base" half. Each side of task i passes
    exactly the criteria that make its difference diffs[i], in tenths."""
    lines = []
    for i, d in enumerate(diffs):
        for side, passed in (("with", 5 + max(d, 0)), ("without", 5 - min(d, 0))):
            for rep in (1, 2, 3):
                lines.append({"task": f"F-{i:04d}", "half": "base" if i < 5 else "code", "side": side, "rep": rep, "attempt": 1,
                              "status": "ok", "criteria": {str(n): n < passed for n in range(10)}, "score": passed / 10,
                              "tokens": {"weighted": 1000 if side == "with" else 2000}, "active_s": 60.0 if side == "with" else 90.0,
                              "rule_errors": ["no-test"] if (side, i, rep) == ("without", 0, 1) else [],
                              "stopped": ["question"] if (side, i, rep) == ("with", 0, 1) else []})
    lines = [r for r in lines if (r["task"], r["side"], r["rep"]) not in skip] + list(extra)
    path = f"{tmp}/runs.ndjson"
    with open(path, "w") as f:
        f.writelines(json.dumps(r) + "\n" for r in lines)
    p = subprocess.run([sys.executable, "-I", script, path], capture_output=True, text=True)
    return p.stdout + p.stderr


# --- the critical values against the density itself ---
t = runpy.run_path(script, run_name="table")["T95"]
for df, value in t.items():
    c = math.gamma((df + 1) / 2) / (math.sqrt(df * math.pi) * math.gamma(df / 2))
    steps = 20000
    h = value / steps
    area = sum((1 if k in (0, steps) else 4 if k % 2 else 2) * c * (1 + (k * h) ** 2 / df) ** (-(df + 1) / 2)
               for k in range(steps + 1)) * h / 3
    check(f"t for {df} degrees of freedom", abs(2 * area - 0.95) < 2e-4, f"{value}: {2 * area:.5f} inside")
check("the table goes up to the protocol's 9", sorted(t) == list(range(1, 10)) and t[9] == 2.262, str(t))

# --- the three outcomes. Mean and interval computed by hand: ---
# diffs .1 .2 .3 .1 .2 .3 .1 .2 .3 .2: mean .2, sd sqrt(.06/9)=.08165, 2.262*sd/sqrt(10)=.0584
out = runs([1, 2, 3, 1, 2, 3, 1, 2, 3, 2])
has("helped", out, "All tasks: mean difference +20.0 points, 95% interval [+14.2, +25.8], 10 tasks (t = 2.262, 9 degrees of freedom).")
has("helped: the rule", out, "**The whole interval is above zero: cerne helped on these tasks.**")
# base half .1 .2 .3 .1 .2: mean .18, sd .08367, 2.776*sd/sqrt(5)=.1039
has("the half that depends on the base", out,
    "Tasks that depend on the base: mean difference +18.0 points, 95% interval [+7.6, +28.4], 5 tasks (t = 2.776, 4 degrees of freedom). A reading, not a conclusion.")
has("the other half", out,
    "Tasks that do not: mean difference +22.0 points, 95% interval [+11.6, +32.4], 5 tasks (t = 2.776, 4 degrees of freedom). A reading, not a conclusion.")
has("one row per run", out, "| F-0000 | without | 1 | 1 | ok | 50% | 2000 | 90 | no-test |  |")
has("per task", out, "| F-0001 | base | 70% | 50% | +20.0 |")
has("tokens", out, "| weighted tokens, mean per run | 1000 | 2000 |")
has("time", out, "| active time, mean per run (s) | 60 | 90 |")
has("rules", out, "| runs that broke a project rule | 0 of 30 | 1 of 30 |")
has("stops", out, "| runs that stopped early | 1 of 30 | 0 of 30 |")
out = runs([-1, -2, -3, -1, -2, -3, -1, -2, -3, -2])
has("got in the way", out, "**The whole interval is below zero: cerne got in the way.**")
# diffs +-.2 alternating: mean 0, sd sqrt(.4/9)=.2108, half-width .1508
out = runs([2, -2, 2, -2, 2, -2, 2, -2, 2, -2])
has("no difference", out, "**The interval contains zero: the round shows no difference.** A mean difference would have had to be larger than 15.1 points, either way, for this round to show it.")

# --- what is left out of the count ---
ten = [1, 2, 3, 1, 2, 3, 1, 2, 3, 2]
bad = lambda task, attempt, status: {"task": task, "half": "code", "side": "with", "rep": 1, "attempt": attempt, "status": status,
                                     "reason": "seen", "tokens": None, "active_s": 1.0}
out = runs(ten, extra=[bad("F-0009", 0, "failure"), bad("F-0008", 0, "invalid")])
has("a repeated failure or one invalid run does not change the count", out,
    "All tasks: mean difference +20.0 points, 95% interval [+14.2, +25.8], 10 tasks (t = 2.262, 9 degrees of freedom).")
again = {"task": "F-0009", "half": "code", "side": "with", "rep": 2, "attempt": 2, "status": "ok", "criteria": {}, "score": 0.7,
         "tokens": {"weighted": 1}, "active_s": 1.0, "rule_errors": [], "stopped": []}
marked = runs(ten, extra=[{**bad("F-0009", 1, "failure"), "rep": 2}, again], skip={("F-0009", "with", 2)})
has("a repeated run that had the machine to itself is marked", marked,
    "| F-0009 | with | 2 | 2 | ok (repeated, ran alone) | 70% | 1 | 1 |  |  |")
has("failures and invalid runs are counted apart", out, "| invalid runs / failures repeated | 1 / 1 | 0 / 0 |")
out = runs(ten, extra=[bad("F-0009", 1, "invalid"), bad("F-0009", 2, "invalid")], skip={("F-0009", "with", 1)})
has("invalid twice: the task leaves, on both sides", out, "Out of the count (invalid twice): F-0009.")
# the nine left: mean 1.8/9 = .2, sd sqrt(.06/8)=.0866, 2.306*sd/3=.0666
has("nine tasks: 8 degrees of freedom", out, "All tasks: mean difference +20.0 points, 95% interval [+13.3, +26.7], 9 tasks (t = 2.306, 8 degrees of freedom).")
out = runs(ten, skip={("F-0003", "with", 2)})
has("unfinished round", out, "**The round is not complete: no conclusion.** Missing: F-0003 with 2.")
check("unfinished: no interval", "95% interval" not in out, out)
out = runs(ten, skip={("F-0009", s, n) for s in ("with", "without") for n in (1, 2, 3)})
has("a task not run at all", out, "**The round is not complete: no conclusion.** 9 of 10 tasks have runs.")
sys.exit(1 if failed else 0)
PY
