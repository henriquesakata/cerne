#!/usr/bin/env python3
"""Prepares the owner's reading of what the experiment publishes (F-0745). A
script and an agent read every document; the owner reads only the titles and
each line that either marked, so it refuses rather than guess.

usage: python3 scripts/benchmark-review.py list --terms <file> [folder]
       python3 scripts/benchmark-review.py report --terms <file> --read <tsv> --out <file.md> [folder]

The terms file (one per line, # comments) holds names that must be marked; it
stays outside git. A term matches without regard to case or accents; with five
characters or more, also inside another word. The --read file is the agent's record, one line per mark,
`hash<TAB>category<TAB>excerpt`, or `hash<TAB>-` for nothing to mark.
"""
import argparse, functools, hashlib, ipaddress, json, os, re, shutil, subprocess, sys, tempfile, unicodedata

# ponytail: a bare host is one that ends in a suffix listed here; .sh, .md, .py and
# the like are left out (file names), as is a bare name with no dot.
TLD = ("com|net|org|io|dev|app|br|ai|co|cloud|local|localdomain|internal|intranet|lan|corp|home|arpa|info|biz|me|tech|xyz|so|gg|tv|"
       "us|uk|de|fr|pt|es|eu|ca|au|jp|cn|in|nl|ch|ru|it|ar|mx|cl|run|page|site|online|store|example|test|invalid|onion")
END = r"[^\s`'\"|]"
PATTERNS = [
    ("caminho de máquina", rf"(?:/Users/|/var/folders/|[A-Za-z]:\\+Users\\|(?<![\w.])(?:/home/|/private/|/tmp/|/root/|/Volumes/|~/)){END}*"),
    ("e-mail", r"[\w.+-]+@[\w-]+(?:\.[\w-]+)+"),
    ("URL ou host", rf"(?i)\b[a-z][a-z0-9+.-]*://{END}+"),
    ("URL ou host", rf"(?i)(?<![\w@.-])(?:[a-z0-9_-]+\.)+(?:{TLD})(?![\w-]|\.\w)"),
    ("URL ou host", r"(?<![\w.@])(?!(?i:localhost):)[A-Za-z][\w-]*:\d{2,5}(?!\w)"),  # a host with no dot, and its port
    ("IP", r"(?<![\d.])(?:\d{1,3}\.){3}\d{1,3}(?!\d|\.\d)"),
    ("IP", r"(?<![\w:.])[0-9A-Fa-f]{0,4}(?::[0-9A-Fa-f]{0,4}){2,7}(?![\w:])"),
    ("@identificador", r"(?<!\w)@[A-Za-z0-9][\w-]*(?:/[\w.-]+)?"),
]
# ~/ folders that every machine has: the path alone names nobody (the terms still apply inside)
COMMON_HOME = re.compile(r"""~/(?:\.claude|\.config|\.cache|\.codex|\.local|Library|go|bin)(?=$|[/\s`'"|),;:\]}>*]|\.(?:\s|$))""")
AROUND, LONG = 80, 200  # of a long line, the characters shown on each side of a mark
CATEGORIES = ["segredo", "caminho de máquina", "e-mail", "URL ou host", "IP", "@identificador", "termo"]
KINDS = {"notes": "Notas", "decisions": "Decisões", "runbooks": "Runbooks", "features": "Cards", "": "Outros arquivos"}


def die(msg):
    sys.exit(f"benchmark-review: {msg}")


@functools.lru_cache(maxsize=None)
def plain(char):
    return "".join(c for c in unicodedata.normalize("NFKD", char) if not unicodedata.combining(c)).casefold()


def fold(text):
    """The text with no case nor accents, and where each of its characters was."""
    folded, at = [], []
    for i, char in enumerate(text):
        for c in plain(char):
            folded.append(c)
            at.append(i)
    return "".join(folded), at


