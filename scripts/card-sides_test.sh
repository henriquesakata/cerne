#!/bin/sh
# Tests for scripts/card-sides.py with an invented backend and invented transcripts (F-0787).
#   sh scripts/card-sides_test.sh
here=$(cd "$(dirname "$0")" && pwd)
exec python3 -I - "$here/card-sides.py" <<'PY'
import json, os, subprocess, sys, tempfile

script, root, failed = sys.argv[1], os.path.realpath(tempfile.mkdtemp()), []
SINCE, RECRUIT, UNTIL = "2026-01-10T00:00:00Z", "2026-02-10T00:00:00Z", "2026-02-17T00:00:00Z"


def check(name, got, want):
    ok = got == want
    print(("ok   " if ok else "FAIL ") + name)
    if not ok:
        failed.append(name)
        print(f"     | got  {got!r}\n     | want {want!r}")


def t(day, clock="12:00:00"):
    """Day 1 is 2026-01-01; day 32 is 2026-02-01."""
    return f"2026-{1 + (day - 1) // 31:02d}-{1 + (day - 1) % 31:02d}T{clock}Z"


class World:
    def __init__(self):
        self.dir = tempfile.mkdtemp(dir=root)
        self.backend, self.transcripts, self.repo = (f"{self.dir}/{n}" for n in ("backend", "transcripts", "repo"))
        self.commits, self.events, self.parents, self.runs = {}, [], {}, []

    def doc(self, at, card, name, text):
        self.commits.setdefault(at, {})[f"content/features/{card}/{name}.md"] = text

    def event(self, at, card, kind, **payload):
        self.events.append({"at": at, "entity_id": card, "type": kind, "payload": payload or None})

    def transcript(self, description, at, lines=(), agent="dev", cwd="{repo}/.claude/worktrees/w", brief="build it", project="proj"):
        self.runs.append((project, description, agent, cwd, [{"type": "user", "timestamp": at, "message": {"content": brief}}, *lines]))

    def build(self):
        env = {**os.environ, "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t",
               "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"}
        for d in (self.backend + "/events", self.backend + "/entities/features", self.transcripts, self.repo + "/.git"):
            os.makedirs(d)
        git = lambda *a, at=None: subprocess.run(["git", "-C", self.backend, *a], check=True, capture_output=True,
                                                 env={**env, **({"GIT_AUTHOR_DATE": at, "GIT_COMMITTER_DATE": at} if at else {})})
        git("init", "-q")
        for at, files in sorted(self.commits.items()):
            for path, text in files.items():
                os.makedirs(os.path.dirname(f"{self.backend}/{path}"), exist_ok=True)
                open(f"{self.backend}/{path}", "w").write(text)
            git("add", "-A")
            git("commit", "-qm", "doc", at=at)
        with open(f"{self.backend}/events/2026-01.ndjson", "w") as f:  # not in time order, like the real file
            f.writelines(json.dumps(e) + "\n" for e in reversed(self.events))
        for card in {e["entity_id"] for e in self.events}:
            entity = {"id": card, **({"parent": self.parents[card]} if card in self.parents else {})}
            json.dump(entity, open(f"{self.backend}/entities/features/{card}.json", "w"))
        for n, (project, description, agent, cwd, lines) in enumerate(self.runs):
            d = f"{self.transcripts}/{project}/session/subagents"
            os.makedirs(d, exist_ok=True)
            json.dump({"agentType": agent, "description": description}, open(f"{d}/agent-{n:03d}.meta.json", "w"))
            with open(f"{d}/agent-{n:03d}.jsonl", "w") as f:
                for line in lines:
                    f.write(line if isinstance(line, str) else json.dumps({**line, "cwd": cwd.replace("{repo}", self.repo)}))
                    f.write("\n")
        return self

    def run(self, *extra, backend=None, transcripts=None, repo=None, window=(SINCE, RECRUIT, UNTIL)):
        return subprocess.run([sys.executable, "-I", script, backend or self.backend, transcripts or self.transcripts,
                               repo or self.repo, "--since", window[0], "--recruit-until", window[1], "--until", window[2], *extra],
                              capture_output=True, text=True)


