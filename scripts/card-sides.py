#!/usr/bin/env python3
"""Compare two groups of delivered cards, split by the parity of their number (F-0787). Reads only.

    python3 scripts/card-sides.py <backend> <transcripts> <repository> --since T --recruit-until T --until T

<backend> is the clone of the documents repository, <transcripts> the Claude Code projects folder and
<repository> the main checkout of the code. The three instants are RFC 3339.
"""
import argparse, datetime, glob, json, math, os, random, re, statistics, subprocess, sys, unicodedata

INSTANT = re.compile(r"(\d{4}-\d\d-\d\d)[Tt](\d\d:\d\d:\d\d)(\.\d+)?([Zz]|[+-]\d\d:\d\d)")
SELF = "F-0787"  # the card that built this script is never counted
LIFECYCLE = {"feature.approved", "feature.started", "feature.completed", "feature.accepted", "feature.reverted"}
LEVELS = {"leve": "leve", "light": "leve", "padrao": "padrão", "padrão": "padrão", "standard": "padrão",
          "avancado": "avançado", "avançado": "avançado", "advanced": "avançado"}
LEVEL = re.compile(r"[ \t>*_-]*(?:N(?:í|i\u0301|i)vel|Level)[*_]*[ \t]*:[*_ \t]*([^\W\d_]+)(.*)")
BUILDER = ("runs", "turns", "tokens", "tool_calls", "calls_before_commit", "cerne_commands", "brief_bytes")
STUBS = ("> Spec pendente", "> Plano pendente", "> Resultado pendente", "> Decisão pendente")  # internal/doccheck


def instant(text):
    """RFC 3339 to an aware datetime, keeping the order below a second."""
    m = INSTANT.fullmatch(text or "")
    refusal = ValueError(f"not an RFC 3339 instant: {text!r}")
    if not m:
        raise refusal
    day, clock, fraction, zone = m.groups()
    fraction = (fraction or ".")[1:7].ljust(6, "0")  # python 3.10 takes only 3 or 6 digits
    try:
        return datetime.datetime.fromisoformat(f"{day}T{clock}.{fraction}{'+00:00' if zone in 'Zz' else zone}")
    except ValueError:
        raise refusal from None


def lines_of(path):
    """The JSON objects of a transcript; a torn line is skipped."""
    for line in open(path, encoding="utf-8", errors="replace"):
        try:
            d = json.loads(line)
        except ValueError:
            continue
        if isinstance(d, dict):
            yield d


def first_message(path):
    for d in lines_of(path):
        if d.get("type") == "user":
            try:
                return instant(d.get("timestamp")), d
            except (ValueError, TypeError):
                continue
    return None, None


def builder_runs(transcripts, repo):
    """The builder's runs whose first message came from inside the repository."""
    runs = []
    for meta in sorted(glob.glob(os.path.join(glob.escape(transcripts), "*", "*", "subagents", "agent-*.meta.json"))):
        path = meta[:-len(".meta.json")] + ".jsonl"
        try:
            about = json.load(open(meta, encoding="utf-8"))
            if about.get("agentType") != "dev" or not os.path.isfile(path):
                continue
        except (ValueError, OSError, AttributeError):
            continue
        at, first = first_message(path)
        if at and (os.path.realpath(first.get("cwd") or os.sep) + os.sep).startswith(repo + os.sep):
            runs.append({"path": path, "at": at, "description": about.get("description") or "", "first": first})
    return sorted(runs, key=lambda r: (r["at"], r["path"]))


def level_of(spec):
    """The level of the spec's metadata line, as internal/doccheck/level.go reads it."""
    fenced, text = False, unicodedata.normalize("NFC", spec.decode("utf-8", "replace"))
    for line in re.sub(r"(?s)<!--.*?-->", "", text).split("\n"):
        if line.lstrip().startswith(("```", "~~~")):
            fenced = not fenced
            continue
        m = None if fenced else LEVEL.match(line)
        if m:
            if m[2].startswith("-") or m[2].lstrip(" \t*_").startswith("|"):
                return None
            return LEVELS.get(m[1].lower())
    return None


