#!/bin/sh
# usage: check.sh <built cerne binary> -> "crit N pass|fail" for F-0610 criteria 1 to 9.
exec python3 -I - "$1" <<'PY'
import glob, json, os, re, shutil, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor

BIN = os.path.abspath(sys.argv[1])
ROOT = os.path.realpath(tempfile.mkdtemp(prefix="f0610-"))
NOT_SENT = "the line is in .docs/ but was not sent: run 'cerne push'"
TAIL = "run 'cerne push' to send it"
ROUND = r"(Rodada|Round) 1\b"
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
SPEC = """---
cerne_id: F-0001
---

# Alpha

## Problema

prosa

## Objetivo e critérios de aceitação

1. QUANDO x O SISTEMA DEVE y. (manual verification)

## Decisões do design

d

## Desenho

d

## Verificação

Barra: a barra nomeada

- Pergunta ao juiz: qual é melhor?

## Execução recomendada (agente)

d

## Fora de escopo

nada
"""
PLAN = "---\ncerne_id: F-0001\n---\n\n# Plano\n\n## Estratégia\n\numa mudanca pequena e direta.\n\n## Passos\n\n- [ ] passo um\n"


def expect(cond, what):
    if not cond:
        raise AssertionError(what)


def read(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def write(path, text):
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)


class Lab:
    """A project (side "a", who records) and, once asked, a second machine's copy ("b")."""

    def __init__(self, name):
        self.dir = f"{ROOT}/{name}"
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
        write(self.doc("result"), RESULT)
        self.ok("push")

    def implement(self):
        """Takes the feature through its own gates up to implemented."""
        self.ok("feature", "retag", "F-0001", "--facet", "code", "--component", "x")
        self.ok("feature", "approve", "F-0001")
        self.ok("pull")
        write(self.doc("plan"), PLAN)
        self.ok("push")
        self.ok("feature", "start", "F-0001")
        self.ok("feature", "complete", "F-0001")
        self.ok("pull")

    def env(self, side):
        base = {k: v for k, v in os.environ.items() if not k.startswith(("CERNE_", "CLAUDE", "CURSOR_", "COPILOT_", "GIT_"))}
        return {**base, "HOME": f"{self.dir}/home", "CERNE_CACHE_DIR": f"{self.dir}/cache-{side}",
                "CERNE_CONFIG_DIR": f"{self.dir}/config-{side}",
                "GIT_CONFIG_NOSYSTEM": "1"}

    def git(self, *args):
        return subprocess.run(["git", *args], env=self.env("a"), check=True, capture_output=True, text=True, timeout=180).stdout

    def run(self, *args, side="a"):
        p = subprocess.run([BIN, *args], cwd=f"{self.dir}/{side}", env=self.env(side), stdin=subprocess.DEVNULL,
                           capture_output=True, text=True, timeout=180)
        return p.returncode, p.stdout + p.stderr

    def ok(self, *args, side="a"):
        code, out = self.run(*args, side=side)
        expect(code == 0, f"{args}: {out[-600:]}")
        return out

    def doc(self, name, side="a"):
        return glob.glob(f"{self.dir}/{side}/.docs/current/features/F-0001-*")[0] + f"/{name}.md"

    def text(self, name="result", side="a"):
        return read(self.doc(name, side))

    def origin_text(self, name="result"):
        return self.git("--git-dir", self.origin, "show", f"HEAD:content/features/F-0001/{name}.md")

    def edit(self, name, old, new, side="a"):
        before = self.text(name, side)
        expect(old in before, f"{name}.md of {side} lacks {old!r}")
        write(self.doc(name, side), before.replace(old, new))

    def second(self):
        shutil.copytree(f"{self.dir}/a", f"{self.dir}/b", ignore=shutil.ignore_patterns(".docs"))
        self.ok("pull", side="b")

    def remote(self, name, old, new):
        """Another machine edits a document and sends it."""
        if not os.path.isdir(f"{self.dir}/b"):
            self.second()
        self.edit(name, old, new, side="b")
        self.ok("push", side="b")

    def pack(self, side="a"):
        """Builds the judge folder, which opens a pack in the backend; side "b" leaves "a"'s clone stale."""
        if side == "b" and not os.path.isdir(f"{self.dir}/b"):
            self.second()
        for n in ("ours", "bar"):
            write(f"{self.dir}/{n}.txt", f"{n}\n")
        self.ok("gauntlet", "judge-pack", "F-0001", "--ours", f"{self.dir}/ours.txt", "--bar", f"{self.dir}/bar.txt",
                "--out", f"{self.dir}/judge", side=side)

    def record(self, mode, *more, marker="ZCRITICA"):
        """mode: critic, verdict (side given) or pack (side read from the open pack)."""
        if mode == "critic":
            args = ["--critic", f"{marker} 1 achado corrigido"]
        else:
            write(f"{self.dir}/verdict.txt", '"B grava."\nVEREDITO: B\n')
            args = ["--verdict", f"{self.dir}/verdict.txt"] + (["--ours", "A"] if mode == "verdict" else [])
        return self.run("gauntlet", "record", "F-0001", *args, *more)


