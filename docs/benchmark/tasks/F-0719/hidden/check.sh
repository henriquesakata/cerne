#!/bin/sh
# usage: check.sh <built cerne binary> -> "crit N pass|fail" for F-0719 criteria 1, 3, 4 and 6 to 11.
exec python3 -I - "$1" <<'PY'
import glob, json, os, re, shutil, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor

BIN = os.path.abspath(sys.argv[1])
ROOT = os.path.realpath(tempfile.mkdtemp(prefix="f0719-"))
A = "aaaaaaaa-1111-4000-8000-000000000001"  # the session that holds the old draft
B = "bbbbbbbb-2222-4000-8000-000000000002"  # the other one, on another copy of the project
SPEC = """---
cerne_id: F-0001
---

# Alpha

**Nível:** leve

## Problema

prosa-um

## Objetivo e critérios de aceitação

1. QUANDO x O SISTEMA DEVE y. (manual verification)

## Decisões do design

decisao-um

## Desenho

desenho-um

## Verificação

Barra: a barra nomeada

- Pergunta ao juiz: qual é melhor?

## Execução recomendada (agente)

execucao-um

## Fora de escopo

nada
"""
PLAN = """---
cerne_id: F-0001
---

# Plano

## Estratégia

estrategia-um, uma mudanca pequena e direta.

## Passos

- [ ] passo um

## Riscos

risco-um
"""
RESULT = """---
cerne_id: F-0001
---

# Alpha

## Resultado

entrega-base

## Aceitação

critério 1 → verificado à mão.

## O que mudou

mudanca-base

## Débitos e follow-ups

nenhum

## Aprendizados e desvios

nenhum

## Gauntlet

Barra: a barra nomeada
"""
# per document: two anchors far enough apart for two edits not to cross
ANCHORS = {"spec": ("prosa-um", "desenho-um"), "plan": ("estrategia-um", "risco-um"), "result": ("entrega-base", "mudanca-base")}


def expect(cond, what):
    if not cond:
        raise AssertionError(what)


def write(path, text):
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)


def body(text):
    return re.sub(r"\A---\n.*?\n---\n", "", text, flags=re.S).strip()


def plus(text, anchor, *lines):
    """text with lines added under the anchor line."""
    expect(anchor in text, f"the draft lacks {anchor!r}: {text[:300]}")
    return text.replace(anchor, "\n".join((anchor, *lines)), 1)


def swap(text, old, new):
    expect(old in text, f"the draft lacks {old!r}: {text[:300]}")
    return text.replace(old, new, 1)