# F-0787 crit. 20
w = World()
w.event(t(11), "F-9002", "feature.created")
w.doc(t(11), "F-9002", "spec", "x\n")
w.transcript("Build F-9002", t(1))
w.build()
p = w.run()
check("valid inputs are accepted", (p.returncode, p.stderr), (0, ""))


def refused(name, message, p):
    check(name, (p.returncode != 0, p.stdout, message in p.stderr or p.stderr), (True, "", True))


refused("no backend folder", "no backend folder", w.run(backend=root + "/nope"))
os.makedirs(w.dir + "/plain")
refused("backend without git", "not a git repository", w.run(backend=w.dir + "/plain"))
refused("no transcripts folder", "no transcripts folder", w.run(transcripts=root + "/nope"))
refused("no repository folder", "no repository folder", w.run(repo=root + "/nope"))
os.makedirs(w.dir + "/wt")
open(w.dir + "/wt/.git", "w").write("gitdir: elsewhere\n")
refused("a worktree as the repository", "is a worktree", w.run(repo=w.dir + "/wt"))
os.makedirs(w.dir + "/other/.git")
refused("no builder run inside the repository", "no builder run", w.run(repo=w.dir + "/other"))
for bad in ("2026-01-10", "2026-01-10T00:00:00", "2026-13-01T00:00:00Z"):
    refused(f"instant {bad}", "not an RFC 3339 instant", w.run(window=(bad, RECRUIT, UNTIL)))
    refused(f"last instant {bad}", "not an RFC 3339 instant", w.run(window=(SINCE, RECRUIT, bad)))

# The cards of each side: one builder of an invented card, used by every scenario below.
def spec(level="padrão", extra=""):
    return f"---\ncerne_id: x\n---\n\n**Nível:** {level} — invented\n{extra}"


HEADINGS = "---\ncerne_id: x\n---\n\n# Plan\n\n<!-- guidance\nstill guidance -->\n\n## Tasks\n> Plano pendente\n"


def card(w, id, approved=t(11), started=t(12), delivered=t(13), level="padrão", registered=t(2), plan=None, later=None,
         later_at=t(12, "18:00:00"), parent=None, spec_at_start=""):
    w.doc(registered, id, "spec", spec(level))
    w.doc(registered, id, "plan", "\ufeff" + HEADINGS)
    w.event(registered, id, "feature.created")
    if approved:
        w.event(approved, id, "feature.approved")
    if spec_at_start:
        w.doc(t(11, "13:00:00"), id, "spec", spec(level, spec_at_start))
    if plan:
        w.doc(t(11, "14:00:00"), id, "plan", HEADINGS + plan)
    if started:
        w.event(started, id, "feature.started")
    if later is not None:
        w.doc(later_at, id, "plan", HEADINGS + later)
    if delivered:
        w.event(delivered, id, "feature.completed")
    if parent:
        w.parents[id] = parent


def report(w, *extra, **kw):
    p = w.run("--json", *extra, **kw)
    try:
        return json.loads(p.stdout)
    except ValueError:
        return {"error": p.stderr or p.stdout}


def rows(out, group="counted"):
    return {r["id"]: r for r in out.get("cards", {}).get(group, [])}


def pick(row, *keys):
    return tuple((row or {}).get(k) for k in keys)


# F-0787 crit. 11
w = World()
w.transcript("unrelated", t(1))
# fractions of 1 and 7 digits: 86399.62 s from the last approval to the start
card(w, "F-9002", approved=t(11, "09:00:00"), started="2026-01-12T12:00:00.1234567Z", plan="one\ntwo\n\nthree\n",
     spec_at_start="more text\n", later="one\ntwo\nthree\nfour\n")
