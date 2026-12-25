#!/bin/sh
# Tests for scripts/benchmark-review.py with invented documents (F-0745).
#   sh scripts/benchmark-review_test.sh
here=$(cd "$(dirname "$0")" && pwd)
exec python3 -I - "$here/benchmark-review.py" <<'PY'
# F-0745 crit. 11
import json, os, re, shutil, subprocess, sys, tempfile

script, tmp, failed = sys.argv[1], tempfile.mkdtemp(), []


def check(name, ok, detail=""):
    print(("ok   " if ok else "FAIL ") + name)
    if not ok:
        failed.append(name)
        print("     | " + str(detail).replace("\n", "\n     | "))


def write(path, text):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as f:
        f.write(text if isinstance(text, bytes) else text.encode())
    return path


def run(*args, env=None):
    p = subprocess.run([sys.executable, "-I", script, *args], capture_output=True, text=True, env=env)
    return p.returncode, p.stdout + p.stderr


# assembled here, so that no scanner reads it in this file
planted = "glpat-" + "Zq8vN3xLp0Rt7" + "Ks2Wm5Y"
folder, terms, out = f"{tmp}/pub", write(f"{tmp}/terms", "# invented\nZorblax  # a project\nQuix Nimbus\nkip\n"), f"{tmp}/reading.md"
marked = "\n".join([
    "a value: " + planted,
    "home /Users/someone/work/x and /var/folders/ab/cd and /tmp/scratch-9",
    "write to someone@mail.invented.io please",
    "see https://wiki.acme-invented.com/page and git.invented.dev and http://db:5432/x",
    "server 10.1.2.3 and fe80::1c2d:3e4f",
    "ask @invented-handle about zorblax_api, then QUIX NIMBUS.",
    "clean: http://localhost:7717/a http://127.0.0.1/b 127.0.0.2 ::1 https://example.com/c http://<host>/d http://127.0.0.1:<porta>/e http://localhost:${port}/f main.go spec.md 12:30:45 file.go:142 localhost:3000 step:1",
    "a port: gitea:3000 answers",
    "common: ~/.claude/x ~/.config/y ~/.cache ~/.codex/z ~/.local/bin ~/Library/Caches ~/go/bin ~/bin/t",
    "own: ~/projetos-inventados/a ~/.claude.json ~/.ssh/id and in a common one ~/go/zorblax-src",
    "inside: ZorblaxClient, unzorblax and zórblax",
    "short: Kipling skip, but kíp",
    "the plan has spaces and (a+b)* [x]? here",
])
for task in ("F-0001", "F-0002"):
    base = f"{folder}/tasks/{task}/base"
    write(f"{base}/entities/notes/N-0001.json", json.dumps({"id": "N-0001", "title": "A shared note", "gist": "line\nZorblax starts it"}))
    write(f"{base}/content/notes/N-0001.md", marked)
write(f"{folder}/tasks/F-0002/base/entities/decisions/D-0001.json", json.dumps({"id": "D-0001", "title": "A lone decision"}))
write(f"{folder}/README.md", "# The experiment\n\nNothing here but /Users/someone/work/x again.\n")


def documents(at=folder):
    code, text = run("list", "--terms", terms, at)
    assert code == 0, text
    return dict((line.split("\t")[1], line.split("\t")[0]) for line in text.splitlines())


def report(lines, at=folder, to=out, env=None):
    if os.path.exists(to):
        os.remove(to)
    record = write(f"{tmp}/read.tsv", "".join(line + "\n" for line in lines))
    code, text = run("report", "--terms", terms, "--read", record, "--out", to, at, env=env)
    md = open(to).read() if os.path.exists(to) else None
    return code, text, md


docs = documents()
check("list: identical content counts once", len(docs) == 4, docs)
note_md = docs["tasks/F-0001/base/content/notes/N-0001.md"]
clean = [f"{h}\t-" for h in docs.values()]

code, text, md = report(clean)
check("report: written, marks are not an error", code == 0 and md, text)
quoted = re.findall(r"⟦(.*?)⟧", md or "")
for name, what in [("secret", planted), ("home path", "/Users/someone/work/x"), ("temp path", "/var/folders/ab/cd"),
                   ("tmp path", "/tmp/scratch-9"), ("e-mail", "someone@mail.invented.io"), ("URL", "https://wiki.acme-invented.com/page"),
                   ("bare host", "git.invented.dev"), ("URL with a short host", "http://db:5432/x"), ("IPv4", "10.1.2.3"),
                   ("IPv6", "fe80::1c2d:3e4f"), ("handle", "@invented-handle"), ("term before an underscore", "zorblax"),
                   ("term of two words", "QUIX NIMBUS"), ("term after an escape in JSON", "Zorblax"), ("term without its accent", "zórblax"),
                   ("short term, accent ignored", "kíp"), ("host with a port and no dot", "gitea:3000"),
                   ("own home folder", "~/projetos-inventados/a"), ("home file beside a common folder", "~/.claude.json"),
                   ("home folder not in the list", "~/.ssh/id")]:
    check(f"marked: {name}", what in quoted, quoted)
for what in ("localhost", "127.0.0", "<porta>", "${port}", "::1", "example.com", "<host>", "main.go", "spec.md", "12:30:45", "file.go", "step:1",
             "Kipling", "skip", "~/.config", "~/.cache", "~/.codex", "~/.local", "~/Library", "~/go", "~/bin"):
    check(f"not marked: {what}", not any(what == q if what == "::1" else what in q for q in quoted), quoted)
check("inside a longer word: only the term", "inside: ⟦Zorblax⟧Client, un⟦zorblax⟧ and ⟦zórblax⟧" in md, md)
check("a term inside a common home folder", "~/go/⟦zorblax⟧-src" in md, md)
for category in ("segredo", "caminho de máquina", "e-mail", "URL ou host", "IP", "@identificador", "termo"):
    check(f"counted: {category}", re.search(rf"^\| {category} \| [1-9]", md or "", re.M), md)


