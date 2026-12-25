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
folder, terms, out = f"{tmp}/pub", write(f"{tmp}/terms", "# invented\nZorblax  # a project\nQuix Nimbus\n"), f"{tmp}/reading.md"
marked = "\n".join([
    "a value: " + planted,
    "home /Users/someone/work/x and /var/folders/ab/cd and /tmp/scratch-9",
    "write to someone@mail.invented.io please",
    "see https://wiki.acme-invented.com/page and git.invented.dev and http://db:5432/x",
    "server 10.1.2.3 and fe80::1c2d:3e4f",
    "ask @invented-handle about zorblax_api, then QUIX NIMBUS.",
    "clean: http://localhost:7717/a http://127.0.0.1/b 127.0.0.2 ::1 https://example.com/c http://<host>/d http://127.0.0.1:<porta>/e http://localhost:${port}/f main.go spec.md 12:30:45",
    "longer: Zorblaxian, unzorblax",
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
                   ("term of two words", "QUIX NIMBUS"), ("term after an escape in JSON", "Zorblax")]:
    check(f"marked: {name}", what in quoted, quoted)
for what in ("localhost", "127.0.0", "<porta>", "${port}", "::1", "example.com", "<host>", "main.go", "spec.md", "12:30:45", "Zorblaxian", "unzorblax"):
    check(f"not marked: {what}", not any(what == q if what == "::1" else what in q for q in quoted), quoted)
for category in ("segredo", "caminho de máquina", "e-mail", "URL ou host", "IP", "@identificador", "termo"):
    check(f"counted: {category}", re.search(rf"^\| {category} \| [1-9]", md or "", re.M), md)
check("counts: documents and the warning", "Documentos: 4" in md and "só por um script e um agente" in md, md)
check("the same excerpt in two documents: one number", quoted.count("/Users/someone/work/x") == 1, quoted)
check("and lists both", re.search(r"Também em:.*(N-0001|README)", md or ""), md)
check("a shared document: one title, both tasks", len(re.findall(r"^- N-0001 — A shared note \(2 tarefas\)$", md or "", re.M)) == 1, md)
check("titles by type", "### Notas" in md and "### Decisões" in md and "- D-0001 — A lone decision (1 tarefa)" in md, md)

record = [f"{h}\t-" for h in docs.values() if h != note_md]
code, text, md = report(record + [f"{note_md}\tperson\tthe plan has spaces", f"{note_md}\tdesign\t(a+b)* [x]?",
                                  f"{note_md}\tperson\t/Users/someone/work/x"])
quoted = re.findall(r"⟦(.*?)⟧", md or "")
check("agent: a multi-word excerpt", "the plan has spaces" in quoted, text)
check("agent: regex characters match literally", "(a+b)* [x]?" in quoted, text)
check("agent and script on one excerpt: merged", quoted.count("/Users/someone/work/x") == 1 and "script e agente" in md, md)


def refused(name, lines, *says, **how):
    code, text, md = report(lines, **how)
    check(f"refused: {name}", code != 0 and md is None and all(s in text for s in says), f"{code} {text}")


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