w.event("2026-01-11T12:00:00.5Z", "F-9002", "feature.approved")
card(w, "F-9001", delivered=None, plan="one line\n", later="one line\nstep\n")
card(w, "F-9003", plan="a\nb\n", later="a\n")
card(w, "F-9005", plan="a\n", later="a\nb\n", later_at=t(14))
# F-0787 crit. 16
card(w, "F-9010", level="leve")
card(w, "T-9012")
card(w, "F-9014", parent="E-9000")
card(w, "F-9016")
w.doc(t(3), "F-9016", "plan", HEADINGS + "already planned\n")
card(w, "F-9018", started=t(9), delivered=None)
w.event(t(12), "F-9018", "feature.started")
card(w, "F-9020", started=t(42), delivered=t(43))
card(w, "F-9022", started=None, delivered=None)
card(w, "F-0787")
card(w, "F-9024", approved=None, started=None, delivered=None)
w.build()
out = report(w)
even, odd = rows(out).get("F-9002"), rows(out, "not_delivered").get("F-9001")
check("side by parity", (pick(even, "side"), pick(odd, "side"), pick(rows(out).get("F-9003"), "side")), (("even",), ("odd",), ("odd",)))
size = lambda extra: len(spec(extra=extra).encode())
check("level and spec bytes at registration and at the start",
      pick(even, "level_registered", "level_start", "spec_bytes_registered", "spec_bytes_start"),
      ("padrão", "padrão", size(""), size("more text\n")))
check("real lines of the plan at the start", (pick(even, "plan_lines_start"), pick(odd, "plan_lines_start")), ((3,), (1,)))
check("times", pick(even, "approved_to_start_s", "start_to_delivery_s"), (86400, 86400))
check("a plan that gained a line is marked, also undelivered",
      (pick(even, "plan_gained"), pick(odd, "plan_gained", "start_to_delivery_s")), ((True,), (True, None)))
check("a plan that lost a line, or gained one after delivery, is not marked",
      [rows(out).get(c, {}).get("plan_gained") for c in ("F-9003", "F-9005")], [False, False])
check("the excluded, each with its reason", {e["id"]: e["reason"] for e in out.get("excluded", [])}, {
    "F-9010": "level is leve", "T-9012": "not a feature (F-) card", "F-9014": "has a parent (E-9000)",
    "F-9016": "plan already written at the start of the window", "F-9018": "started before the window",
    "F-9020": "started after the recruitment ended", "F-9022": "not started in the window", "F-0787": "built this script"})
check("cards with no lifecycle event", out.get("no_event"), 1)
text = w.run().stdout
check("the text has a table with the sides", ("| F-9002 | even |" in text, "| F-9001 | odd |" in text,
                                             "| F-9010 | level is leve |" in text), (True, True, True))

# F-0787 crit. 17
w = World()
w.transcript("unrelated", t(1))
card(w, "F-9002", delivered=t(15))
card(w, "F-9004", delivered=t(13))
card(w, "F-9006", delivered=t(14))
card(w, "F-9008", delivered=None)
card(w, "F-9001", delivered=t(50))  # after --until
w.build()
out = report(w, "--per-side", "2")
check("the first delivered count, in delivery order", list(rows(out)), ["F-9004", "F-9006"])
check("past the limit", list(rows(out, "past_limit")), ["F-9002"])
check("started and not delivered by --until", list(rows(out, "not_delivered")), ["F-9001", "F-9008"])

# decision 4: deliveries of the same second keep their order, whatever the fraction digits
w = World()
w.transcript("unrelated", t(1))
card(w, "F-9002", delivered="2026-01-13T12:00:00.9Z")
card(w, "F-9004", delivered="2026-01-13T12:00:00.250000001Z")
check("the order of delivery is below the second", list(rows(report(w.build(), "--per-side", "1"))), ["F-9004"])

# F-0787 crit. 15
w = World()
w.transcript("unrelated", t(1))


def signals(w, id, *events, **kw):
    card(w, id, **kw)
    for at, kind, payload in events:
        w.event(at, id, kind, **payload)


def done(day, **payload):
    return (t(day), "feature.completed", payload)


def critic(day, majors):
    return (t(day), "gauntlet.critic_pass", {"majors": majors})


def back(day):
    return (t(day), "feature.reverted", {"reason": "x"})