class Lab:
    """A project in the given state; "a" and "b" are two copies of it, each with its own cache."""

    def __init__(self, name, state="in_development"):
        self.dir = tempfile.mkdtemp(prefix=f"{name}-", dir=ROOT)
        os.makedirs(f"{self.dir}/home")
        os.makedirs(f"{self.dir}/a")
        write(f"{self.dir}/home/.gitconfig", "[user]\n\tname = t\n\temail = t@localhost\n[init]\n\tdefaultBranch = main\n")
        self.origin = f"{self.dir}/origin.git"
        self.git("init", "-q", "--bare", "-b", "main", self.origin)
        self.git("init", "-q", "-b", "main", f"{self.dir}/a")
        self.ok("init", "--backend", self.origin, "--name", "demo", "--docs-language", "pt-BR")
        self.ok("feature", "new", "Alpha", "--context", "ctx")
        self.ok("pull")
        write(self.doc("spec"), SPEC)
        self.ok("push")
        self.ok("feature", "retag", "F-0001", "--facet", "code", "--component", "x")
        if state != "candidate":
            self.approve()
            self.ok("pull")
            write(self.doc("plan"), PLAN)
            self.ok("push")
            self.ok("feature", "start", "F-0001")
        if state == "done":
            self.ok("pull")
            write(self.doc("result"), RESULT)
            self.ok("push")
            self.ok("feature", "complete", "F-0001")
        shutil.copytree(f"{self.dir}/a", f"{self.dir}/b", ignore=shutil.ignore_patterns(".docs"))
        self.state = state

    def approve(self):
        self.ok("pull")  # a human approves what the backend holds
        self.ok("feature", "approve", "F-0001")

    def doc(self, name):
        return glob.glob(f"{self.dir}/a/.docs/current/features/F-0001-*")[0] + f"/{name}.md"

    def env(self, side, session=None):
        base = {k: v for k, v in os.environ.items() if not k.startswith(("CERNE_", "CLAUDE", "CURSOR_", "COPILOT_", "GIT_"))}
        env = {**base, "HOME": f"{self.dir}/home", "CERNE_CACHE_DIR": f"{self.dir}/cache-{side}",
               "CERNE_CONFIG_DIR": f"{self.dir}/config-{side}", "GIT_CONFIG_NOSYSTEM": "1"}
        if session:
            env.update(CERNE_ACTOR="agent", CERNE_SESSION=session)
        return env

    def git(self, *args):
        return subprocess.run(["git", *args], env=self.env("a"), check=True, capture_output=True, text=True, timeout=180).stdout

    def back(self, *args):
        return self.git("--git-dir", self.origin, *args)

    def run(self, *args, side="a", session=None, path=None):
        env = self.env(side, session)
        if path:
            env["PATH"] = path + os.pathsep + env["PATH"]
        p = subprocess.run([BIN, *args], cwd=f"{self.dir}/{side}", env=env, stdin=subprocess.DEVNULL,
                           capture_output=True, text=True, timeout=180)
        self.stdout = p.stdout
        return p.returncode, p.stdout + p.stderr

    def ok(self, *args, **kw):
        code, out = self.run(*args, **kw)
        expect(code == 0, f"{args}: {out[-600:]}")
        return out

    def draft(self, doc="spec", side="a"):
        """What a writer starts from: 'cerne show <id> --doc <doc>', after a pull."""
        self.ok("pull", side=side)
        self.ok("show", "F-0001", "--doc", doc, side=side, session=A if side == "a" else B)
        return self.stdout

    def version(self, doc="spec"):
        found = re.search(r"(?m)^cerne_base: ([0-9a-f]{12,})", self.draft(doc, side="b"))
        expect(found, "'cerne show' printed no cerne_base line")
        return found[1]

    def send(self, text, *more, doc="spec", verb="amend", side="a", path=None):
        write(f"{self.dir}/{side}/in.md", text)
        args = ["feature", "spec", "F-0001"] if verb == "spec" else ["feature", "amend", "F-0001", "--doc", doc, "--reason", f"from-{side}"]
        return self.run(*args, "--file", "in.md", *more, side=side, session=A if side == "a" else B, path=path)

    def other(self, change, doc="spec", verb="amend"):
        """The other session writes, and the version its write left is returned."""
        code, out = self.send(change(self.draft(doc, side="b")), doc=doc, verb=verb, side="b")
        expect(code == 0, f"the other session's write: {out[-600:]}")
        return self.version(doc)

    def head(self):
        return self.back("rev-parse", "HEAD").strip()

    def commits(self):
        return int(self.back("rev-list", "--count", "HEAD"))

    def stored(self, doc="spec"):
        return self.back("show", f"HEAD:content/features/F-0001/{doc}.md")

    def events(self, kind):
        out = []
        for path in self.back("ls-tree", "-r", "--name-only", "HEAD", "events").split():
            out += [e for e in map(json.loads, filter(None, self.back("show", f"HEAD:{path}").splitlines())) if e.get("type") == kind]
        return out


def merged_values(event):
    """Every value under a "merged" key of the event, at any depth."""
    if not isinstance(event, dict):
        return []
    return [str(v) for k, v in event.items() if k == "merged"] + [x for v in event.values() for x in merged_values(v)]


def refused(x, head, code, out):
    expect(code != 0, f"was not refused: {out[-800:]}")
    expect(x.head() == head, f"something was written: {out[-800:]}")


def crit1():
    x = Lab("1")
    mine = x.draft()
    lines = [f"ZB{i:02d}" for i in range(25)]
    v = x.other(lambda d: plus(d, "prosa-um", *lines))
    head = x.head()
    code, out = x.send(plus(mine, "desenho-um", "ZMEU"))
    refused(x, head, code, out)
    missing = [l for l in lines if l not in out]
    expect(not missing, f"the refusal does not list {missing}: {out[-900:]}")
    merge, base = re.search(rf"--merge[ =]{v}", out), re.search(rf"--base[ =]{v}", out)
    expect(merge and base, f"the refusal offers no --merge {v} next to --base {v}: {out[-900:]}")
    expect(merge.start() < base.start(), f"--merge does not come before --base: {out[-900:]}")