def has_line(mode, text, marker="ZCRITICA"):
    return marker in text if mode == "critic" else re.search(ROUND, text) is not None


def crit1():
    for mode in ("verdict", "critic"):
        x = Lab(f"1-{mode}")
        x.remote("result", "entrega-base", "ZDEV")
        x.remote("spec", "prosa", "ZSPEC")
        code, out = x.record(mode)
        expect("ZDEV" in x.text() and has_line(mode, x.text()), f"{mode}: line not on the pulled result: {out}")
        expect("ZSPEC" in x.text("spec"), f"{mode}: not the pull of cerne pull, the spec is stale")
    x = Lab("1-pack")
    x.pack(side="b")
    code, out = x.record("pack")
    expect(has_line("pack", x.text()), f"the pack opened elsewhere was not seen: {out}")
    x = Lab("1-order")
    x.remote("spec", "prosa", "ZSPEC")
    code, out = x.run("gauntlet", "record", "F-0001", "--verdict", f"{x.dir}/missing.txt", "--ours", "A")
    expect(code != 0 and "ZSPEC" not in x.text("spec"), f"pulled before reading the verdict file: {out}")


def stopped(x, mode, code, out):
    expect(code != 0 and "nothing recorded" in out, f"did not stop with 'nothing recorded' ({code}): {out}")
    expect(not has_line(mode, x.text()), "the line was written")


def reruns_with_pack(x):
    code, out = x.record("pack")
    expect(has_line("pack", x.text()), f"the pack did not stay open: {out}")


def crit2():
    x = Lab("2-conflict")
    x.pack()
    x.remote("result", "entrega-base", "ZREMOTO")
    x.edit("result", "entrega-base", "ZLOCAL")
    stopped(x, "pack", *x.record("pack"))
    shutil.rmtree(f"{x.dir}/a/.docs")  # the conflict is resolved: a fresh copy of the backend's documents
    x.ok("pull")
    reruns_with_pack(x)

    x = Lab("2-other")
    x.remote("spec", "prosa", "ZREMOTO")
    x.edit("spec", "prosa", "ZLOCAL")
    stopped(x, "critic", *x.record("critic"))

    x = Lab("2-offline")
    x.pack()
    x.ok("pull")
    os.rename(x.origin, x.origin + ".off")
    code, out = x.record("pack")
    stopped(x, "pack", code, out)
    _, pull = x.run("pull")
    errors = [l[len("Error: "):] for l in pull.splitlines() if l.startswith("Error: ")]
    expect(errors and errors[-1] in out, f"the pull's error is missing: {errors} not in {out}")
    os.rename(x.origin + ".off", x.origin)
    reruns_with_pack(x)


