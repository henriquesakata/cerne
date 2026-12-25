#!/usr/bin/env python3
"""Prepares the owner's reading of what the experiment publishes (F-0745). A
script and an agent read every document; the owner reads only the titles and
what they marked, so it refuses rather than guess.

usage: python3 scripts/benchmark-review.py list --terms <file> [folder]
       python3 scripts/benchmark-review.py report --terms <file> --read <tsv> --out <file.md> [folder]

The terms file (one per line, # comments) holds names that must be marked; it
stays outside git. The --read file is the agent's record, one line per mark,
`hash<TAB>category<TAB>excerpt`, or `hash<TAB>-` for nothing to mark.
"""
import argparse, hashlib, ipaddress, json, os, re, shutil, subprocess, sys, tempfile, unicodedata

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
    ("IP", r"(?<![\d.])(?:\d{1,3}\.){3}\d{1,3}(?!\d|\.\d)"),
    ("IP", r"(?<![\w:.])[0-9A-Fa-f]{0,4}(?::[0-9A-Fa-f]{0,4}){2,7}(?![\w:])"),
    ("@identificador", r"(?<!\w)@[A-Za-z0-9][\w-]*(?:/[\w.-]+)?"),
]
CATEGORIES = ["segredo", "caminho de máquina", "e-mail", "URL ou host", "IP", "@identificador", "termo"]
KINDS = {"notes": "Notas", "decisions": "Decisões", "runbooks": "Runbooks", "features": "Cards", "": "Outros arquivos"}


def die(msg):
    sys.exit(f"benchmark-review: {msg}")


def read_terms(path):
    try:
        with open(path, encoding="utf-8") as f:
            terms = [t for line in f if (t := unicodedata.normalize("NFC", line.split("#")[0].strip()))]
    except (OSError, UnicodeError) as e:
        die(f"cannot read the terms file: {e}")
    if not terms:
        die(f"the terms file {path} has no term")
    # whole word, where _ and - end a word; any run of spaces between two words
    words = (r"\s+".join(map(re.escape, t.split())) for t in terms)
    return [re.compile(rf"(?i)(?<![^\W_]){w}(?![^\W_])") for w in words]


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
    for category, pattern in PATTERNS:
        for m in re.finditer(pattern, view):
            hit = m.group(0).rstrip(".,;:!?)]}>*\\") if category != "IP" else m.group(0)
            if "://" in hit and of_loopback_or_example(hit):
                continue
            if category == "URL ou host" and "://" not in hit and re.search(r"(?i)(^|\.)example(\.(com|net|org))?$", hit):
                continue
            if category == "IP":
                try:
                    ip = ipaddress.ip_address(hit)
                except ValueError:
                    continue
                if ip.is_loopback or not re.search(r"[0-9A-Fa-f]", hit):
                    continue
            if hit:
                yield category, hit
    for term in terms:
        for m in term.finditer(view):
            yield "termo", m.group(0)


def leaks(docs):
    """(hash, excerpt) of gitleaks, with its default rules and no way to switch a finding off."""
    with tempfile.TemporaryDirectory() as tmp:
        os.mkdir(f"{tmp}/in")
        for h, doc in docs.items():
            for i, view in enumerate({doc["text"], *doc["views"]}):
                with open(f"{tmp}/in/{h}-{i}.txt", "w", encoding="utf-8") as f:
                    f.write(view)
        env = {k: v for k, v in os.environ.items() if not k.startswith("GITLEAKS_")}
        p = subprocess.run(["gitleaks", "dir", f"{tmp}/in", "--no-banner", "--ignore-gitleaks-allow", "--exit-code", "0",
                            "--report-format", "json", "--report-path", f"{tmp}/out.json"], cwd=tmp, env=env, capture_output=True, text=True)
        if p.returncode or not os.path.exists(f"{tmp}/out.json"):
            die(f"gitleaks failed: {p.stderr.strip()[-300:]}")
        with open(f"{tmp}/out.json") as f:
            return [(os.path.basename(x["File"]).split("-")[0], x.get("Secret") or x["Match"]) for x in json.load(f) or []]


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