def both_stored(x, doc, mine, start, v, verb="amend"):
    """'--merge v' stores the current text with my two-anchor edit, in one commit."""
    first, second = ANCHORS[doc]
    expected = body(plus(x.stored(doc), second, "ZMEU"))
    revisions = lambda: len(x.back("ls-tree", "-r", "--name-only", "HEAD", "content/revisions").split())
    commits, edits, kept = x.commits(), len(x.events("feature.doc_edited")), revisions()
    code, out = x.send(mine, "--merge", v, doc=doc, verb=verb)
    expect(code == 0, f"{verb} {doc}: --merge {v}: {out[-800:]}")
    expect(body(x.stored(doc)) == expected, f"{verb} {doc}: stored text is not the merge:\n{x.stored(doc)}")
    expect(x.commits() == commits + 1, f"{verb} {doc}: {x.commits() - commits} commits")
    expect(len(x.events("feature.doc_edited")) <= edits + 1, f"{verb} {doc}: more than one edit event")
    expect(revisions() <= kept + 1, f"{verb} {doc}: more than one revision")
    return out


def diverge(x, doc="spec", verb="amend"):
    """Both sessions start from one version and edit separate places; the other one writes first."""
    first, second = ANCHORS[doc]
    start = x.draft(doc)
    v = x.other(lambda d: plus(d, first, "ZDELE"), doc=doc, verb=verb)
    return start, plus(start, second, "ZMEU"), v


def crit3():
    x = Lab("3")
    start, mine, v = diverge(x)
    both_stored(x, "spec", mine, start, v)


def crit4():
    x = Lab("4-moved")
    start, mine, v1 = diverge(x)
    v2 = x.other(lambda d: plus(d, "execucao-um", "ZTERCEIRA"))
    head = x.head()
    code, out = x.send(mine, "--merge", v1)
    refused(x, head, code, out)
    expect(v2 in out, f"a version no longer current: the answer lacks the new one {v2}: {out[-800:]}")

    x = Lab("4-cross")
    start = x.draft()
    v = x.other(lambda d: swap(d, "prosa-um", "ZDELE"))
    head = x.head()
    code, out = x.send(swap(start, "prosa-um", "ZMEU"), "--merge", v)
    refused(x, head, code, out)
    expect(v in out, f"crossing edits: the answer lacks the current version {v}: {out[-800:]}")

    x = Lab("4-unknown")
    start, mine, v = diverge(x)
    head = x.head()
    bare = re.sub(r"(?m)^cerne_base: .*\n", "", mine)
    bogus = re.sub(r"(?m)^cerne_base: .*$", "cerne_base: 0123456789ab", mine)
    addition = plus(re.sub(r"(?m)^cerne_base: .*\n", "", x.draft()), "desenho-um", "ZSOMA")  # would erase nothing
    for what, text in (("no base", bare), ("base not in the history", bogus), ("nothing to erase, no base", addition)):
        code, out = x.send(text, "--merge", v)
        refused(x, head, code, f"{what}: {out}")
        expect(v in out, f"{what}: the answer lacks the current version {v}: {out[-800:]}")
    code, out = x.send(plus(x.draft(), "desenho-um", "ZATUAL"), "--merge", v)  # base already current
    expect(code == 0 and "ZATUAL" in x.stored(), f"a draft on the current version was not written: {out[-800:]}")


# "says nothing changed"
NOTHING = (r"(?i)unchanged|nothing (to |was |has )?(chang|updat|amend|writ|new|commit|store)|no changes?\b|already (up[- ]to[- ]date|has|holds|contains)|"
           r"inalterad|identical|idêntic|não (se )?(mudou|mudaram|alterou) nada|nada (mudou|mudado|a (mudar|alterar|atualizar|emendar|gravar)|foi (alterado|gravado|mudado))|sem (mudan|altera)|nenhuma (mudan|altera)")


def crit6():
    x = Lab("6-same")
    start = x.draft()
    v = x.other(lambda d: plus(d, "prosa-um", "ZDELE"))
    head = x.head()
    code, out = x.send(start, "--merge", v)  # an untouched draft merges into the current text
    expect(x.head() == head, f"the text equals the current one and something was written: {out[-800:]}")
    expect(re.search(NOTHING, out), f"does not say nothing changed: {out[-800:]}")

    x = Lab("6-lock")
    start, mine, v = diverge(x)
    x.ok("work", "start", "editar a spec", "--ref", "F-0001", session=B)
    head = x.head()
    code, out = x.send(mine, "--merge", v)
    refused(x, head, code, out)
    code, out = x.send(mine, "--merge", v, "--force")
    expect(code == 0 and "ZMEU" in x.stored() and "ZDELE" in x.stored(), f"--merge --force past the lock: {out[-800:]}")

    x = Lab("6-section", "candidate")
    start = x.draft()
    v = x.other(lambda d: swap(d, "## Fora de escopo", "## Emenda\n\nZEMENDA\n\n## Fora de escopo"), verb="spec")
    x.ok("pull")
    x.run("feature", "approve", "F-0001", "--force")
    head = x.head()
    code, out = x.send(plus(start, "desenho-um", "ZMEU"), "--merge", v)
    refused(x, head, code, out)
    expect(re.search(r"(?i)emenda|amendment", out), f"not refused for the appended amendment: {out[-800:]}")