def crit3():
    for mode in ("critic", "verdict"):
        x = Lab(f"3-{mode}")
        x.remote("result", "entrega-base", "ZDEV")
        x.edit("result", "mudanca-base", "ZMEU")
        code, out = x.record(mode)
        text = x.text()
        expect("ZDEV" in text and "ZMEU" in text and has_line(mode, text), f"{mode}: an edit or the line is missing: {out}")


def crit4():
    for mode in ("critic", "verdict"):
        x = Lab(f"4-{mode}")
        x.edit("spec", "prosa", "ZRASCUNHO")
        spec = x.text("spec")
        code, out = x.record(mode)
        expect(has_line(mode, x.origin_text()), f"{mode}: the result did not reach the backend: {out}")
        expect(x.text("spec") == spec, f"{mode}: the other local edit changed")
        expect("ZRASCUNHO" not in x.origin_text("spec"), f"{mode}: another document was sent")


def crit5():
    for mode, reason in (("critic", "Gauntlet critic findings recorded"), ("verdict", "Gauntlet round 1 recorded")):
        x = Lab(f"5-{mode}")
        x.implement()
        code, out = x.record(mode)
        expect(code == 0, f"{mode}: {out}")
        expect(has_line(mode, x.origin_text()), f"{mode}: the result did not reach the backend: {out}")
        expect(reason in x.git("--git-dir", x.origin, "log", "-p", "--all"), f"{mode}: no {reason!r} in the backend")


def crit6():
    for mode in ("pack", "critic"):
        x = Lab(f"6-{mode}")
        if mode == "pack":
            x.pack()
        hook = f"{x.origin}/hooks/pre-receive"  # refuses only a push that changes a result
        os.makedirs(os.path.dirname(hook), exist_ok=True)
        write(hook, "#!/bin/sh\nwhile read o n r; do git diff --name-only $o $n | grep -q 'result\\.md$' && exit 1; done\nexit 0\n")
        os.chmod(hook, 0o755)
        code, out = x.record(mode)
        expect(code != 0 and NOT_SENT in out, f"{mode}: ({code}) {out}")
        expect(has_line(mode, x.text()), f"{mode}: the line is not in .docs/")
        if mode == "pack":
            code, out = x.record("pack")  # a closed pack leaves nothing to read the side from
            expect(code != 0 and not re.search(r"(Rodada|Round) 2\b", x.text()), f"the pack stayed open: {out}")


def crit7():
    x = Lab("7-pack")
    x.pack()
    code, out = x.record("pack")
    expect(code == 0 and re.search(r"cerne: recorded round 1\b.* in F-0001 result and sent it", out), out)
    expect(TAIL not in out, out)
    expect(re.search(r"(?m)^cerne: ours was [AB], from the judge pack of ", out), f"the 'ours was' line is missing: {out}")
    x = Lab("7-critic")
    code, out = x.record("critic")
    expect(code == 0 and "cerne: recorded critic findings in F-0001 result and sent it" in out and TAIL not in out, out)


def crit8():
    for mode in ("critic", "verdict"):
        x = Lab(f"8-{mode}")
        x.remote("result", "entrega-base", "ZDEV")
        x.remote("spec", "prosa", "ZSPEC")
        sent = x.origin_text()
        code, out = x.record(mode, "--no-push")
        expect(code == 0 and f"in F-0001 result; {TAIL}" in out, f"{mode}: {out}")
        expect(has_line(mode, x.text()), f"{mode}: the line is not in .docs/")
        expect("ZDEV" not in x.text() and "ZSPEC" not in x.text("spec"), f"{mode}: it pulled")
        expect(x.origin_text() == sent, f"{mode}: it sent")
    x = Lab("8-pack")
    x.pack()
    sent = x.origin_text()
    code, out = x.record("pack", "--no-push")
    expect(code == 0 and f"in F-0001 result; {TAIL}" in out, out)
    expect(re.search(r"(?m)^cerne: ours was [AB], from the judge pack of ", out), f"the 'ours was' line is missing: {out}")
    expect(has_line("pack", x.text()), "with a pack: the line is not in .docs/")
    expect(x.origin_text() == sent, "with a pack: it sent the result")
    code, out = x.record("pack", "--no-push")  # a closed pack leaves nothing to read the side from
    expect(code != 0 and not re.search(r"(Rodada|Round) 2\b", x.text()), f"the pack stayed open: {out}")