def read_terms(path):
    try:
        with open(path, encoding="utf-8") as f:
            terms = [t for line in f if (t := fold(line.split("#")[0].strip())[0])]
    except (OSError, UnicodeError) as e:
        die(f"cannot read the terms file: {e}")
    if not terms:
        die(f"the terms file {path} has no term")
    patterns = []
    for term in terms:
        words = r"\s+".join(map(re.escape, term.split()))  # any run of spaces between two words
        # a short one is a whole word (where _ and - end a word); the others, anywhere
        patterns.append(re.compile(words if len("".join(term.split())) >= 5 else rf"(?<![^\W_]){words}(?![^\W_])"))
    return patterns


def views(path, text):
    """What to scan: of JSON, its strings, so that no escape hides a word."""
    strings = []

    def walk(value):
        if isinstance(value, str):
            strings.append(value)
        elif isinstance(value, list):
            for v in value:
                walk(v)

    def pairs(items):  # every pair, a repeated name included
        for k, v in items:
            strings.append(k)
            walk(v)

    try:
        for part in text.split("\n") if path.endswith(".ndjson") else [text]:
            if path.endswith((".json", ".ndjson")) and part.strip():
                walk(json.loads(part, object_pairs_hook=pairs))
    except ValueError:
        return [text]
    return ["\n".join(strings)] if strings else [text]


def load(folder):
    """{hash: document}: identical content counts once."""
    docs, bad = {}, []
    for at, dirs, names in os.walk(folder):
        dirs.sort()
        bad += [f"{os.path.relpath(f'{at}/{n}', folder)} (a link)" for n in dirs + names if os.path.islink(f"{at}/{n}")]
        for name in sorted(names):
            full, path = f"{at}/{name}", os.path.relpath(f"{at}/{name}", folder)
            if os.path.islink(full):
                continue
            with open(full, "rb") as f:
                data = f.read()
            try:
                if b"\0" in data:
                    raise ValueError
                text = unicodedata.normalize("NFC", data.decode("utf-8"))
            except ValueError:
                bad.append(f"{path} (not UTF-8 text)")
                continue
            h = hashlib.sha256(data).hexdigest()[:12]
            docs.setdefault(h, {"hash": h, "text": text, "views": views(path, text), "paths": []})["paths"].append(path)
    if bad:
        die("cannot read all of it: " + ", ".join(bad))
    if not docs:
        die(f"no document under {folder}")
    return docs


def of_loopback_or_example(url):
    """A URL that names no real host and carries no user."""
    authority = re.split(r"[/?#]", url.split("://", 1)[1])[0]
    if "@" in authority:
        return False
    host = re.sub(r":[^:\]]*$", "", authority).strip("[]").lower()  # the port, written or not
    return (host in ("localhost", "::1", "example") or bool(re.fullmatch(r"127(\.\d+){3}|<[^<>]*>|\{[^{}]*\}|\$\{?\w+\}?", host))
            or bool(re.search(r"(^|\.)example(\.(com|net|org))?$", host)))


def found(view, terms):
    """(category, start, end) of every mark of the script in a text."""
    for category, pattern in PATTERNS:
        for m in re.finditer(pattern, view):
            hit = m.group(0).rstrip(".,;:!?)]}>*\\") if category != "IP" else m.group(0)
            if "://" in hit and of_loopback_or_example(hit):
                continue
            if category == "URL ou host" and "://" not in hit and re.search(r"(?i)(^|\.)example(\.(com|net|org))?$", hit):
                continue
            if category == "caminho de máquina" and COMMON_HOME.match(view, m.start()):
                continue
            if category == "IP":
                try:
                    ip = ipaddress.ip_address(hit)
                except ValueError:
                    continue
                if ip.is_loopback or not re.search(r"[0-9A-Fa-f]", hit):
                    continue
            if hit:
                yield category, m.start(), m.start() + len(hit)
    folded, at = fold(view)
    for term in terms:
        for m in term.finditer(folded):
            yield "termo", at[m.start()], at[m.end() - 1] + 1


def occurrences(view, excerpt):
    at = view.find(excerpt) if excerpt else -1
    while at >= 0:
        yield at, at + len(excerpt)
        at = view.find(excerpt, at + 1)


