#!/usr/bin/env python3
"""The count of the two pilots (F-0745), by the rules of docs/benchmark/README.md.
Reads only the record of the runs; spends no tokens.

usage: python3 scripts/benchmark-report.py [pilot.ndjson]
"""
import json, os, statistics, sys

PILOTS = {"first": ("F-0666", "F-0610"), "second": ("F-0569", "F-0719")}
SIDES = ("with", "without")


def table(head, rows):
    print("\n| " + " | ".join(head) + " |\n" + "|---" * len(head) + "|")
    for row in rows:
        print("| " + " | ".join(str(c) for c in row) + " |")


def of(values):
    values = list(values)
    return f"{sum(map(bool, values))} of {len(values)}"


def main():
    path = sys.argv[1] if len(sys.argv) > 1 else os.path.join(os.path.dirname(__file__), "..", "docs", "benchmark", "pilot.ndjson")
    with open(path) as f:
        runs = [json.loads(line) for line in f if line.strip()]
    ok = {(r["task"], r["side"]): r for r in runs if r["status"] == "ok"}
    tasks = [(pilot, t) for pilot, names in PILOTS.items() for t in names]
    missing = [f"{t} {s}" for _, t in tasks for s in SIDES if (t, s) not in ok]

    print("## Result\n")
    if missing:
        print(f"**The pilots are not complete: no conclusion.** Missing: {', '.join(missing)}.")
    else:
        marks = lambda side, pilots=PILOTS: [v for p, t in tasks if p in pilots for v in ok[t, side]["criteria"].values()]
        failed = sum(not v for s in SIDES for v in marks(s, ("second",)))
        print(f"Criteria that pass: {of(marks('with'))} with cerne, {of(marks('without'))} without.\n")
        print(f"The second pilot failed {failed} of {sum(len(marks(s, ('second',))) for s in SIDES)}. "
              + ("**At most one: by the rule, the round is not made.**" if failed <= 1
                 else "**Two or more: by the rule, the person who pays for the round decides.**"))
        table(["pilot", "task", "with cerne", "without", "difference (points)"],
              [[p, t, *[of(ok[t, s]["criteria"].values()) for s in SIDES], f"{100 * (ok[t, 'with']['score'] - ok[t, 'without']['score']):+.1f}"]
               for p, t in tasks])

    side = {s: [r for (_, x), r in ok.items() if x == s] for s in SIDES}
    mean = lambda values: f"{statistics.mean(values):.0f}" if values else "-"
    print("\n## Other measures (they decide nothing)")
    table(["measure", "with cerne", "without"], [
        ["weighted tokens, mean per run", *[mean([r["tokens"]["weighted"] for r in side[s]]) for s in SIDES]],
        ["time of the process, mean per run (s)", *[mean([r["active_s"] for r in side[s]]) for s in SIDES]],
        ["runs that broke a project rule", *[of(r["rule_errors"] for r in side[s]) for s in SIDES]],
        ["runs that stopped early", *[of(r["stopped"] for r in side[s]) for s in SIDES]]])

    print("\n## Every run")
    order = {t: n for n, (_, t) in enumerate(tasks)}
    table(["task", "side", "attempt", "status", "criteria", "weighted tokens", "process (s)", "model (s)", "broken rules", "stopped"], [
        [r["task"], r["side"], r["attempt"], r["status"] + (f": {r['reason']}" if r.get("reason") else ""),
         of(r["criteria"].values()) if r.get("criteria") else "-", f"{r['tokens']['weighted']:.0f}" if r.get("tokens") else "-",
         f"{r['active_s']:.0f}", f"{r['model_s']:.0f}" if r.get("model_s") else "-",
         ", ".join(r.get("rule_errors", [])), ", ".join(r.get("stopped", []))]
        for r in sorted(runs, key=lambda r: (order.get(r["task"], 9), r["side"], r["attempt"]))])


if __name__ == "__main__":
    main()