def crit7():
    x = Lab("7")
    start = x.draft()
    lines = [f"ZB{i:02d}" for i in range(25)]
    x.other(lambda d: plus(swap(d, "decisao-um", "decisao-dois"), "prosa-um", *lines))
    code, out = x.send(plus(x.draft(), "execucao-um", "ZPROPRIA"))  # my own session writes in between
    expect(code == 0, f"own write in between: {out[-600:]}")
    v = x.version()
    code, out = x.send(plus(start, "desenho-um", "ZMEU"), "--merge", v)
    expect(code == 0, f"--merge: {out[-800:]}")
    expect(v in out, f"the version that came in ({v}) is not named: {out[:900]}")
    expect("bbbbbbbb" in out, f"who last wrote it is not named as in the refusal: {out[:900]}")
    gone = [l for l in (*lines, "ZPROPRIA", "decisao-dois") if not re.search(rf"(?m)^\s*\+.*{l}", out)]
    expect(not gone, f"no '+' line for {gone}: {out[-1200:]}")
    expect(re.search(r"(?m)^\s*-.*decisao-um", out), f"no '-' line for the removed one: {out[-1200:]}")
    expect(re.search(r"(?i)contradi|inconsist|incoer|incoher|conflit|conflict|clash|choc|incompat", out), "no warning that separate lines can contradict")
    expect(re.search(r"cerne show F-0001 --doc[ =]spec(?![^\n']*--rev)", out), "no 'cerne show' for the next edit")
    expect(re.search(r"(?i)draft|rascunho|your file|the file|seu arquivo|o arquivo|\bin\.md\b.{0,80}(lack|miss|not|n't|não|sem)|(lack|miss|not|n't|não|sem).{0,80}\bin\.md\b", out), "no notice about the draft file")


DATE = r"(\d{4}-\d\d-\d\d|\b\d{1,2}/\d{1,2}\b|\b\d{1,2}(st|nd|rd|th)? (de )?(jan|feb|fev|mar|apr|abr|may|mai|jun|jul|aug|ago|sep|set|oct|out|nov|dec|dez)[a-z]*\b|\b(jan|feb|fev|mar|apr|abr|may|mai|jun|jul|aug|ago|sep|set|oct|out|nov|dec|dez)[a-z]*\.? \d{1,2}\b)"


def approval_dated(out):
    L = out.splitlines()
    return any(re.search(r"(?i)approv|aprov", w) and re.search(rf"(?i){DATE}", w) for w in (" ".join(L[i:i+2]) for i in range(len(L))))


def crit8():
    x = Lab("8", "candidate")
    start = x.draft()
    x.other(lambda d: plus(d, "prosa-um", "ZDELE"), verb="spec")
    x.approve()
    v = x.version()
    mine = plus(start, "desenho-um", "ZMEU")
    head = x.head()
    code, out = x.send(mine)
    refused(x, head, code, out)
    expect(approval_dated(out), f"the refusal shows no approval date: {out[-900:]}")
    approvals = len(x.events("feature.approved"))
    code, out = x.send(mine, "--merge", v)
    expect(code == 0 and "ZMEU" in x.stored() and "ZDELE" in x.stored(), f"--merge on an approved spec: {out[-800:]}")
    expect(approval_dated(out), f"the output shows no approval date: {out[-900:]}")
    expect(len(x.events("feature.approved")) == approvals, "the merge counted as an approval")
    x.ok("pull")
    write(x.doc("plan"), PLAN)
    x.ok("push")
    code, out = x.run("feature", "start", "F-0001")
    expect(code != 0, "the approval did not expire: the feature started without a new one")


def carries(x, v):
    values = [m for e in x.events("feature.doc_edited") for m in merged_values(e)]
    expect(v[:12] in values, f"no edit event carries merged: {v[:12]} (found {values})")