def leaks(docs):
    """(key, view, start, end) of gitleaks, with its default rules and no way to switch a finding off."""
    with tempfile.TemporaryDirectory() as tmp:
        os.mkdir(f"{tmp}/in")
        files = [(key, i, view) for key, doc in docs.items() for i, view in enumerate(doc["views"])]
        for n, (_, _, view) in enumerate(files):
            with open(f"{tmp}/in/{n}.txt", "w", encoding="utf-8") as f:
                f.write(view)
        env = {k: v for k, v in os.environ.items() if not k.startswith("GITLEAKS_")}
        p = subprocess.run(["gitleaks", "dir", f"{tmp}/in", "--no-banner", "--ignore-gitleaks-allow", "--exit-code", "0",
                            "--report-format", "json", "--report-path", f"{tmp}/out.json"], cwd=tmp, env=env, capture_output=True, text=True)
        if p.returncode or not os.path.exists(f"{tmp}/out.json"):
            die(f"gitleaks failed: {p.stderr.strip()[-300:]}")
        with open(f"{tmp}/out.json") as f:
            findings = json.load(f) or []
    for x in findings:
        key, i, view = files[int(os.path.basename(x["File"]).split(".")[0])]
        spans = list(occurrences(view, x.get("Secret"))) or list(occurrences(view, x["Match"].strip()))
        if not spans:  # what it found is not in the text as such: show the lines it names
            starts = [0] + [m.end() for m in re.finditer("\n", view)] + [len(view) + 1]
            first, last = (min(max(x[k], 1), len(starts) - 1) for k in ("StartLine", "EndLine"))
            spans = [(starts[first - 1], starts[last] - 1)]
        for start, end in spans:
            yield key, i, start, end


def agent_marks(path, docs):
    marks, seen, bad = [], {}, []
    try:
        with open(path, encoding="utf-8") as f:
            lines = unicodedata.normalize("NFC", f.read()).split("\n")
    except (OSError, UnicodeError) as e:
        die(f"cannot read the --read file: {e}")
    for n, line in enumerate(lines, 1):
        if not line.strip():
            continue
        h, *rest = line.rstrip("\r").split("\t", 2)
        if h not in docs:
            bad.append(f"line {n}: unknown hash {h} (the document changed after it was read?)")
            continue
        if rest == ["-"]:
            seen.setdefault(h, set()).add("-")
        elif len(rest) == 2 and rest[0].strip() not in ("", "-") and rest[1].strip():
            seen.setdefault(h, set()).add("mark")
            if not any(rest[1] in view for view in (docs[h]["text"], *docs[h]["views"])):
                bad.append(f"line {n}: the excerpt is not literally in {docs[h]['paths'][0]}")
            marks.append((h, rest[0].strip(), rest[1]))
        else:
            bad.append(f"line {n}: not `hash<TAB>-` nor `hash<TAB>category<TAB>excerpt`")
    bad += [f"both - and marks for {h} {docs[h]['paths'][0]}" for h, what in seen.items() if len(what) > 1]
    bad += [f"no line for {h} {d['paths'][0]}" for h, d in docs.items() if h not in seen]
    if bad:
        die("refused:\n" + "\n".join(bad))
    return marks


def md(text):
    return re.sub(r"([\\`*_\[\]<>|#])", r"\\\1", " ".join(str(text).split()))


def name(doc):
    """(kind, id, title) of a document; the .json and the .md of an entity share them."""
    path = doc["paths"][0]
    m = re.match(r"(.*/base)/(?:entities|content)/(\w+)/([A-Z]+-\d+)\b", path)
    if m and m.group(2) in KINDS:
        try:
            with open(f"{doc['folder']}/{m.group(1)}/entities/{m.group(2)}/{m.group(3)}.json", encoding="utf-8") as f:
                return m.group(2), m.group(3), str(json.load(f)["title"])
        except (OSError, ValueError, KeyError, TypeError):
            return m.group(2), m.group(3), path
    heading = re.search(r"(?m)^# +(.+)$", doc["text"]) if path.endswith(".md") else None
    return "", path, heading.group(1) if heading else os.path.basename(path)


