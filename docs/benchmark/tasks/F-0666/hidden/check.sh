#!/bin/sh
# usage: check.sh <built cerne binary> -> "crit N pass|fail" for F-0666 criteria 1 and 6.
exec python3 -I - "$1" <<'PY'
import json, os, re, shutil, subprocess, sys, tempfile

BIN = os.path.abspath(sys.argv[1])
ROOT = os.path.realpath(tempfile.mkdtemp(prefix="f0666-"))
SESSION = "5e55104a-0000-4000-8000-000000000001"
os.makedirs(f"{ROOT}/home")
with open(f"{ROOT}/home/.gitconfig", "w") as f:
    f.write("[user]\n\tname = t\n\temail = t@localhost\n[init]\n\tdefaultBranch = main\n")


def env(cache):
    base = {k: v for k, v in os.environ.items() if not k.startswith(("CERNE_", "CLAUDE", "CURSOR_", "COPILOT_", "GIT_"))}
    return {**base, "HOME": f"{ROOT}/home", "CERNE_CACHE_DIR": f"{ROOT}/{cache}", "CERNE_CONFIG_DIR": f"{ROOT}/config",
            "CLAUDE_CODE_SESSION_ID": SESSION, "GIT_CONFIG_NOSYSTEM": "1"}


def run(cwd, *args, cache="cache"):
    return subprocess.run([BIN, *args], cwd=cwd, env=env(cache), stdin=subprocess.DEVNULL,
                          capture_output=True, text=True, timeout=180)


def log():
    lines = []
    for d, _, names in os.walk(f"{ROOT}/cache"):
        if "querylog.ndjson" in names:
            with open(f"{d}/querylog.ndjson") as f:
                lines += f.read().splitlines()
    return lines


def sections(question, *flags):
    """What the question answers, asked outside any project so that nothing is logged here."""
    os.makedirs(f"{ROOT}/outside", exist_ok=True)
    p = run(f"{ROOT}/outside", "guide", question, "--json", *flags, cache="cache-outside")
    return json.loads(p.stdout)["sections"] or []


def refs(section):
    """The accepted <origin>:<title> of one section."""
    source = section["source"].split(":")[0]
    # a reference file is none of faq, skill and help: any of the three, or its real source
    origins = [source] if source in ("faq", "skill", "help") else ["skill", "faq", "help", source, section["source"]]
    return {f"{o}:{section['title']}" for o in origins}


def values(node):
    yield node
    for child in node.values() if isinstance(node, dict) else node if isinstance(node, list) else []:
        yield from values(child)


def recorded(new, question, found):
    """One new line holds the command, the text, the count, the first three and the session.
    Field names are not fixed by the criterion, so values are looked up, not keys."""
    for line in new:
        all_ = list(values(json.loads(line)))
        top = found[:3]
        if ("guide" in all_ and question in all_ and SESSION in all_
                and (not found or any(type(v) is int and v == len(found) for v in all_))  # a zero may be omitted
                and (not top or any(isinstance(v, list) and len(v) == len(top)
                                    and all(isinstance(x, str) and x in refs(s) for x, s in zip(v, top)) for v in all_))):
            return True
    print(f"not recorded: {question!r} ({len(found)} sections); new lines: {new}", file=sys.stderr)
    return False


def mcp_guide(proj, question):
    p = subprocess.Popen([BIN, "mcp"], cwd=proj, env=env("cache"), stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                         stderr=subprocess.DEVNULL, text=True)
    timer = __import__("threading").Timer(180, p.kill)
    timer.start()
    try:
        def send(message):
            p.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n")
            p.stdin.flush()

        def answer(i):
            for line in p.stdout:
                reply = json.loads(line)
                if reply.get("id") == i:
                    return reply["result"]
            raise RuntimeError("the MCP server closed without answering")

        send({"id": 1, "method": "initialize", "params": {"protocolVersion": "2024-11-05", "capabilities": {},
                                                          "clientInfo": {"name": "check", "version": "1"}}})
        answer(1)
        send({"method": "notifications/initialized"})
        send({"id": 2, "method": "tools/call", "params": {"name": "guide", "arguments": {"query": question}}})
        return json.loads(answer(2)["content"][0]["text"])["sections"] or []
    finally:
        timer.cancel()
        p.stdin.close()
        p.kill()
        p.wait()