def around(doc, excerpt):
    """The line of the first occurrence, with the excerpt visible, and how many there are."""
    first = excerpt.split("\n")[0]
    for view in (*doc["views"], doc["text"]):
        at = view.find(first)
        if at >= 0:
            start, end = view.rfind("\n", 0, at) + 1, view.find("\n", at + len(first))
            end = len(view) if end < 0 else end
            left, right = view[start:at], view[at + len(first):end]
            left = "…" + left[-80:] if len(left) > 80 else left
            right = right[:80] + "…" if len(right) > 80 else right
            return f"{left}⟦{first}⟧{right}".replace("\r", " "), view.count(first)
    return f"⟦{first}⟧", 1


def reading(docs, marks):
    items = {}  # excerpt -> categories, who, documents
    order = {h: i for i, h in enumerate(sorted(docs, key=lambda h: docs[h]["paths"][0]))}
    for h, category, excerpt, who in marks:
        item = items.setdefault(excerpt, {"categories": {}, "who": set(), "docs": set()})
        item["categories"][category] = None
        item["who"].add(who)
        item["docs"].add(h)
    label = lambda h: "{1} — {2}".format(*map(md, name(docs[h])))
    out = ["# Leitura do que será publicado\n", f"Documentos: {len(docs)} (conteúdos distintos)",
           f"Trechos marcados: {len(items)}\n", "| categoria | trechos |\n|---|---|"]
    every = dict.fromkeys(CATEGORIES + [c for i in items.values() for c in i["categories"]])
    out += [f"| {md(c)} | {n} |" for c in every if (n := sum(c in i["categories"] for i in items.values()))]
    out += ["\n**O que não está marcado foi lido só por um script e um agente.**\n", "## Trechos marcados"]
    heading, number = None, 0
    for excerpt, item in sorted(items.items(), key=lambda kv: (min(order[h] for h in kv[1]["docs"]), kv[0])):
        first, *others = sorted(item["docs"], key=order.get)
        if first != heading:
            heading = first
            out.append(f"\n### {label(first)}\n\n`{docs[first]['paths'][0]}`")
        number += 1
        line, times = around(docs[first], excerpt)
        who = " e ".join(w for w in ("script", "agente") if w in item["who"])
        out.append(f"\n**{number}.** {', '.join(map(md, item['categories']))} · marcado por {who}"
                   + (f" · {times} vezes neste documento" if times > 1 else "") + f"\n\n    {line}")
        if others:
            out.append(f"\nTambém em: {'; '.join(dict.fromkeys(label(h) for h in others))}")
    out.append("\n## Todos os documentos, pelo título")
    titles = {}  # (kind, id, title) -> tasks
    for doc in docs.values():
        tasks = titles.setdefault(name(doc), set())
        tasks.update(m.group(1) for p in doc["paths"] if (m := re.match(r"(?:.*/)?tasks/([^/]+)/", p)))
    for kind, heading in KINDS.items():
        rows = sorted((k, t) for k, t in titles.items() if k[0] == kind)
        if rows:
            out.append(f"\n### {heading}\n")
            out += [f"- {md(id_) if kind else f'`{id_}`'} — {md(title)}"
                    + (f" ({len(t)} tarefa{'s' if len(t) > 1 else ''})" if t else "") for (_, id_, title), t in rows]
    return "\n".join(out) + "\n"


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
    for doc in docs.values():
        doc["folder"] = folder
    marks = [(h, c, e, "agente") for h, c, e in agent_marks(args.read, docs)]
    marks += [(h, c, e, "script") for h, d in docs.items() for view in d["views"] for c, e in found(view, terms)]
    marks += [(h, "segredo", e, "script") for h, e in leaks(docs)]
    with open(args.out, "w", encoding="utf-8") as f:
        f.write(reading(docs, marks))
    print(f"{args.out}: {len(docs)} documents, {len({m[2] for m in marks})} marked excerpts")


if __name__ == "__main__":
    main()