def lines_of(docs, marks):
    """The lines to read: {(is a name, text): its marks and the documents that have it}.
    Marks are (key, view, start, end, category, who); a mark over lines takes them all."""
    spans, lines = {}, {}
    for key, i, start, end, category, who in marks:
        view = docs[key]["views"][i]
        first, last = view.rfind("\n", 0, start) + 1, view.find("\n", max(start, end - 1))
        spans.setdefault((key, i), []).append((first, len(view) if last < 0 else last, start, end, category, who))
    for (key, i), found_ in spans.items():
        view, blocks = docs[key]["views"][i], []
        for first, last, *mark in sorted(found_):
            if blocks and first <= blocks[-1][1]:
                blocks[-1][1] = max(blocks[-1][1], last)
                blocks[-1][2].append(mark)
            else:
                blocks.append([first, last, [mark]])
        for first, last, inside in blocks:
            raw = view[first:last]
            text, cut = raw.strip().replace("\r", " "), first + len(raw) - len(raw.lstrip())
            line = lines.setdefault((docs[key]["name"], text), {"marks": set(), "docs": {}})
            line["marks"].update((max(s - cut, 0), min(e - cut, len(text)), c, w) for s, e, c, w in inside)
            line["docs"].setdefault(key, (i, first))
    # also the documents that have the same line and no mark of their own on it
    for key, doc in docs.items():
        for i, view in enumerate([] if doc["name"] else doc["views"]):
            at = 0
            for raw in view.split("\n"):
                if line := lines.get((False, raw.strip().replace("\r", " "))):
                    line["docs"].setdefault(key, (i, at))
                at += len(raw) + 1
    return lines


def show(text, marks):
    """The line with every mark visible; of a long one, only what is around each."""
    spans = []
    for start, end in sorted((s, e) for s, e, _, _ in marks):
        if spans and start < spans[-1][1]:
            spans[-1][1] = max(spans[-1][1], end)
        else:
            spans.append([start, end])
    windows = [[0, len(text)]] if len(text) <= LONG else []
    for start, end in [] if windows else spans:
        start, end = max(start - AROUND, 0), min(end + AROUND, len(text))
        if windows and start <= windows[-1][1]:
            windows[-1][1] = max(windows[-1][1], end)
        else:
            windows.append([start, end])
    shown = []
    for first, last in windows:
        piece, at = "", first
        for start, end in spans:
            if first <= start < last:
                piece += f"{text[at:start]}⟦{text[start:end]}⟧"
                at = end
        shown.append(piece + text[at:last])
    out = ("…" if windows[0][0] else "") + " … ".join(shown) + ("…" if windows[-1][1] < len(text) else "")
    return "\n".join("    " + line for line in out.split("\n"))