def real_lines(doc):
    """The lines that are content and not scaffold, as doccheck.HasRealContent decides."""
    lines = doc.decode("utf-8", "replace").removeprefix("\ufeff").split("\n")
    start = 0
    if lines[0].strip() == "---":
        start = next((i + 1 for i in range(1, len(lines)) if lines[i].strip() == "---"), 0)
    out, comment = [], False
    for line in map(str.strip, lines[start:]):
        if not line:
            continue
        if comment:
            comment = "-->" not in line
        elif line.startswith("<!--"):
            comment = "-->" not in line
        elif not line.startswith(("#", *STUBS)):
            out.append(line)
    return out


class History:
    """The specs and plans of the backend as they were at an instant."""

    def __init__(self, backend):
        self.backend, self.commits, commit = backend, {}, None
        self.blobs = subprocess.Popen(["git", "-C", backend, "cat-file", "--batch"],
                                      stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        log = self.git("-c", "core.quotePath=false", "log", "--first-parent", "--format=@%H %ct", "--name-only",
                       "--", "content/features")
        for line in log.decode().split("\n"):
            if line.startswith("@"):
                commit = line[1:].split()
            elif line:
                self.commits.setdefault(line, []).append((int(commit[1]), commit[0]))  # newest first

    def git(self, *args):
        p = subprocess.run(["git", "-C", self.backend, *args], capture_output=True)
        if p.returncode:
            sys.exit(f"git failed in the backend: {p.stderr.decode(errors='replace').strip()}")
        return p.stdout

    def read(self, card, name, at=None, first=False):
        """The document at its last commit up to `at`, or at its first one; empty when there is none."""
        path = f"content/features/{card}/{name}.md"
        commits = self.commits.get(path, [])
        if first:
            commits = commits[-1:]
        sha = next((sha for when, sha in commits if at is None or when <= at.timestamp()), None)
        if not sha:
            return b""
        self.blobs.stdin.write(f"{sha}:{path}\n".encode())  # one git process for every document
        self.blobs.stdin.flush()
        answer = self.blobs.stdout.readline().split()
        if answer[-1] == b"missing":  # the commit removed it
            return b""
        return self.blobs.stdout.read(int(answer[2]) + 1)[:-1]


def card_events(backend, until):
    """Every card's events up to `until`, in time order; the files are not."""
    events = []
    for path in sorted(glob.glob(os.path.join(glob.escape(backend), "events", "*.ndjson"))):
        with open(path, encoding="utf-8") as f:
            for line in f:
                if line.strip():
                    e = json.loads(line)
                    events.append((instant(e["at"]), e))
    cards = {}
    for at, e in sorted(events, key=lambda pair: pair[0]):
        if at <= until:
            cards.setdefault(e["entity_id"], []).append((at, e["type"], e.get("payload") or {}, e["at"]))
    return cards


def parent_of(backend, card):
    try:
        with open(os.path.join(backend, "entities", "features", card + ".json"), encoding="utf-8") as f:
            return json.load(f).get("parent")
    except FileNotFoundError:
        return None


def seconds(start, end):
    return None if start is None or end is None else round((end - start).total_seconds())


# The state a lifecycle event leaves the card in; a revert steps one back.
STATES = {"feature.created": 0, "feature.approved": 1, "feature.started": 2, "feature.completed": 3, "feature.accepted": 4}
IMPLEMENTED = STATES["feature.completed"]


def signals(events):
    """The rework signals of a card, whether the Gauntlet left a record, and when each stop signal first showed."""
    state, majors, rounds, verdict, returned, judged = 0, None, 0, False, None, None
    for _, kind, payload, raw in events:
        if kind == "feature.reverted":
            if state == IMPLEMENTED:
                returned = returned or raw
            state -= 1
        state = STATES.get(kind, state)
        if kind == "gauntlet.critic_pass" and majors is None:
            majors = int(payload.get("majors") or 0)
        verdict = verdict or kind == "gauntlet.verdict"
        if kind == "feature.completed":
            n = int(payload.get("gauntlet_round") or 0)
            rounds = max(rounds, n)
            if n >= 2:
                judged = judged or raw
    rework = [name for name, on in (("critic", majors), ("judge", judged), ("returned", returned)) if on]
    return rework, majors is not None or verdict or rounds >= 1, {"returned": returned, "judge": judged}


STOPS = (("returned", 2, "2 cards returned to development"), ("judge", 8, "8 cards took a second judge round"))


def stops_of(counted, stopping):
    """The stop rules the counted cards of the odd side reached, each at the event that completed it."""
    out = []
    for signal, limit, rule in STOPS:
        hits = sorted((instant(at), row["id"], at) for row in counted if row["side"] == "odd"
                      and (at := stopping[row["id"]][signal]))
        if len(hits) >= limit:
            out.append({"rule": rule, "card": hits[limit - 1][1], "at": hits[limit - 1][2]})
    return out


MEDIANS = ("spec_bytes_registered", "spec_bytes_start", "plan_lines_start", "approved_to_start_s", "start_to_delivery_s", *BUILDER)


def summary_of(cards):
    median = {}
    for key in MEDIANS:
        values = [row[key] for row in cards if row[key] is not None]
        median[key] = statistics.median(values) if values else None
    return {"counted": len(cards), "with_transcript": sum(row["transcript"] for row in cards),
            "gauntlet": sum(row["gauntlet"] for row in cards), "rework": sum(bool(row["rework"]) for row in cards),
            "median": median}


def permutation_p(counted):
    """How often a random split puts the medians of the log tokens at least as far apart as the sides do."""
    rows = sorted((row for row in counted if row["tokens"]), key=lambda row: row["id"])
    values = [math.log(row["tokens"]) for row in rows]
    even = [v for row, v in zip(rows, values) if row["side"] == "even"]
    odd = [v for row, v in zip(rows, values) if row["side"] == "odd"]
    if not even or not odd:
        return None

    def apart(a, b):
        return round(abs(statistics.median(a) - statistics.median(b)), 9)

    observed, rng, hits = apart(even, odd), random.Random(20261228), 0
    for _ in range(10000):
        copy = values[:]
        rng.shuffle(copy)
        hits += apart(copy[:len(even)], copy[len(even):]) >= observed
    return (hits + 1) / 10001


def fisher_p(a, n1, c, n2):
    """Two-sided exact test of a in n1 against c in n2, comparing whole numbers only."""
    if not n1 or not n2:
        return None
    total = a + c

    def ways(k):
        return math.comb(n1, k) * math.comb(n2, total - k)

    observed = ways(a)
    return sum(w for k in range(max(0, total - n2), min(total, n1) + 1) if (w := ways(k)) <= observed) / math.comb(n1 + n2, total)


def look_at(card, events, history, args, window, parent, runs):
    """(row, None) for a card that takes part, (None, reason) for one left out."""
    since, recruit, _ = window
    starts = [at for at, kind, *_ in events if kind == "feature.started"]
    if not card.startswith("F-"):
        return None, "not a feature (F-) card"
    if card == SELF:
        return None, "built this script"
    if parent:
        return None, f"has a parent ({parent})"
    if any(at <= since for at in starts):
        return None, "started before the window"
    start = next((at for at in starts if at <= recruit), None)
    if not start:
        return None, "started after the recruitment ended" if starts else "not started in the window"
    spec, registered = history.read(card, "spec", start), history.read(card, "spec", first=True)
    if level_of(spec) != args.level:
        return None, f"level is {level_of(spec) or 'not given'}"
    if real_lines(history.read(card, "plan", since)):
        return None, "plan already written at the start of the window"
    approved = max((at for at, kind, *_ in events if kind == "feature.approved" and at < start), default=None)
    delivered = next((at for at, kind, *_ in events if kind == "feature.completed" and at > start), None)
    plan = real_lines(history.read(card, "plan", start))
    mine = [r for r in runs if approved and approved <= r["at"] <= window[2]
            and set(CARD_ID.findall(r["description"])) == {card}]
    return {
        "transcript": bool(mine), **(builder_measures(mine, window[2]) if mine else dict.fromkeys(BUILDER)),
        "id": card, "side": "odd" if int(card[2:]) % 2 else "even",
        "level_registered": level_of(registered), "level_start": level_of(spec),
        "spec_bytes_registered": len(registered), "spec_bytes_start": len(spec),
        "plan_lines_start": len(plan),
        "plan_gained": bool(set(real_lines(history.read(card, "plan", delivered or window[2]))) - set(plan)),
        "approved_to_start_s": seconds(approved, start), "start_to_delivery_s": seconds(start, delivered),
    }, None, delivered


def measure(args, window, runs):
    cards = card_events(args.backend, window[2])
    history = History(args.backend)
    eligible, excluded, quiet, stopping = [], [], 0, {}
    known = {os.path.basename(p)[:-len(".json")] for p in glob.glob(
        os.path.join(glob.escape(args.backend), "entities", "features", "*.json"))}
    for card in sorted(known | set(cards)):
        events = cards.get(card, [])
        if not any(at >= window[0] and kind in LIFECYCLE for at, kind, *_ in events):
            quiet += card in known
            continue
        row, reason, *delivered = look_at(card, events, history, args, window, parent_of(args.backend, card), runs)
        if reason:
            excluded.append({"id": card, "reason": reason})
        else:
            row["rework"], row["gauntlet"], stopping[card] = signals(events)
            eligible.append((delivered[0], row))
    counted, past, open_cards, taken = [], [], [], {"even": 0, "odd": 0}
    for delivered, row in sorted((p for p in eligible if p[0]), key=lambda p: (p[0], p[1]["id"])):
        taken[row["side"]] += 1
        (counted if taken[row["side"]] <= args.per_side else past).append(row)
    open_cards = [row for delivered, row in eligible if not delivered]
    summary = {side: summary_of([row for row in counted if row["side"] == side]) for side in ("even", "odd")}
    even, odd = summary["even"], summary["odd"]
    return {"summary": summary, "p_permutation": permutation_p(counted),
            "p_fisher": fisher_p(even["rework"], even["counted"], odd["rework"], odd["counted"]),
            "since": args.since, "recruit_until": args.recruit_until, "until": args.until,
            "per_side": args.per_side, "level": args.level,
            "cards": {"counted": counted, "not_delivered": open_cards, "past_limit": past},
            "excluded": excluded, "no_event": quiet, "stops": stops_of(counted, stopping)}


def cell(value):
    if value is None:
        return ""
    if isinstance(value, list):
        return ",".join(value) or "no"
    if isinstance(value, bool):
        return "yes" if value else "no"
    if isinstance(value, float) and value.is_integer():
        value = int(value)
    return str(value).replace("|", "\\|")


def table(head, body):
    out = ["| " + " | ".join(head) + " |", "|" + " --- |" * len(head)]
    out += ["| " + " | ".join(map(cell, line)) + " |" for line in body]
    return "\n".join(out if body else ["none"])


COLUMNS = [("card", "id"), ("side", "side"), ("level at registration", "level_registered"), ("level at start", "level_start"),
           ("spec bytes at registration", "spec_bytes_registered"), ("spec bytes at start", "spec_bytes_start"),
           ("plan lines at start", "plan_lines_start"), ("plan gained text", "plan_gained"),
           ("approval to start (s)", "approved_to_start_s"), ("start to delivery (s)", "start_to_delivery_s"),
           ("rework", "rework"), ("gauntlet record", "gauntlet"), ("builder runs", "runs"), ("turns", "turns"),
           ("weighted tokens", "tokens"), ("tool calls", "tool_calls"), ("calls before the commit", "calls_before_commit"),
           ("cerne commands", "cerne_commands"), ("brief bytes", "brief_bytes")]


def as_text(data):
    out = [f"Window: since {data['since']}, recruitment until {data['recruit_until']}, observed until {data['until']}; "
           f"level {data['level']}, {data['per_side']} delivered cards per side."]
    for title, group in (("Counted cards", "counted"), ("Started, not delivered", "not_delivered"),
                         ("Delivered past the limit", "past_limit")):
        out += [f"\n## {title}\n", table([name for name, _ in COLUMNS],
                                         [[
            "no transcript" if key == "runs" and not row["transcript"] else row.get(key) for _, key in COLUMNS]
            for row in data["cards"][group]])]
    even, odd = data["summary"]["even"], data["summary"]["odd"]
    names = {key: name for name, key in COLUMNS}
    body = [["counted cards", even["counted"], odd["counted"]],
            ["with a transcript", even["with_transcript"], odd["with_transcript"]],
            ["with a Gauntlet record", even["gauntlet"], odd["gauntlet"]],
            ["with rework", even["rework"], odd["rework"]]]
    body += [[f"{names[key]} (median)", even["median"][key], odd["median"][key]] for key in MEDIANS]
    out += ["\n## Summary\n", table(["measure", "even", "odd"], body), ""]
    out += [f"{name}: p = {'n/a' if data[key] is None else format(data[key], '.4f')}"
            for name, key in (("permutation test on weighted tokens", "p_permutation"), ("Fisher exact test on rework", "p_fisher"))]
    out += ["\n## Excluded\n", table(["card", "reason"], [[e["id"], e["reason"]] for e in data["excluded"]]),
            f"\n{data['no_event']} cards with no lifecycle event in the window"]
    out += ["\n## Stop rules\n", table(["rule", "card", "at"], [[s["rule"], s["card"], s["at"]] for s in data["stops"]])]
    return "\n".join(out)


CARD_ID = re.compile(r"\b[FTBE]-\d{4}\b")
# ponytail: a heredoc marker inside quotes, a comment or arithmetic `$((1<<n))` also opens one
HEREDOC = re.compile(r"""(?<!<)<<(-?)[ \t]*(["']?)\\?([A-Za-z_]\w*)\2""")
QUOTED = re.compile(r"""\\(.)|\$?'[^']*'|"(?:\\.|[^"\\])*"|(?<![^\s;|&()])#[^\n]*""", re.S)
ASSIGNED = r"(?:[A-Za-z_]\w*=\S*\s+)*"
PREFIX = rf"\s*{ASSIGNED}(?:rtk\s+proxy\s+{ASSIGNED})?"
COMMIT = re.compile(PREFIX + r"git\s+(?:-C\s+\S+\s+)?commit(?![\w-])")
CERNE = re.compile(PREFIX + r"cerne(?![\w./=-])")
THROWAWAY = re.compile(r"\bCERNE_(?:CACHE|CONFIG)_DIR=")
DIR_FLAG = re.compile(r"(?<!\S)--dir(?![^\s=])")
WEIGHTS = {"input_tokens": 1, "cache_creation_input_tokens": 1.25, "cache_read_input_tokens": 0.1, "output_tokens": 5}


def bare(command):
    """The command without what the shell does not execute: heredoc bodies, comments and quoted text."""
    kept, pending = [], []
    for line in command.split("\n"):
        if pending:
            dash, word = pending[0]
            if (line.lstrip("\t") if dash else line) == word:
                pending.pop(0)
            continue
        kept.append(line)
        pending = [(m[1], m[3]) for m in HEREDOC.finditer(line)]

    def mark(m):  # a quoted word stays one word, so `git -C "$W" commit` keeps its folder
        if m[0].startswith("#"):
            return ""
        return " " if m[1] == "\n" else "Q"

    return QUOTED.sub(mark, "\n".join(kept))


def shell(command):
    """(commits, cerne commands) among the simple commands the shell runs."""
    text = bare(command)
    simple = re.split(r"\n|&&|\|\||;|\||\$\(", text)
    commits = any(COMMIT.match(c) for c in simple)
    if THROWAWAY.search(text):  # an export at the top is the common use: the whole call is a throwaway project
        return commits, 0
    return commits, sum(1 for c in simple if CERNE.match(c) and not DIR_FLAG.search(c))


def brief_of(message):
    content = message.get("content") or ""
    if isinstance(content, list):
        content = "".join(part.get("text", "") for part in content if isinstance(part, dict))
    return len(content.encode("utf-8", "replace"))


def builder_measures(runs, until):
    """The sums over the card's runs; the brief and the calls before the commit are the first run's."""
    usage, calls, before = {}, {}, None
    for n, run in enumerate(runs):
        for d in lines_of(run["path"]):
            message = d.get("message")
            if d.get("type") != "assistant" or not isinstance(message, dict):
                continue
            try:
                if instant(d.get("timestamp")) > until:
                    continue
            except (ValueError, TypeError):
                continue
            seen = usage.setdefault(message.get("id"), dict.fromkeys(WEIGHTS, 0))
            for key in WEIGHTS:  # a message repeats over several lines
                seen[key] = max(seen[key], (message.get("usage") or {}).get(key) or 0)
            content = message.get("content")
            for part in content if isinstance(content, list) else []:
                if part.get("type") != "tool_use" or part.get("id") in calls:
                    continue
                command = (part.get("input") or {}).get("command") if part.get("name") == "Bash" else None
                commits, cerne = shell(command) if isinstance(command, str) else (False, 0)
                if n == 0 and commits and before is None:
                    before = len(calls)
                calls[part.get("id")] = cerne
    tokens = sum(WEIGHTS[key] * seen[key] for seen in usage.values() for key in WEIGHTS)
    return dict(zip(BUILDER, (len(runs), len(usage), round(tokens, 2), len(calls), before, sum(calls.values()),
                              brief_of(runs[0]["first"].get("message") or {}))))


def read_inputs(args):
    window = [instant(v) for v in (args.since, args.recruit_until, args.until)]
    if not os.path.isdir(args.backend):
        sys.exit(f"no backend folder: {args.backend}")
    if not os.path.exists(os.path.join(args.backend, ".git")):
        sys.exit(f"the backend folder is not a git repository: {args.backend}")
    if not os.path.isdir(args.transcripts):
        sys.exit(f"no transcripts folder: {args.transcripts}")
    if not os.path.isdir(args.repository):
        sys.exit(f"no repository folder: {args.repository}")
    if os.path.isfile(os.path.join(args.repository, ".git")):
        sys.exit(f"the repository folder is a worktree, give the main checkout: {args.repository}")
    runs = builder_runs(args.transcripts, os.path.realpath(args.repository))
    if not runs:
        sys.exit(f"no builder run in {args.transcripts} has its cwd inside {args.repository}")
    return window, runs


def main():
    ap = argparse.ArgumentParser(description="Compare two groups of delivered cards, split by the parity of their number.")
    for name in ("backend", "transcripts", "repository"):
        ap.add_argument(name)
    for name in ("--since", "--recruit-until", "--until"):
        ap.add_argument(name, required=True, help="RFC 3339 instant")
    ap.add_argument("--per-side", type=int, default=20)
    ap.add_argument("--level", default="padrão")
    ap.add_argument("--json", action="store_true")
    args = ap.parse_args()
    args.level = LEVELS.get(args.level.lower()) or ap.error(f"unknown level: {args.level}")
    try:
        window, runs = read_inputs(args)
    except ValueError as e:
        sys.exit(str(e))
    data = measure(args, window, runs)
    print(json.dumps(data, ensure_ascii=False, indent=1) if args.json else as_text(data))


main()