signals(w, "F-9002", critic(14, "1"))
signals(w, "F-9004", done(14, gauntlet_round="2"))
signals(w, "F-9006", back(14))
signals(w, "F-9008", back(12), delivered=None)  # leaves in development: back to approved
signals(w, "F-9010", (t(14), "feature.accepted", {}), back(15))  # an undone acceptance
signals(w, "F-9012", critic(50, "3"), done(50, gauntlet_round="3"), back(51))  # after --until
signals(w, "F-9014", critic(14, "0"), critic(15, "2"), done(16, gauntlet_round="1"))
signals(w, "F-9016")
signals(w, "F-9018", (t(14), "gauntlet.verdict", {"round": "1"}))
w.build()
out = report(w)
got = {**rows(out), **rows(out, "not_delivered")}
check("each of the three signals is rework", [pick(got.get(f"F-90{n}"), "rework") for n in ("02", "04", "06")],
      [(["critic"],), (["judge"],), (["returned"],)])
check("no signal is no rework", [pick(got.get(f"F-90{n}"), "rework") for n in ("08", "10", "12", "14", "16")], [([],)] * 5)
check("the Gauntlet record", [got.get(f"F-90{n}", {}).get("gauntlet") for n in ("02", "04", "06", "14", "16", "18")],
      [True, True, False, True, False, True])


# F-0787 crit. 19
def stops(returns=0, judged=0, even=0):
    """Ten delivered odd cards, of which `returns` came back and `judged` took a second round."""
    w = World()
    w.transcript("unrelated", t(1))
    for i in range(10):
        events = [back(14 + i)] if i < returns else []
        events += [done(14 + i, gauntlet_round="2")] if i < judged else []
        signals(w, f"F-91{2 * i + 1:02d}", *events, delivered=t(13, f"12:00:{i:02d}"))
    for i in range(even):
        signals(w, f"F-92{2 * i:02d}", back(14), done(15, gauntlet_round="2"))
    return report(w.build()).get("stops")


check("one return does not stop", stops(returns=1), [])
check("the second return stops, at its event", stops(returns=3),
      [{"rule": "2 cards returned to development", "card": "F-9103", "at": t(15)}])
check("seven second rounds do not stop", stops(judged=7), [])
check("the eighth second round stops, at its event", stops(judged=9),
      [{"rule": "8 cards took a second judge round", "card": "F-9115", "at": t(21)}])
check("the even side never stops", stops(even=9), [])

# F-0787 crit. 12
def said(at, mid, usage=(0, 0, 0, 0), *tools):
    keys = ("input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens", "output_tokens")
    return {"type": "assistant", "timestamp": at, "message": {"id": mid, "usage": dict(zip(keys, usage)),
            "content": [{"type": "tool_use", "id": i, "name": n, "input": inp} for i, n, inp in tools]}}


def bash(i, command):
    return (i, "Bash", {"command": command})


MEASURES = ("transcript", "runs", "turns", "tokens", "tool_calls", "calls_before_commit", "cerne_commands", "brief_bytes")
w = World()
read = ("t1", "Read", {"file_path": "x"})
card(w, "F-9002")
w.transcript("Build F-9002", t(12), brief=[{"type": "text", "text": "brief é"}], lines=[
    said(t(12), "m1", (100, 20, 3000, 5), read),
    said(t(12), "m1", (10, 200, 30, 10), read, bash("t2", "cerne context F-9002")),
    said(t(12), "m1", (1, 2, 3, 50)),
    '{"type": "assistant", "torn',
    said(t(12), "m2", (0, 0, 0, 20), bash("t3", "git commit -m x"), bash("t4", "cerne push")),
    said(t(60), "m9", (999, 999, 999, 999), bash("t9", "cerne push")),  # after --until
])
w.transcript("Fix round of F-9002", t(13), brief="a much longer second brief", lines=[
    said(t(13), "m3", (10, 0, 0, 0), bash("t5", "ls"))])
card(w, "F-9004")
w.transcript("Build F-9004", t(12), lines=[said(t(12), "n1", (1, 0, 0, 0), bash("u1", "ls"))])
card(w, "F-9006")
w.build()
out = report(w)
# 100 + 1.25 * 200 + 0.1 * 3000 + 5 * 50 = 900, then 5 * 20 = 100, then 10
check("the measures of two runs add up; brief and calls before the commit are the first run's",
      pick(rows(out).get("F-9002"), *MEASURES), (True, 2, 3, 1010, 5, 2, 2, len("brief é".encode())))