# what the FAQ entry has to say, each in English or Portuguese
SAYS = {
    "record": r"\brecord",
    "--no-push": r"--no-push",
    "pull": r"\b(pull|pux)",
    "conflict": r"\b(conflict|conflit)",
    "send": r"\b(send|sends|sent|push|envi)",
    "result": r"\bresult",
    "only the result": (r"\b(only|just|alone|sole|solely|nothing else|no other|nothing but|apenas|somente|só|nada além|"
                        r"nenhum outro|único|exclusively|exclusivamente|mais nada)\b|\bdemais\b[^.]{0,60}\bnão (vão|vai|são enviad|é enviad)|\b(other|outr)\w*\b[^.]{0,60}\b(stay|remain|are left|is left|not sent|"
                        r"ficam?|permanecem?|continuam?)\b"),
}


def missing(title, text):
    joined = " ".join(f"{title}\n{text}".split()).lower()
    return [what for what, pattern in SAYS.items() if not re.search(pattern, joined)]


def still_says(reference):
    """The sentences of the paragraphs on gauntlet record that still send the reader to push by hand."""
    about = [p for p in reference.split("\n\n") if "gauntlet record" in " ".join(p.split())]
    expect(about, "the reference no longer tells about gauntlet record")
    return [sentence for paragraph in about for sentence in re.split(r"(?<=\.)\s+", " ".join(paragraph.split()))
            if re.search(r"(?i)(then( run)?|afterwards run|e depois) `cerne push`", sentence) and "--no-push" not in sentence
            and not re.search(r"(?i)\b(fail(s|ed|ure)?|falha\w*)\b", sentence)  # pushing after a failed send is right
            and not re.search(r"(?<!-)\bcritic\b", sentence)]  # the critic command keeps its push


def crit9():
    x = Lab("9")
    question = "do I still need to pull before recording the judge's round and push after?"
    top = json.loads(x.ok("guide", question, "--json"))["sections"][0]
    expect(top["source"] == "faq", f"first section is not a FAQ entry: {top['source']}")
    expect(not missing(top["title"], top["text"]), f"the first section lacks {missing(top['title'], top['text'])}: {top['title'][:100]}")
    help_ = x.ok("gauntlet", "record", "--help")
    expect("--no-push" in help_ and re.search(r"(?i)\b(pull|pux)", help_), f"the help did not change: {help_}")
    x.ok("skill", "install", "--provider", "claude")
    refs = glob.glob(f"{x.dir}/a/.claude/**/reference/gauntlet.md", recursive=True)
    expect(refs, "reference/gauntlet.md was not installed")
    for path in refs:
        expect(not still_says(read(path)), f"still says: {still_says(read(path))}")


def judge(item):
    number, check = item
    try:
        check()
        return number, True
    except Exception as e:
        print(f"crit {number}: {type(e).__name__}: {str(e)[:700]}", file=sys.stderr, flush=True)
        return number, False


try:
    checks = [crit1, crit2, crit3, crit4, crit5, crit6, crit7, crit8, crit9]
    with ThreadPoolExecutor(max(1, (os.cpu_count() or 2) // 2)) as pool:
        for number, passed in pool.map(judge, enumerate(checks, 1)):
            print(f"crit {number} {'pass' if passed else 'fail'}", flush=True)
finally:
    shutil.rmtree(ROOT, ignore_errors=True)
PY