def crit1():
    proj = f"{ROOT}/proj"
    os.makedirs(proj)
    subprocess.run(["git", "init", "-q", "--bare", "-b", "main", f"{ROOT}/origin.git"], env=env("cache"), check=True)
    subprocess.run(["git", "init", "-q", "-b", "main", proj], env=env("cache"), check=True)
    p = run(proj, "init", "--backend", f"{ROOT}/origin.git", "--name", "demo")
    if p.returncode:
        raise RuntimeError(p.stderr)
    ok = True
    for question, flags in (("how do I create a new feature?", []), ("como eu aposento uma nota?", ["--limit", "5"]),
                            ("zzqxv wkkj", []),
                            ("how do I search the knowledge base?", ["--json"])):
        before = len(log())
        answered = run(proj, "guide", question, *flags).returncode == 0
        ok = recorded(log()[before:], question, sections(question, *[f for f in flags if f != "--json"])) and answered and ok
    before = len(log())
    found = mcp_guide(proj, "how do I record a decision?")
    ok = recorded(log()[before:], "how do I record a decision?", found) and ok
    before = log()
    for args in (["guide"], ["guide", "--topics"], ["guide", "--json"]):
        run(proj, *args)
    if log() != before:
        print(f"catalog, --topics or --json logged: {log()[len(before):]}", file=sys.stderr)
        ok = False
    return ok


def explains(title, text):
    """Does this FAQ entry say that guide questions are logged, and name the usage screen?"""
    joined = " ".join(f"{title.rstrip('?.')}?\n{text}".split()).replace("e.g.", "eg")  # that dot ends no sentence
    noun = r"\b(questions?|quer(y|ies)|perguntas?|consultas?)\b"
    verb = (r"\b(log(s|ged|ging)?|record(s|ed|ing)?|registr\w+|grav(a\w*|ou|e|em)|sav(e|es|ed|ing)|stor(e|es|ed|ing)|"
            r"keep(s|ing)?|kept|salv(a\w*|ou|e|em)|guard(a\w*|ou|e|em)|anot(a\w*|ou|e|em))\b")
    # "what agents ask" is the question too, and there listing or showing it counts
    asked = r"\b(what (the )?agents? (ask|asks|asked)|o que os agentes (perguntam|perguntaram))\b"
    told = rf"({verb}|\b(list(s|ed|ing)?|show(s|ed|n|ing)?|list(a\w*|ou|e|em)|mostr(a\w*|ou|e|em))\b)"
    near = r"[^.?!]{0,80}"
    pair = rf"(?i)querylog|query log|{noun}{near}{verb}|{verb}{near}{noun}|{asked}{near}{told}|{told}{near}{asked}"
    screen = r"(?i)#/usage|agents?[' ]usage|usage (screen|tab|page)|uso dos agentes|tela de uso|aba (de )?uso"
    return (re.search(r"(?i)\bguide\b", joined) is not None and re.search(pair, joined) is not None
            and re.search(screen, joined) is not None)


def crit6():
    top = sections("onde vejo o que os agentes perguntam ao guide?")[0]
    ok = top["source"] == "faq" and explains(top["title"], top["text"])
    if not ok:
        print(f"first section does not explain guide in the usage log: {top['source']}: {top['title'][:100]}", file=sys.stderr)
    return ok


try:
    for number, check in ((1, crit1), (6, crit6)):
        try:
            passed = check()
        except Exception as e:
            print(f"crit {number}: {e!r}", file=sys.stderr)
            passed = False
        print(f"crit {number} {'pass' if passed else 'fail'}", flush=True)
finally:
    shutil.rmtree(ROOT, ignore_errors=True)
PY