check("a run with no commit leaves the measure empty", pick(rows(out).get("F-9004"), "transcript", "calls_before_commit"), (True, None))
check("a card with no transcript keeps the backend measures",
      pick(rows(out).get("F-9006"), *MEASURES, "start_to_delivery_s"), (False,) + (None,) * 7 + (86400,))
check("the text says there is no transcript", "| no transcript |" in w.run().stdout, True)

# F-0787 crit. 13
w = World()
card(w, "F-9002")
one = [said(t(12), "m1", (1, 0, 0, 0))]
w.transcript("unrelated", t(1))
w.transcript("Build F-9002", t(12), one, cwd=root + "/elsewhere", project="other")
w.transcript("Build F-9002", t(12), one, cwd="{repo}-fork", project="fork")
w.transcript("Review F-9002", t(12), one, agent="code-reviewer")
w.transcript("Build F-9002 after F-9004", t(12), one)
w.transcript("Plan F-9002", t(11, "11:00:00"), one)  # before the approval at 12:00
w.transcript("Fix F-9002", t(50), one)  # after --until
w.build()
check("no run of another project, agent, card or time counts", pick(rows(report(w)).get("F-9002"), "transcript"), (False,))

# F-0787 crit. 14
CASES = [  # command, cerne commands, has a commit
    ("cerne push", 1, False),
    ("rtk proxy cerne lint", 1, False),
    ("A=1 cerne push && cerne show x | head; echo $(cerne next) || cerne lint", 4, False),
    ("cat <<EOF\ngit commit\ncerne push\nEOF", 0, False),
    ("cat <<'END' > f\ncerne push\nEND\ncerne push", 1, False),
    ('cat <<-"EOF"\n\tcerne push\n\tEOF', 0, False),
    ('echo "a; git commit; cerne push" \'b\ncerne push\'', 0, False),
    ('git -C "$W" commit -m x', 0, True),
    ("git -C /tmp/x commit", 0, True),
    ("./bin/cerne push; bin/cerne lint", 0, False),
    ("CERNE_CACHE_DIR=/t cerne push", 0, False),
    ("export CERNE_CONFIG_DIR=\"$T/c\"\ncerne push\ncerne lint", 0, False),  # decision 7: the whole call
    ("cerne push --dir /t && cerne lint", 1, False),
    ("ls # it's here\ncerne push # that's all", 1, False),  # decision 6
    ("echo hi # x; cerne push", 0, False),
    ("( cerne push ); if cerne x; then :; fi; env A=1 cerne push; git -c a=b commit", 0, False),  # decision 8
    ('git commit -m "$(cat <<\'EOF\'\nit\'s done\nEOF\n)" && cerne push', 1, True),
    ("git log --grep commit; git commit-tree x", 0, False),
    ("cat <<-EOF\n\tx\n\tEOF\ncerne push", 1, False),  # the indented terminator ends it
    ("rtk cerne push", 0, False),  # decision 8: only `rtk proxy`
]
w = World()
for n, (command, *_) in enumerate(CASES):
    card(w, f"F-{9100 + 2 * n}")
    w.transcript(f"Build F-{9100 + 2 * n}", t(12), [said(t(12), f"c{n}", (1, 0, 0, 0), bash(f"b{n}", command))])
w.build()
out = rows(report(w))
for n, (command, count, commits) in enumerate(CASES):
    row = out.get(f"F-{9100 + 2 * n}", {})
    check(f"shell: {command!r}", (row.get("cerne_commands"), row.get("calls_before_commit")), (count, 0 if commits else None))

# F-0787 crit. 18
def built(w, tokens):
    """One delivered card per (number, weighted tokens) pair; no tokens, no transcript."""
    w.transcript("unrelated", t(1))
    for n, value in tokens:
        card(w, f"F-{n}")
        if value:
            w.transcript(f"Build F-{n}", t(12), [said(t(12), f"m{n}", (value, 0, 0, 0))])
    return w.build()