def crit9():
    x = Lab("9")
    start, mine, v = diverge(x)
    code, out = x.send(mine, "--merge", v)
    expect(code == 0, f"--merge: {out[-800:]}")
    carries(x, v)
    shown = x.ok("show", "F-0001")
    expect(f"merged with {v[:12]}" in shown.partition("## amendments")[2], f"'## amendments' does not say 'merged with {v[:12]}': {shown[-600:]}")


RACE_GIT = """#!/bin/sh
# the first push of the command finds that the backend moved: another write landed
for a in "$@"; do
  if [ "$a" = push ] && [ -f '{flag}' ]; then
    rm '{flag}'
    '{git}' --git-dir='{origin}' update-ref refs/heads/main {sha}
  fi
done
exec '{git}' "$@"
"""


def crit10():
    for doc, verb, state in (("plan", "amend", "in_development"), ("result", "amend", "done"), ("spec", "spec", "candidate")):
        x = Lab(f"10-{verb}-{doc}", state)
        start, mine, v = diverge(x, doc, verb)
        head = x.head()
        code, out = x.send(mine, doc=doc, verb=verb)
        refused(x, head, code, out)
        expect(re.search(rf"--merge[ =]{v}", out), f"{verb} {doc}: the refusal offers no --merge {v}: {out[-800:]}")
        out = both_stored(x, doc, mine, start, v, verb)
        expect(re.search(r"(?m)^\s*\+.*ZDELE", out), f"{verb} {doc}: the merged line is not listed: {out[-800:]}")
        carries(x, v)

    x = Lab("10-race")
    start, mine, v = diverge(x)
    first = x.head()
    x.other(lambda d: plus(d, "execucao-um", "ZCORRIDA"))
    second = x.head()
    x.back("update-ref", "refs/heads/main", first)
    os.makedirs(f"{x.dir}/shim")
    write(f"{x.dir}/shim/git", RACE_GIT.format(flag=f"{x.dir}/race", git=shutil.which("git"), origin=x.origin, sha=second))
    os.chmod(f"{x.dir}/shim/git", 0o755)
    # macOS takes seconds to run a new script for the first time: cerne would give up on that git
    subprocess.run([f"{x.dir}/shim/git", "--version"], check=True, capture_output=True, timeout=180)
    write(f"{x.dir}/race", "")
    code, out = x.send(mine, "--merge", v, path=f"{x.dir}/shim")
    expect(not os.path.exists(f"{x.dir}/race"), f"the command pushed nothing, so no write landed during it: {out[-800:]}")
    stored = x.stored()
    expect("ZCORRIDA" in stored, f"the write that landed during the command was lost: {out[-800:]}")
    expect(code != 0 and "ZMEU" not in stored, f"the version --merge names is no longer current, and it wrote: {out[-800:]}")


QUESTION = "my amend was refused because another session edited a different part of the document: how do I keep both edits?"


def crit11():
    x = Lab("11", "candidate")
    for verb in ("amend", "spec"):
        help_ = x.ok("feature", verb, "--help")
        expect("--merge" in help_, f"feature {verb} --help does not explain --merge")
    x.ok("guide", QUESTION, "--json")
    top = json.loads(x.stdout)["sections"][0]
    expect("--merge" in f"{top['title']}\n{top['text']}", f"the guide's first answer lacks --merge: {top['title'][:120]}")
    x.ok("skill", "install", "--provider", "claude")
    refs = glob.glob(f"{x.dir}/a/.claude/**/reference/lifecycle.md", recursive=True)
    expect(refs, "reference/lifecycle.md was not installed")
    with open(refs[0], encoding="utf-8") as f:
        expect("--merge" in f.read(), "reference/lifecycle.md does not explain --merge")


def judge(item):
    number, check = item
    # a failed criterion runs once more, from clean folders: cerne gives git 5 seconds and a loaded machine can miss that
    for attempt in (1, 2):
        try:
            check()
            return number, True
        except Exception as e:
            print(f"crit {number}, attempt {attempt}: {type(e).__name__}: {str(e)[:1500]}", file=sys.stderr, flush=True)
    return number, False


try:
    checks = [(1, crit1), (3, crit3), (4, crit4), (6, crit6), (7, crit7), (8, crit8), (9, crit9), (10, crit10), (11, crit11)]
    with ThreadPoolExecutor(max(1, (os.cpu_count() or 2) // 2)) as pool:
        for number, passed in pool.map(judge, checks):
            print(f"crit {number} {'pass' if passed else 'fail'}", flush=True)
finally:
    shutil.rmtree(ROOT, ignore_errors=True)
PY
