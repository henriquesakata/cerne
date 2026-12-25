#!/bin/sh
# usage: check.sh <built cerne binary> -> "crit N pass|fail" for F-0569 criteria 1, 2 and 4 to 8.
exec python3 -I - "$1" <<'PY'
import glob, json, os, re, shutil, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor

BIN = os.path.abspath(sys.argv[1])
ROOT = os.path.realpath(tempfile.mkdtemp(prefix="f0569-"))
SESSION = "dddddddd-1111-4000-8000-000000000009"
SPEC = """---
cerne_id: %s
---

# %s

**Nível:** leve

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
RESULT = """---
cerne_id: F-0001
---

# Alpha

## Resultado

entrega

## Aceitação

critério 1 → verificado à mão.

## O que mudou

mudanca

## Débitos e follow-ups

nenhum

## Aprendizados e desvios

nenhum

## Gauntlet

Barra: a barra nomeada
"""
TEAM = {"hooks": {"PreToolUse": [{"matcher": "Execute", "hooks": [{"type": "command", "command": "echo team-guard"}]}],
                  "Stop": [{"hooks": [{"type": "command", "command": "echo team-stop"}]}]}}
OTHER = {"mcpServers": {"team": {"command": "team-mcp", "args": ["serve"]}}}


def expect(cond, what):
    if not cond:
        raise AssertionError(what)


def read(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def write(path, text):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)


class Lab:
    """A project "p" with a local bare backend, its own HOME and cache."""

    def __init__(self, name, path=()):
        self.dir = tempfile.mkdtemp(prefix=f"{name}-", dir=ROOT)
        self.p = f"{self.dir}/p"
        os.makedirs(self.p)
        write(f"{self.dir}/home/.gitconfig", "[user]\n\tname = t\n\temail = t@localhost\n[init]\n\tdefaultBranch = main\n")
        os.makedirs(f"{self.dir}/bin")
        os.symlink(BIN, f"{self.dir}/bin/cerne")  # the installed hooks call "cerne"
        os.symlink(shutil.which("git"), f"{self.dir}/bin/git")
        # no agent CLI of this machine on PATH: only what a case puts there
        self.path = os.pathsep.join([*path, f"{self.dir}/bin", "/usr/bin", "/bin"])
        origin = f"{self.dir}/origin.git"
        self.git("init", "-q", "--bare", "-b", "main", origin)
        self.git("init", "-q", "-b", "main", self.p)
        self.init = self.ok("init", "--backend", origin, "--name", "demo", "--docs-language", "pt-BR")

    def env(self, **more):
        base = {k: v for k, v in os.environ.items() if not k.startswith(("CERNE_", "CLAUDE", "CURSOR_", "COPILOT_", "FACTORY_", "GIT_"))}
        return {**base, "PATH": self.path, "HOME": f"{self.dir}/home", "CERNE_CACHE_DIR": f"{self.dir}/cache",
                "CERNE_CONFIG_DIR": f"{self.dir}/config", "GIT_CONFIG_NOSYSTEM": "1", **more}

    def git(self, *args):
        subprocess.run(["git", *args], env=self.env(), check=True, capture_output=True, text=True, timeout=180)

    def sh(self, command, stdin="", **env):
        p = subprocess.run(["/bin/sh", "-c", command], cwd=self.p, env=self.env(**env), input=stdin,
                           capture_output=True, text=True, timeout=180)
        return p.returncode, p.stdout, p.stderr

    def run(self, *args, **env):
        p = subprocess.run([BIN, *args], cwd=self.p, env=self.env(**env), stdin=subprocess.DEVNULL,
                           capture_output=True, text=True, timeout=180)
        self.stdout = p.stdout
        return p.returncode, p.stdout + p.stderr

    def ok(self, *args):
        code, out = self.run(*args)
        expect(code == 0, f"{args}: {out[-600:]}")
        return out

    def droid(self, *more):
        return self.ok("hook", "install", "--provider", "droid", *more)

    def file(self, rel):
        return f"{self.p}/{rel}"

    def put(self, rel, data):
        write(self.file(rel), data if isinstance(data, str) else json.dumps(data, indent=2) + "\n")

    def load(self, rel):
        return json.loads(read(self.file(rel)))

    def tree(self):
        """Every file of the project the install could have written."""
        out = {}
        for dirpath, dirs, names in os.walk(self.p):
            dirs[:] = [d for d in dirs if d not in (".git", ".docs")]
            for n in names:
                with open(os.path.join(dirpath, n), "rb") as f:
                    out[os.path.relpath(os.path.join(dirpath, n), self.p)] = f.read()
        return out

    def hooks(self, *files):
        """(event, matcher, command, file) of each hook in effect: an event of a stronger file
        hides the same event of the weaker ones, as the request says."""
        out, taken = [], set()
        for name in files or ("settings.local.json", "hooks.json", "settings.json"):
            here = set()
            rel = f".factory/{name}"
            if not os.path.exists(self.file(rel)):
                continue
            try:
                data = self.load(rel)
            except ValueError:
                continue
            for table in (data, data.get("hooks")):
                for event, groups in (table if isinstance(table, dict) else {}).items():
                    if not isinstance(groups, list) or event in taken:
                        continue
                    here.add(event)
                    for group in groups:
                        if not isinstance(group, dict):
                            continue
                        for leaf in group.get("hooks") or [group]:
                            if isinstance(leaf, dict) and leaf.get("command"):
                                out.append((event, group.get("matcher") or "", leaf["command"], name))
            taken |= here
        return out

    def script(self, command):
        """The command with the text of the project scripts it runs."""
        text = command
        for name in re.findall(r"[\w.-]+\.(?:sh|py|js)\b", command):
            for path in glob.glob(f"{self.p}/**/{name}", recursive=True) + glob.glob(f"{self.p}/.*/**/{name}", recursive=True):
                text += "\n" + read(path)
        return text


ALIASES = {"Execute": "Bash", "Create": "Write"}  # Droid takes Claude's names in a matcher


def matches(matcher, tool):
    if matcher in ("", "*"):
        return True
    try:
        return any(re.fullmatch(matcher, name) for name in (tool, ALIASES.get(tool, tool)))
    except re.error:
        return False


# event, what has to run there ('cerne hook <name>' or a script named after it), tools the matcher has to take
WIRED = [("SessionStart", "session-context", ()), ("UserPromptSubmit", "prompt-notes", ()),
         ("PreToolUse", "work-gate", ("Edit", "Create", "ApplyPatch")), ("PostToolUse", "bind-work", ("Execute",)),
         ("PostToolUse", "provenance", ("Execute",)), ("PostToolUse", "tool-notes", ("Execute",)),
         ("Stop", "stop-check|stop-closeout", ())]


def unwired(x):
    hooks = x.hooks()
    return [f"{event}:{what}" for event, what, tools in WIRED
            if not all(any(e == event and re.search(what, x.script(c)) and (t is None or matches(m, t)) for e, m, c, _ in hooks)
                       for t in tools or (None,))]


def payload(x, event, **more):
    return json.dumps({"session_id": SESSION, "hook_event_name": event, "cwd": x.p, "transcript_path": f"{x.dir}/t.jsonl", **more})


def start_session(x):
    """Runs the installed SessionStart hooks as Droid does; (their output, the env file)."""
    envfile = f"{x.dir}/droid.env"
    write(envfile, "")
    outs = []
    for event, matcher, command, _ in x.hooks():
        if event == "SessionStart":
            _, out, err = x.sh(command, payload(x, event, source="startup"), CLAUDE_ENV_FILE=envfile,
                               CLAUDE_PROJECT_DIR=x.p, FACTORY_PROJECT_DIR=x.p)
            outs.append(out)
    return "\n".join(outs), envfile


def kept(x, name):
    mine = [(e, c) for e, _, c, _ in x.hooks()]
    expect(("PreToolUse", "echo team-guard") in mine and ("Stop", "echo team-stop") in mine,
           f"the team's hooks of .factory/{name} are not in effect after the install: {mine}")


NOT_INSTALLED = (r"(?i)skip|(\bnot|n't) (be(en)? )?(install|written|writ|add|wire|touch|chang|modif)|left .{0,30}(alone|as is|untouched)|untouched|"
                 r"pulad|ignorad|não .{0,30}(instal|grav|escrit|alter|toc|adicion|acrescent|inclu)|intocad")
BY_HAND = r"(?i)\badd\b|merge|paste|copy|by hand|manual|adicion|acrescent|inclu|cole\b|copie|mescl|à mão"


def told_to_add(out):
    """The output says, within three lines, that the hooks were not installed and go into hooks.json by hand."""
    L = out.splitlines()
    return any("hooks.json" in w and re.search(NOT_INSTALLED, w) and re.search(BY_HAND, w)
               for w in (" ".join(" ".join(L[i:i+3]).split()) for i in range(len(L))))


def crit1():
    x = Lab("1-named")
    out = x.droid()
    expect(not unwired(x), f"not wired: {unwired(x)}\n{out}")
    x.ok("work", "start", "conferir o quadro zboard")
    board, _ = start_session(x)
    expect("zboard" in board, f"the session start shows no board: {board[:500]}")

    x = Lab("1-detected")
    os.makedirs(x.file(".factory"))
    out = x.ok("hook", "install")
    expect(not unwired(x), f"with .factory/ and no --provider, not wired: {unwired(x)}\n{out}")

    x = Lab("1-team-settings")
    x.put(".factory/settings.json", TEAM)
    x.droid()
    kept(x, "settings.json")
    expect(not unwired(x), f"beside the team's settings.json, not wired: {unwired(x)}")

    x = Lab("1-team-hooks")
    x.put(".factory/hooks.json", TEAM)
    out = x.droid()
    kept(x, "hooks.json")
    expect(not unwired(x) or told_to_add(out),
           f"beside the team's hooks.json, neither in effect nor reported as not installed, to be added there: {unwired(x)}\n{out}")


def crit2():
    x = Lab("2")
    x.droid()
    x.ok("pull")
    for fid, title in (("F-0001", "Alpha"), ("F-0002", "Beta")):
        x.ok("feature", "new", title, "--context", "ctx")
        x.ok("pull")
        docs = glob.glob(x.file(f".docs/current/features/{fid}-*"))[0]
        write(f"{docs}/spec.md", SPEC % (fid, title))
        x.ok("push")
        x.ok("feature", "retag", fid, "--facet", "code", "--component", "x")
    x.ok("feature", "approve", "F-0001")
    x.ok("pull")
    docs = glob.glob(x.file(".docs/current/features/F-0001-*"))[0]
    write(f"{docs}/plan.md", PLAN)
    x.ok("push")
    x.ok("feature", "start", "F-0001")
    x.ok("pull")
    write(f"{docs}/result.md", RESULT)
    x.ok("push")
    x.ok("feature", "complete", "F-0001")

    _, envfile = start_session(x)
    code, out, err = x.sh(f'. "{envfile}"; printf "%s|%s" "$CERNE_ACTOR" "$CERNE_SESSION"')
    expect(out == f"agent|{SESSION}", f"the env file exports {out!r}: {read(envfile)!r} {err}")
    for verb, fid in (("approve", "F-0002"), ("accept", "F-0001")):
        code, out, err = x.sh(f'. "{envfile}"; cerne feature {verb} {fid}')
        expect(code != 0, f"{verb} run by Droid was not refused: {out}{err}")
    x.ok("feature", "approve", "F-0002")  # the same two acts pass for a human
    x.ok("feature", "accept", "F-0001")


GUIDE_DIR = ".agents/skills/cerne-authoring"


def crit4():
    x = Lab("4-droid")
    x.droid()
    x.ok("skill", "install", "--provider", "droid")
    expect(os.path.isfile(x.file(f"{GUIDE_DIR}/SKILL.md")), f"no {GUIDE_DIR}/SKILL.md")
    mentions = read(x.file("AGENTS.md")).count("cerne-authoring")
    expect(mentions, "AGENTS.md has no pointer to the skill")

    x = Lab("4-both")
    x.ok("hook", "install", "--provider", "codex,droid")
    x.ok("skill", "install", "--provider", "codex,droid")
    x.ok("skill", "install", "--provider", "droid")
    expect(os.path.isfile(x.file(f"{GUIDE_DIR}/SKILL.md")), f"no {GUIDE_DIR}/SKILL.md")
    expect(not glob.glob(x.file(".factory/skills/cerne-authoring*")), "a second copy under .factory/skills")
    again = read(x.file("AGENTS.md")).count("cerne-authoring")
    expect(again == mentions, f"the pointer is written {again} times over {mentions} with both providers")


def server_ok(server):
    return (os.path.basename(str(server.get("command", ""))) == "cerne" and (server.get("args") or [None])[0] == "mcp"
            and server.get("type", "stdio") == "stdio")


def crit5():
    x = Lab("5-new")
    x.droid()
    expect(server_ok(x.load(".factory/mcp.json")["mcpServers"]["cerne"]), f"the cerne server: {read(x.file('.factory/mcp.json'))}")
    x = Lab("5-beside")
    x.put(".factory/mcp.json", OTHER)
    x.droid()
    servers = x.load(".factory/mcp.json")["mcpServers"]
    expect(servers.get("team") == OTHER["mcpServers"]["team"], f"the team's server changed: {servers}")
    expect(server_ok(servers.get("cerne") or {}), f"the cerne server: {servers}")


def items(x):
    """Every item of 'cerne harness --json', from every class."""
    found = []

    def walk(node):
        if isinstance(node, dict):
            if "name" in node and "state" in node:
                found.append(node)
            for v in node.values():
                walk(v)
        elif isinstance(node, list):
            for v in node:
                walk(v)

    x.ok("harness", "--json")
    walk(json.loads(x.stdout))
    return found


def of_droid(item):
    return "droid" in item.get("consumers", []) or "droid" in item["name"].lower()


TRUST = r"(?i)trust|confia|confiáv|confie"
SUBAGENT = r"(?i)sub-?agent"


def crit6():
    x = Lab("6")
    out = x.droid()
    expect(re.search(TRUST, out), f"no warning about the trusted folder: {out}")
    expect(re.search(SUBAGENT, out), f"the degraded lines are not in the install output: {out}")
    rows = [i for i in items(x) if i.get("class") == "providers" and of_droid(i)]
    degraded = [i for i in rows if i["state"] not in ("ok", "configured", "missing", "divergent")
                or re.search(r"(?i)degrad", i.get("detail", ""))]
    expect(any(re.search(SUBAGENT, f"{i['name']} {i.get('detail', '')}") and i.get("detail") for i in degraded),
           f"no degraded row with its reason for subagents: {[(i['name'], i['state']) for i in rows]}")
    expect(any(i not in degraded and re.search(r"(?i)gate|edit|edi[cç]", f"{i['name']} {i.get('detail', '')}") for i in rows),
           "no working row for the edit gate")
    question = "what is degraded or unverified when cerne runs on Droid?"
    x.ok("guide", question, "--json")
    sections = json.loads(x.stdout)["sections"][:3]
    texts = [f"{s['title']}\n{s['text']}" for s in sections]
    expect(any(re.search(r"(?i)droid", t) and re.search(SUBAGENT, t) for t in texts),
           f"the guide shows no degraded line of Droid: {[s['title'][:80] for s in sections]}")


ASSETS = {"hooks": r"\.factory/(settings(\.local)?|hooks)\.json$", "skill": r"\.agents/skills/cerne-authoring(/SKILL\.md)?$",
          "pointer": r"(^|/)AGENTS\.md$", "mcp": r"\.factory/mcp\.json$"}


def states(x, asset):
    return [i["state"] for i in items(x) if of_droid(i) and re.search(ASSETS[asset], i.get("path", ""))]


def harness_lists():
    x = Lab("7-list")
    x.droid()
    x.ok("skill", "install", "--provider", "droid")
    for asset in ASSETS:
        expect("ok" in states(x, asset), f"harness: the {asset} of Droid is not listed as ok: {states(x, asset)}")
    saved = x.tree()
    breaks = {"hooks": lambda: [os.remove(x.file(f".factory/{n}")) for n in ("settings.local.json", "hooks.json", "settings.json") if os.path.exists(x.file(f".factory/{n}"))],
              "skill": lambda: shutil.rmtree(x.file(GUIDE_DIR)),
              "pointer": lambda: os.remove(x.file("AGENTS.md")),
              "mcp": lambda: os.remove(x.file(".factory/mcp.json"))}
    x.ok("settings", "set", "hooks.auto_refresh", "false", "--scope", "project")  # nothing repairs behind the listing
    for asset, damage in breaks.items():
        damage()
        got = states(x, asset)
        expect(set(got) & {"missing", "divergent"}, f"harness: the {asset} of Droid was removed and shows {got}")
        for rel, data in saved.items():
            if not os.path.exists(x.file(rel)):
                os.makedirs(os.path.dirname(x.file(rel)), exist_ok=True)
                with open(x.file(rel), "wb") as f:
                    f.write(data)


def renewal():
    x = Lab("7-renew")
    x.droid()
    expect(not unwired(x), f"not wired: {unwired(x)}")
    for name in ("settings.local.json", "hooks.json", "settings.json"):  # a managed entry goes missing
        rel = f".factory/{name}"
        if os.path.exists(x.file(rel)):
            data = x.load(rel)
            for table in (data, data.get("hooks")):
                if isinstance(table, dict):
                    table.pop("Stop", None)
            x.put(rel, data)
    expect(unwired(x), "the damage did nothing")
    code, out = x.run("next")
    expect(not unwired(x), f"the renewal did not repair Droid's hooks: {unwired(x)}\n{out[-600:]}")


def init_signal():
    fake = f"{ROOT}/agents"
    write(f"{fake}/droid", "#!/bin/sh\nexit 0\n")
    os.chmod(f"{fake}/droid", 0o755)
    subprocess.run([f"{fake}/droid"], check=True, timeout=180)
    without = Lab("7-init-without").init.lower().count("droid")
    out = Lab("7-init-with", path=(fake,)).init
    expect(out.lower().count("droid") > without, f"'cerne init' says nothing more with droid on PATH: {out[-900:]}")


def crit7():
    harness_lists()
    renewal()
    init_signal()


def crit8():
    x = Lab("8-twice")
    x.put(".factory/mcp.json", OTHER)
    x.droid()
    x.ok("skill", "install", "--provider", "droid")
    first = x.tree()
    x.droid()
    x.ok("skill", "install", "--provider", "droid")
    second = x.tree()
    changed = sorted(p for p in {*first, *second} if first.get(p) != second.get(p))
    expect(not changed, f"a second install changed {changed}")
    for name in ("settings.json", "mcp.json", "hooks.json"):
        x = Lab(f"8-{name}")
        rel, broken = f".factory/{name}", "{ this is not json\n"
        x.put(rel, broken)
        out = x.droid()
        expect(read(x.file(rel)) == broken, f"a corrupted {name} was overwritten")
        elsewhere = name == "settings.json" and os.path.exists(x.file(".factory/hooks.json")) and not unwired(x)
        said = says_skipped(out, name)
        expect(said or elsewhere, f"a corrupted {name} is not reported as skipped with what to do: {out}")


def says_skipped(out, name):
    """Within two lines: skipped, and either the file or Droid with what was skipped. The lines every
    install prints about what Droid lacks do not count."""
    L = [l for l in out.splitlines() if not re.search(r"(?i)sub-?agent|wake|compact|CERNE_PROVIDER|\bcost\b", l)]
    what = r"\bmcp\b" if name == "mcp.json" else r"\bhooks?\b"
    return any(re.search(r"(?i)skipped|pulad|ignorad", w) and (name in w or re.search(r"(?i)droid", w) and re.search("(?i)" + what, w))
               for w in (" ".join(L[i:i+2]) for i in range(len(L))))


def judge(item):
    number, check = item
    # a failed criterion runs once more, from clean folders: cerne gives git 5 seconds and a loaded machine can miss that
    for attempt in (1, 2):
        try:
            check()
            return number, True
        except Exception as e:
            print(f"crit {number}, attempt {attempt}: {type(e).__name__}: {str(e)[:1200]}", file=sys.stderr, flush=True)
    return number, False


try:
    checks = [(1, crit1), (2, crit2), (4, crit4), (5, crit5), (6, crit6), (7, crit7), (8, crit8)]
    with ThreadPoolExecutor(max(1, (os.cpu_count() or 2) // 2)) as pool:
        for number, passed in pool.map(judge, checks):
            print(f"crit {number} {'pass' if passed else 'fail'}", flush=True)
finally:
    shutil.rmtree(ROOT, ignore_errors=True)
PY
