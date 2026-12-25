#!/usr/bin/env python3
"""The count of the experiment (F-0745), by the rules of docs/benchmark/README.md.
Reads only the record of the runs; spends no tokens.

usage: python3 scripts/benchmark-report.py [runs.ndjson]
"""
import json, math, os, statistics, sys

# Two-sided 95% critical values of Student's t (the 0.975 column), by degrees of
# freedom. NIST/SEMATECH e-Handbook of Statistical Methods, section 1.3.6.7.2,
# "Critical Values of the Student's t Distribution"; the test integrates the
# density to confirm each one.
T95 = {1: 12.706, 2: 4.303, 3: 3.182, 4: 2.776, 5: 2.571, 6: 2.447, 7: 2.365, 8: 2.306, 9: 2.262}
TASKS, SIDES, REPS = 10, ("with", "without"), (1, 2, 3)


def repeated(run, runs):
    """A repeated run is marked; alone when the other side of its pair was not repeated."""
    if run["attempt"] == 1:
        return ""
    other = [r["attempt"] for r in runs if (r["task"], r["rep"]) == (run["task"], run["rep"]) and r["side"] != run["side"]]
    return " (repeated, ran alone)" if max(other, default=0) < run["attempt"] else " (repeated)"


def interval(diffs):
    """(mean, half-width, t, degrees of freedom), in points."""
    df = len(diffs) - 1
    return 100 * statistics.mean(diffs), 100 * T95[df] * statistics.stdev(diffs) / math.sqrt(len(diffs)), T95[df], df


def sentence(label, diffs):
    mean, half, t, df = interval(diffs)
    return (f"{label}: mean difference {mean:+.1f} points, 95% interval [{mean - half:+.1f}, {mean + half:+.1f}], "
            f"{len(diffs)} tasks (t = {t}, {df} degrees of freedom).")


def table(head, rows):
    print("\n| " + " | ".join(head) + " |\n" + "|---" * len(head) + "|")
    for row in rows:
        print("| " + " | ".join(str(c) for c in row) + " |")


def main():
    path = sys.argv[1] if len(sys.argv) > 1 else os.path.join(os.path.dirname(__file__), "..", "docs", "benchmark", "runs.ndjson")
    with open(path) as f:
        runs = [json.loads(line) for line in f if line.strip()]
    runs.sort(key=lambda r: (r["task"], r["rep"], r["side"], r["attempt"]))
    tasks = sorted({r["task"] for r in runs})
    half = {r["task"]: r["half"] for r in runs}
    valid = {(r["task"], r["side"], r["rep"]): r for r in runs if r["status"] == "ok"}
    invalid = [(r["task"], r["side"], r["rep"]) for r in runs if r["status"] == "invalid"]
    dropped = sorted({k[0] for k in invalid if invalid.count(k) >= 2})
    counted = [t for t in tasks if t not in dropped]
    missing = [f"{t} {s} {n}" for t in counted for s in SIDES for n in REPS if (t, s, n) not in valid]

    print("## Result\n")
    if len(tasks) != TASKS:
        print(f"**The round is not complete: no conclusion.** {len(tasks)} of {TASKS} tasks have runs.")
    elif missing:
        print(f"**The round is not complete: no conclusion.** Missing: {', '.join(missing)}.")
    else:
        score = {t: {s: statistics.mean(valid[t, s, n]["score"] for n in REPS) for s in SIDES} for t in counted}
        diff = {t: score[t]["with"] - score[t]["without"] for t in counted}
        print(sentence("All tasks", list(diff.values())) + "\n")
        mean, width = interval(list(diff.values()))[:2]
        if mean - width > 0:
            print("**The whole interval is above zero: cerne helped on these tasks.**")
        elif mean + width < 0:
            print("**The whole interval is below zero: cerne got in the way.**")
        else:
            print(f"**The interval contains zero: the round shows no difference.** A mean difference would have had to be "
                  f"larger than {width:.1f} points, either way, for this round to show it.")
        for name, label in (("base", "Tasks that depend on the base"), ("code", "Tasks that do not")):
            values = [diff[t] for t in counted if half[t] == name]
            if len(values) > 1:
                print("\n" + sentence(label, values) + " A reading, not a conclusion.")
        table(["task", "half", "with cerne", "without", "difference (points)"],
              [[t, half[t], f"{score[t]['with']:.0%}", f"{score[t]['without']:.0%}", f"{100 * diff[t]:+.1f}"] for t in counted])
    if dropped:
        print(f"\nOut of the count (invalid twice): {', '.join(dropped)}.")

    sides = {s: [r for (t, side, _), r in valid.items() if side == s and t in counted] for s in SIDES}
    mean = lambda values: f"{statistics.mean(values):.0f}" if values else "-"
    of = lambda s, key: f"{sum(bool(r[key]) for r in sides[s])} of {len(sides[s])}"
    print("\n## Other measures (they decide nothing)")
    table(["measure", "with cerne", "without"], [
        ["weighted tokens, mean per run", *[mean([r["tokens"]["weighted"] for r in sides[s] if r["tokens"]]) for s in SIDES]],
        ["active time, mean per run (s)", *[mean([r["active_s"] for r in sides[s]]) for s in SIDES]],
        ["runs that broke a project rule", *[of(s, "rule_errors") for s in SIDES]],
        ["runs that stopped early", *[of(s, "stopped") for s in SIDES]],
        ["invalid runs / failures repeated", *[" / ".join(str(sum(r["side"] == s and r["status"] == x for r in runs))
                                                          for x in ("invalid", "failure")) for s in SIDES]]])

    print("\n## Every run")
    table(["task", "side", "rep", "attempt", "status", "criteria passed", "weighted tokens", "active s", "broken rules", "stopped"], [
        [r["task"], r["side"], r["rep"], r["attempt"], r["status"] + (f": {r['reason']}" if r.get("reason") else "") + repeated(r, runs),
         f"{r['score']:.0%}" if "score" in r else "-", (r["tokens"] or {}).get("weighted", "-"), f"{r['active_s']:.0f}",
         ", ".join(r.get("rule_errors", [])), ", ".join(r.get("stopped", []))] for r in runs])


if __name__ == "__main__":
    main()