w = built(World(), [(9001, 300), (9002, 100), (9003, 500), (9004, 150), (9005, 600), (9006, 400), (9007, 0)])
out = report(w)
# Computed apart from the script, from the spec's definition: the logs of 300, 100, 500, 150, 600, 400 in that
# (id) order, Random(20261228).shuffle of a copy 10000 times, the first 3 as the even side: 2079 draws reach
# |median difference| = ln(500/150), so p = 2080/10001. Exhaustive check: 4 of the 20 splits do (0.2).
check("the permutation p, without the card that has no transcript", round(out.get("p_permutation") or 0, 6), round(2080 / 10001, 6))
summary = out.get("summary", {})
check("counted, with transcript and Gauntlet record by side",
      [pick(summary.get(s), "counted", "with_transcript", "gauntlet", "rework") for s in ("even", "odd")],
      [(3, 3, 0, 0), (4, 3, 0, 0)])
check("medians by side", [pick(summary.get(s, {}).get("median"), "tokens", "turns", "start_to_delivery_s") for s in ("even", "odd")],
      [(150, 1, 86400), (500, 1, 86400)])
check("the same input gives the same output", (w.run().stdout, w.run("--json").stdout), (w.run().stdout, w.run("--json").stdout))
check("the text has the summary and both p", all(x in w.run().stdout for x in
      ("| counted cards | 3 | 4 |", "| weighted tokens (median) | 150 | 500 |", "permutation test on weighted tokens: p = 0.2080",
       "Fisher exact test on rework: p = 1.0000")), True)
out = report(built(World(), [(9001, 10), (9002, 10), (9003, 20), (9004, 20)]))
check("equal sides give p = 1", out.get("p_permutation"), 1)
out = report(built(World(), [(9002, 10)]))
check("an empty side gives no p", pick(out, "p_permutation", "p_fisher"), (None, None))
w = World()
w.transcript("unrelated", t(1))
for i in range(20):
    for number, limit in ((9300 + 2 * i, 8), (9301 + 2 * i, 16)):
        card(w, f"F-{number}")
        if i < limit:
            w.event(t(14), f"F-{number}", "gauntlet.critic_pass", majors="1")
out = report(w.build())
# both tails of this table are equally likely: whole numbers keep the tie (decision 9)
check("Fisher for 8 against 16 in 20, with no transcript", round(out.get("p_fisher") or 0, 3), 0.022)

# a spec saved with decomposed accents is the same level, as internal/doccheck reads it
w = World()
w.transcript("unrelated", t(1))
card(w, "F-9002", level="padra\u0303o")
check("a level written in decomposed Unicode", pick(rows(report(w.build())).get("F-9002"), "level_start"), ("padrão",))

# F-0787 crit. 18
# The expected p come from a few lines apart from the script, following the spec: logs in id order (sides
# odd, even, odd, ...), Random(20261228).shuffle of a copy 10000 times, the first 3 as the even side.
# First input: 4004 draws reach the observed difference (without the log: 5961; with means: 7975).
# Second: an exact tie that floating point breaks, 5961 draws (without rounding to 9 decimals: 3961).
for tokens, draws in (((120, 400, 900, 450, 120, 150), 4004), ((900, 1800, 100, 100, 200, 1800), 5961)):
    out = report(built(World(), zip(range(9001, 9007), tokens)))
    check(f"the permutation p of {tokens}", out.get("p_permutation"), (draws + 1) / 10001)

# rework on cards with no transcript: 0 of 4 against 3 of 4 is 8/56; only those with a transcript would give 1
w = World()
w.transcript("unrelated", t(1))
for n in range(9001, 9009):
    card(w, f"F-{n}")
    if n in (9001, 9002, 9004, 9006):
        w.transcript(f"Build F-{n}", t(12), [said(t(12), f"m{n}", (10, 0, 0, 0))])
    if n in (9003, 9005, 9007):
        w.event(t(14), f"F-{n}", "gauntlet.critic_pass", majors="1")