def reading(docs, marks):
    lines = lines_of(docs, marks)
    order = {k: n for n, k in enumerate(sorted(docs, key=lambda k: docs[k]["paths"][0]))}
    where = lambda item: min((order[k], at) for k, at in item[1]["docs"].items())
    label = lambda k: "{1} — {2}".format(*map(md, name(docs[k])))
    documents = {k: d for k, d in docs.items() if not d["name"]}
    out = ["# Leitura do que será publicado\n", f"Documentos: {len(documents)} (conteúdos distintos)",
           f"Linhas a ler: {len(lines)}\n", "| categoria | linhas |\n|---|---|"]
    categories = [{m[2] for m in line["marks"]} for line in lines.values()]
    every = dict.fromkeys(CATEGORIES + sorted({c for cs in categories for c in cs}))
    out += [f"| {md(c)} | {n} |" for c in every if (n := sum(c in cs for cs in categories))]
    out += ["\n**O que não está marcado foi lido só por um script e um agente.**\n", "## Linhas marcadas"]
    heading = None
    for number, ((is_name, text), line) in enumerate(sorted(lines.items(), key=lambda kv: (kv[0][0], where(kv))), 1):
        first, *others = sorted(line["docs"], key=order.get)
        here = "" if is_name else first
        if here != heading:
            heading = here
            out.append("\n### Nomes de arquivos e pastas" if is_name else f"\n### {label(first)}\n\n`{docs[first]['paths'][0]}`")
        categories = dict.fromkeys(c for *_, c, _ in sorted(line["marks"]))
        who = " e ".join(w for w in ("script", "agente") if any(m[3] == w for m in line["marks"]))
        out.append(f"\n**{number}.** {', '.join(map(md, categories))} · marcado por {who}\n\n{show(text, line['marks'])}")
        if others:
            out.append(f"\nTambém em: {'; '.join(dict.fromkeys(label(k) for k in others))}")
    out.append("\n## Todos os documentos, pelo título")
    titles = {}  # (kind, id, title) -> tasks
    for doc in documents.values():
        tasks = titles.setdefault(name(doc), set())
        tasks.update(m.group(1) for p in doc["paths"] if (m := re.match(r"(?:.*/)?tasks/([^/]+)/", p)))
    for kind, heading in KINDS.items():
        rows = sorted((k, t) for k, t in titles.items() if k[0] == kind)
        if rows:
            out.append(f"\n### {heading}\n")
            out += [f"- {md(id_) if kind else f'`{id_}`'} — {md(title)}"
                    + (f" ({len(t)} tarefa{'s' if len(t) > 1 else ''})" if t else "") for (_, id_, title), t in rows]
    return "\n".join(out) + "\n", len(lines)


def main():
    default = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "docs", "benchmark")
    ap = argparse.ArgumentParser(prog="benchmark-review.py")
    sub = ap.add_subparsers(dest="verb", required=True)
    for verb in ("list", "report"):
        p = sub.add_parser(verb)
        p.add_argument("--terms", required=True)
        if verb == "report":
            p.add_argument("--read", required=True)
            p.add_argument("--out", required=True)
        p.add_argument("folder", nargs="?", default=default)
    args = ap.parse_args()
    terms = read_terms(args.terms)
    if not shutil.which("gitleaks"):
        die("no gitleaks on PATH")
    folder = os.path.realpath(args.folder)
    if args.verb == "report" and os.path.realpath(args.out).startswith(folder + os.sep):
        die("--out is inside the folder that gets published")
    docs = load(folder)
    if args.verb == "list":
        for doc in sorted(docs.values(), key=lambda d: d["paths"][0]):
            print(f"{doc['hash']}\t{doc['paths'][0]}")
        return
    said = agent_marks(args.read, docs)
    for doc in docs.values():
        doc.update(folder=folder, name=False)
    # what is published has names too: each folder and file, once
    names = {"/".join(parts[:n]) for d in docs.values() for p in d["paths"] for parts in [p.split("/")] for n in range(1, len(parts) + 1)}
    docs.update({f"name {p}": {"views": [p], "paths": [p], "name": True} for p in sorted(names)})
    marks = [(k, i, s, e, c, "script") for k, d in docs.items() for i, view in enumerate(d["views"]) for c, s, e in found(view, terms)]
    marks += [(k, i, s, e, "segredo", "script") for k, i, s, e in leaks(docs)]
    for h, category, excerpt in said:
        views_ = docs[h]["views"]
        # the raw text only for an excerpt that no scanned view has (a piece of JSON, say)
        if not any(excerpt in view for view in views_):
            views_.append(docs[h]["text"])
        marks += [(h, i, s, e, category, "agente") for i, view in enumerate(views_) for s, e in occurrences(view, excerpt)]
    # of a path, a mark counts for the name it ends in: the folders above have their own
    marks = [m for m in marks if not docs[m[0]]["name"] or m[3] > docs[m[0]]["paths"][0].rfind("/") + 1]
    text, count = reading(docs, marks)
    with open(args.out, "w", encoding="utf-8") as f:
        f.write(text)
    print(f"{args.out}: {sum(not d['name'] for d in docs.values())} documents, {count} lines to read")


if __name__ == "__main__":
    main()
