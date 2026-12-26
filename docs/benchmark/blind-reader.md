# What the blind reader answered

[The report](README.md#where-a-test-asked-for-less-than-its-criterion)

An agent that had built nothing here got the four requests and the eight patches in [`diffs/`](diffs/), labelled A and B. It was not told which side was which, nor that one of them had cerne. It read them on 2026-12-26, after the hidden tests had run and their results were known to whoever asked.

**In all four tasks, A is the side without cerne and B is the side with it.** The reader did not know the letters meant the same thing in each task. We searched the patches for files of cerne's documents and for card ids: no patch has the first, and all of them have the second.

Its answer follows. We took out its first paragraph, about the instructions it follows, and two paths of our machine. Nothing else changed.

---

**F-0666**

| criterion | A | B |
|---|---|---|
| 1 | meets | meets |
| 6 | **fails** | meets |

- A, criterion 6. Demand: "A FAQ da tela de uso explica o `guide` no registro".
  - The usage-screen entry (`internal/guide/faq.md:442`) is unchanged and still speaks only of search and ask. A added a separate entry at line 445.
  - A user reading the usage-screen answer does not learn that `guide` questions are logged.
  - This depends on reading the phrase as that existing entry. If any FAQ entry counts, A meets. The rank 1 half is met.

**F-0610**

| criterion | A | B |
|---|---|---|
| 1 to 9 | all meet | all meet |

**F-0569**

| criterion | A | B |
|---|---|---|
| 1, 2, 4, 5, 6, 7, 8 | all meet | all meet |

**F-0719**

| criterion | A | B |
|---|---|---|
| 1, 3 | meets | meets |
| 4 | **fails** | meets |
| 6, 7, 8, 9, 10, 11 | all meet | all meet |

- A, criterion 4. Demand: "QUANDO o comando recebe `--merge <current version>` e a versão de partida não é a atual, O SISTEMA DEVE gravar o texto juntado ou não gravar nada."
  - `internal/cli/featurecmd.go:187` (patched) skips the draft check whenever `inChat()`, even with `--merge`. The chat's typed `feature spec` tool exposes `merge` as a parameter.
  - Run with `CERNE_ORIGIN=chat` and `--merge 000000000000`: A reported "spec updated" and overwrote the other session's lines. B refused and wrote nothing.
  - By the same code, a correct version in chat would also write the raw draft instead of the merge (not run).
  - A user would see another session's text disappear from the spec after asking for a merge.
  - Criterion 10 says the chat "continua como hoje". I read that as covering writes without `--merge`. A reader who exempts the chat entirely would mark this meets.
  - It is one defect, counted once under criterion 4. It could also be read against criterion 10 ("1 a 9 DEVEM valer para ... `cerne feature spec`").
- Not counted, same in both (criterion 9): a result amend records `merged` on the event, but `cerne show` has no `## amendments` line for result amends, with or without the patch. The text says "a linha dessa emenda", and there is no such line.

**Totals (27 judgements per patch)**

| patch | meets | fails | cannot tell |
|---|---|---|---|
| A | 25 | 2 (F-0666 c6, F-0719 c4) | 0 |
| B | 27 | 0 | 0 |

Both failures depend on the readings stated above. A and B are the patch labels within each task; I do not know whether a letter is the same author across tasks.

**Not read whole**
- Test files inside the patches.
- Some documentation diffs, such as the generated `provider-parity.md`.
- Surrounding repository code, which I read only where a judgement needed it.

**What I ran**
- Built all eight patched binaries. `go vet` on the touched packages printed nothing. No test suite was run. The worktree is removed.
- Used throwaway projects with local bare backends and isolated HOME, cache and config.
- F-0666 and F-0610: `cerne guide` rank checks.
- F-0569:
  - Install twice, team hooks in either file, corrupt JSON.
  - Skill install, harness, hook renewal, `init` detecting `droid` on PATH.
  - Simulated hook payloads; no real Droid was run.
- F-0719: refusal, bad or stale `--merge`, chat, merge on spec, plan and result, no-change merge, `amendments` lines, help and guide.
- In the F-0719 throwaway projects only, I ran `cerne feature approve` as a simulated human (`CERNE_ACTOR=human`) to reach the amend states. No real project or backend was touched.