check("Fisher counts rework with and without a transcript", round(report(w.build()).get("p_fisher") or 0, 6), round(8 / 56, 6))

# F-0787 crit. 11, 15, 17
w = World()
w.transcript("unrelated", t(1))
signals(w, "F-9002", done(13, gauntlet_round="2"), back(14), done(20, gauntlet_round="1"), delivered=None)
signals(w, "F-9004", delivered=t(15))
signals(w, "F-9006", (t(14), "feature.accepted", {}), back(15), back(16))
out = report(w.build(), "--per-side", "1")
check("the first completion is the delivery, and orders the counted", (list(rows(out)), list(rows(out, "past_limit"))),
      (["F-9002"], ["F-9006", "F-9004"]))
check("the time to delivery ends at the first completion", pick(rows(out).get("F-9002"), "start_to_delivery_s"), (86400,))
check("the highest judge round counts, not the last", pick(rows(out).get("F-9002"), "rework"), (["judge", "returned"],))
check("accepted, reverted, reverted is a return", pick(rows(out, "past_limit").get("F-9006"), "rework"), (["returned"],))

# F-0787 crit. 19
w = World()
w.transcript("unrelated", t(1))
signals(w, "F-9101", back(16), done(17), back(30))  # its first return is the one that counts
signals(w, "F-9103", back(18))
signals(w, "F-9105", back(14))
check("returns stop in time order, not id order", report(w.build()).get("stops"),
      [{"rule": "2 cards returned to development", "card": "F-9101", "at": t(16)}])
w = World()
w.transcript("unrelated", t(1))
for i in range(8):
    signals(w, f"F-91{2 * i + 1:02d}", done(30 - i, gauntlet_round="2"))
check("second rounds stop in time order, not id order", report(w.build()).get("stops"),
      [{"rule": "8 cards took a second judge round", "card": "F-9101", "at": t(30)}])
w = World()
w.transcript("unrelated", t(1))
for i, events in enumerate(([back(14)], [], [back(15)])):
    signals(w, f"F-910{2 * i + 1}", *events, delivered=t(13, f"12:00:0{i}"))
check("a card past the limit does not reach a stop", report(w.build(), "--per-side", "2").get("stops"), [])

# F-0787 crit. 12
w = World()
card(w, "F-9002")
# the later run has the first path
w.transcript("Fix F-9002", t(13), brief="the longer brief of the later run",
             lines=[said(t(13), "m2", (1, 0, 0, 0), bash("b2", "git commit -m x"))])
w.transcript("Build F-9002", t(12), brief="early", lines=[said(t(12), "m1", (1, 0, 0, 0), bash("b1", "ls"))])
row = rows(report(w.build())).get("F-9002")
check("the first run is the earliest, and only its commit counts", pick(row, "runs", "brief_bytes", "calls_before_commit"), (2, 5, None))

# F-0787 crit. 16
w = World()
w.transcript("unrelated", t(1))
for id, before, after in (("F-9002", "leve", "padrão"), ("F-9004", "padrão", "leve")):
    card(w, id)
    w.doc(t(2), id, "spec", spec(before))
    w.doc(t(11, "13:00:00"), id, "spec", spec(after))
out = report(w.build())
check("the level is the one at the start", (pick(rows(out).get("F-9002"), "level_registered", "level_start"),
      {e["id"]: e["reason"] for e in out.get("excluded", [])}), (("leve", "padrão"), {"F-9004": "level is leve"}))

# F-0787 crit. 11
w = World()
w.transcript("unrelated", t(1))
signals(w, "F-9002", (t(12, "13:00:00"), "feature.reverted", {}), (t(12, "20:00:00"), "feature.started", {}))
card(w, "F-9001", plan="a\nb\n", later="a\nc\n")
out = report(w.build())
check("of two starts in the window the first counts",
      pick(rows(out).get("F-9002"), "approved_to_start_s", "start_to_delivery_s"), (86400, 86400))
check("a replaced line of the plan is gained text", pick(rows(out).get("F-9001"), "plan_lines_start", "plan_gained"), (2, True))

sys.exit(1 if failed else 0)
PY