def entries(md):
    return [(head, block) for head, block in re.findall(r"(?m)^\*\*\d+\.\*\* (.*)\n\n((?:    .*\n)+)", md or "")]


def having(md, text):
    return [(head, block) for head, block in entries(md) if text in block]


check("counts: documents, lines and the warning", "Documentos: 4" in md and f"Linhas a ler: {len(entries(md))}\n" in md
      and "só por um script e um agente" in md, md)
check("one line, two marks: one entry with both", len(having(md, "a port:")) == 1 and len(having(md, "server")) == 1
      and len(re.findall("⟦", having(md, "server")[0][1])) == 2, md)
check("a URL and its host: one entry, one bracket", having(md, "see ")[0][1].count("⟦https://wiki.acme-invented.com/page⟧") == 1, md)
check("the same excerpt in different lines: an entry each", len(having(md, "⟦/Users/someone/work/x⟧")) == 2, md)
record = [f"{h}\t-" for h in docs.values() if h != note_md]
code, text, md = report(record + [f"{note_md}\tperson\tthe plan has spaces", f"{note_md}\tdesign\t(a+b)* [x]?",
                                  f"{note_md}\tperson\t/Users/someone/work/x"])
quoted = re.findall(r"⟦(.*?)⟧", md or "")
check("agent: a multi-word excerpt", "the plan has spaces" in quoted, text)
check("agent: regex characters match literally", "(a+b)* [x]?" in quoted, text)
merged = re.findall(r"(?m)^.*script e agente.*\n\n.*⟦/Users/someone/work/x⟧.*$", md or "")
check("agent and script on one excerpt: merged", len(merged) == 1 and quoted.count("/Users/someone/work/x") == 2, md)


def refused(name, lines, *says, **how):
    code, text, md = report(lines, **how)
    check(f"refused: {name}", code != 0 and md is None and all(s in text for s in says), f"{code} {text}")


# --- long lines, excerpts over several lines, names ---
other = f"{tmp}/other"
write(f"{other}/a.md", "start " + "x " * 200 + "one@invented-a.io " + "y " * 200 + "two@invented-b.io " + "z " * 200 + "end\n"
      "first of a passage\nsecond of it\nthird of it\nafter\n")
write(f"{other}/b.md", "start of b\nfirst of a passage\n")
write(f"{other}/zorblax-notes/plain.txt", "nothing\n")
write(f"{other}/kept/ask-kíp.txt", "nothing at all\n")
rows = documents(other)
a_md = rows["a.md"]
code, text, md = report([f"{h}\t-" for h in rows.values() if h != a_md] + [f"{a_md}\tperson\tpassage"], at=other)
long = having(md, "one@")
check("a long line: the text around each mark", len(long) == 1 and len(long[0][1]) < 500 and "⟦two@invented-b.io⟧" in long[0][1]
      and "start" not in long[0][1] and "…" in long[0][1], md)
check("a name of a folder is marked, with its path", len(having(md, "⟦zorblax⟧-notes")) == 1, md)
check("a name of a file is marked, with its path", len(having(md, "kept/ask-⟦kíp⟧.txt")) == 1, md)
two = having(md, "of a ⟦passage⟧")
check("the same line of two documents: one entry", len(two) == 1 and "b.md" in md.split("of a ⟦passage⟧")[1].split("**")[0], md)
# an excerpt of the agent cannot hold a newline in a TSV field; gitleaks can, with a private block
block = "-----BEGIN RSA " + "PRIVATE KEY-----\n" + "\n".join("MIIEowIBAAKCAQEAu1SU1LfVLPHCozMxH2Mo4lgOEePzNm0tRgeLezV6ffAt0gun"[i:] + "Zq8vN3xLp0Rt" for i in (0, 3, 6)) + "\n-----END RSA " + "PRIVATE KEY-----"
write(f"{other}/c.md", "before\n" + block + "\nafter\n")
rows = documents(other)
code, text, md = report([f"{h}\t-" for h in rows.values()], at=other)
several = having(md, "BEGIN RSA")
check("a mark over several lines shows them all", len(several) == 1 and several[0][1].count("\n") == 5 and "END RSA" in several[0][1], md)

refused("a document with no line", [f"{h}\t-" for h in docs.values() if h != note_md], note_md, "N-0001.md")
refused("an unknown hash", clean + ["0123456789ab\t-"], "line 5", "0123456789ab")
refused("an excerpt that is not in the document", record + [f"{note_md}\tperson\tthe plan has Spaces"], "line 4")
refused("both - and marks", clean + [f"{note_md}\tperson\tthe plan has spaces"], note_md)
refused("a line with no excerpt", record + [f"{note_md}\tperson"], "line 4")
refused("the reading file inside what is published", clean, "inside", to=f"{folder}/reading.md")
for name, content in [("an empty terms file", "# nothing\n\n"), ("no terms file", None)]:
    good = terms
    terms = write(f"{tmp}/other-terms", content) if content else f"{tmp}/absent"
    refused(name, clean, "terms")
    terms = good
os.mkdir(f"{tmp}/bin")
refused("no gitleaks", clean, "gitleaks", env={**os.environ, "PATH": f"{tmp}/bin"})
write(f"{folder}/blob", b"\xff\xfe\x00binary")
refused("a file that is not text", clean, "blob")
os.remove(f"{folder}/blob")
os.symlink(terms, f"{folder}/link")
refused("a symbolic link", clean, "link")
os.remove(f"{folder}/link")

shutil.rmtree(tmp)
sys.exit(1 if failed else 0)
PY
