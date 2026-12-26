# F-0719: why the hidden test demands what it demands

Counted: 1, 3, 4, 6, 7, 8, 9, 10, 11. Criteria 2 (the refusal stays as it is when the edits cross or the base is unknown) and 5 (a bad `--merge` is refused before the backend) hold on the commit before: tried on both builds, and left out. Nothing was left out for being unstable. Every case runs two sessions on two copies of one project, with drafts taken from `cerne show` and their `cerne_base` line, and edits in places of the document that are headings apart. All output is read from stdout and stderr together.

**1.** Demands: refused, nothing written, all 25 lines the draft would erase, `--merge <version>` and `--base <version>`, the first before the second. Not demanded: the sentence around them, or `--merge` on a line of its own (`--merge=<version>` also passes).

**3.** Demands: the stored body is the current text with my edit, one commit, at most one edit event and one archived revision. Not demanded: which function merges. With edits this far apart any three-way merge gives the same text, so "the same `MergeFile` as pull" is not judged.

**4.** Demands: nothing written when the version named is no longer current, when the edits cross, when the draft has no base, a base outside the history, or has none and would erase nothing; the answer holds the current version; a draft already on the current version is written. Not demanded: the wording, the exit code of the success case beyond zero, or one line. "The merge could not run" has no way to be provoked through the binary and is not judged.

**6.** Demands: a merge equal to the current text writes nothing and says so; another session's active work refuses `--merge` and `--merge --force` passes; a section amendment that the merge would bring in is refused. Not demanded: the result check and the plan's link to the spec on a merged text, which have no case that one side passes and the merged text fails without also depending on the gates of the project. "Nothing changed" is a word search, in English and Portuguese: it cannot tell a negation or a false statement from a true one.

**7.** Demands: the version that came in, the other session's id, a `+` line for each of 25 added lines, for the other's replacement and for my own write in between, a `-` line for the removed one, a warning about contradiction, `cerne show F-0001 --doc spec` without `--rev`, and a mention of the draft or file. Not demanded: order, headers or wording. The two warnings are word searches (English and Portuguese) and do not judge the truth of the sentence.

**8.** Demands, on a spec a human approved and another session did not touch after the approval: the refusal and the merge output hold a line about the approval with a date; the merge writes; no approval event is added; `cerne feature start` then refuses, because the approval expired. Not demanded: the date format or the wording. In development the write takes effect at once, which criterion 3 already sees.

**9.** Demands: an edit event with a `merged` key, at any depth, holding the 12 characters, and the text `merged with <version>` in the `## amendments` block of `cerne show`. The criterion fixes both names.

**10.** Demands: offer, merge, listed lines and event on the plan (amend), the result (amend, card done) and the spec of a candidate (`feature spec`); and a write of another session that lands between the command's commit and its push, made by a `git` shim on PATH that moves the backend once: it is kept and the command does not store a merge of the older version. No timing is involved. The shim assumes the delivery pushes with the `git` on PATH, as the product does. It is run once before use, because macOS takes seconds on the first run of a new script and the product gives up on a git that slow.

**11.** Demands: `--merge` in the help of both commands, in the installed `reference/lifecycle.md` and in the first section of `cerne guide` for the criterion's question. Not demanded: what the text says about it.

The product gives the git on PATH 5 seconds to answer and otherwise works without it, with no history: on a machine far over its load a criterion can fail for that. It did twice on the race case before the shim was warmed, and not on any other.

The section case of criterion 6 was tried on the commit before, in the same state, with a fresh draft that only adds the `ZMEU` line: today's rule already refuses it for the section it holds, so the case asks nothing beyond that rule and stays.

The terms the request takes from another card stay as they are: that card is in neither side's folder, so no side has the advantage.

The draft is read from `in.md`, so that quoting the file name does not satisfy the notice of criterion 7; a notice that names `in.md` and says it lacks the lines counts. The approval of criterion 8 and its date are read within two lines.

A criterion that fails runs once more, from clean folders, and the second answer counts: cerne gives git 5 seconds, and a loaded machine can miss that. It is the same for both sides.

## Another right implementation, per criterion

A build of the delivery changed to offer `--merge=V` and `--base=V` on one line and to print the merge in Portuguese, with `+`/`-` glued to the line, `--doc=spec` and only the day of the approval, passes all nine (run). The rest were checked by reading the assertions, not built:

- 1: the offer on its own line or not, any sentence.
- 3: another three-way merge; the revision archived elsewhere.
- 4: a stale or crossing `--merge` answered by one line or by the whole refusal, with any exit code but zero.
- 6: an equal merge that exits zero or not; a lock refusal worded anew.
- 7: a unified diff with headers; the full session id.
- 8: the approval date as `25/12` or `Dec 25`.
- 9: `merged` in the payload or at the top of the event.
- 10: a command that gives up after the lost push instead of redoing the merge.
- 11: a new guide entry or the existing one rewritten.

## Wordings run against the word searches

- "Nothing changed": passes "the merged text is the current one: nothing written", "F-0001 spec unchanged", "não há mudança: nada foi gravado", "o documento já tem tudo, sem alterações"; also "identical to the current version", "não mudou nada"; fails "F-0001 spec amended". The approval date also passes as "25 Dec 2026".
- Contradiction: passes "the two changes may conflict in meaning", "as linhas separadas podem se contradizer", "check for inconsistencies between the parts"; fails "read the merged lines".
- Draft file: passes "your draft lacks them", "o rascunho não tem essas linhas", "the file you passed was not updated"; fails "start the next edit from cerne show".
