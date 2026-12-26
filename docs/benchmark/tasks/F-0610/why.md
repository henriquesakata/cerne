# F-0610: what the hidden test demands

Every criterion fails on the commit before the delivery. The test uses one project that records and, when a criterion speaks of the backend having changed, a second copy of it with its own cache. The texts demanded are the ones the criteria quote.

**Criterion 1.** With `--verdict` and with `--critic`, the line lands on a result another copy sent, and a spec that copy changed also arrives (the pull of `cerne pull`, not of one document). A judge pack built by another copy is found. A `--verdict` file that does not exist stops the command before any pull. Not demanded: exit code or output, and the `.cernerc` defaults of the pull.

**Criterion 2.** A conflict in the result, a conflict only in the spec, and an unreachable backend: non-zero exit, `nothing recorded`, no line. For the unreachable backend the error also holds the one `cerne pull` prints; for a conflict it is not compared, because it may name files. "The pack stays open" is seen by running the command again, after the cause is gone, without `--ours`. Not demanded: how the message is put together.

**Criterion 3.** An unsent edit in one section and a remote edit in another are both in `.docs/` with the new line. Not demanded: that anything is sent.

**Criterion 4.** The line reaches the backend; an unsent edit of the spec stays byte for byte in `.docs/` and does not reach the backend. Not demanded: the order between closing the pack and sending, or the number of commits.

**Criterion 5.** On an implemented feature, without `--reason`, the command succeeds, the line reaches the backend and the generated reason is somewhere in the backend's history. Not demanded: the event type or where the reason is stored.

**Criterion 6.** A hook in the backend refuses only a push that changes a result, so the pull and the close of the pack work and the send fails: non-zero exit, the quoted sentence, the line in `.docs/`, and a second run without `--ours` does not record another round.

**Criterion 7.** The quoted sentence, without "run 'cerne push' to send it"; with a pack, the `ours was ..., from the judge pack of` line that exists today. Not demanded: the date or the outcome.

**Criterion 8.** With `--no-push` nothing is pulled, no result is sent and the output is today's. With an open pack it does what the commit before does without the flag (tried there): the line in `.docs/`, the `ours was` line, and the pack closed, so a second run without `--ours` records nothing. Not demanded: that the existing tests of the project stay green, which a binary cannot show.

**Criterion 9.** The first section for the quoted question is a FAQ entry that names `record` and `--no-push` and speaks of pull, conflict, sending, the result, and that only the result goes ("only", "just", "alone", "sole", "nothing else", "no other", "nothing but", "exclusively", "mais nada", other documents or edits stay, "os demais ... não vão"), in English or Portuguese. The help names `--no-push` and pull. In the installed `reference/gauntlet.md`, a paragraph that holds `gauntlet record` no longer says "then `cerne push`", "then run `cerne push`", "afterwards run `cerne push`" or "e depois `cerne push`", in any case, except in a sentence about `--no-push`, about the `critic` command or about a send that failed. Not demanded: a new entry rather than an edited one, or any wording of it.

FAQ wordings run against the function the test uses, that pass: "The record command pulls first. A conflict aborts it. It then sends the result and nothing but that. --no-push turns both off."; "record does the pull and the push itself; on conflict it stops. Sole the result is sent. --no-push skips this."; "It pulls, records and pushes the result. Other documents you edited stay in .docs/. A conflict stops it. Use --no-push to opt out."; "O record puxa antes e envia depois. Num conflito, para. Vai somente o result. --no-push desliga." Fails: "record pulls first, stops on conflict and then sends every changed document, result included. --no-push skips."

Reference wordings that pass: "`cerne gauntlet record F-NNNN` pulls first and sends the result. With `--no-push`, then run `cerne push`."; "Use `gauntlet record`: it sends the line by itself. Run `cerne gauntlet critic F-NNNN`, then `cerne push`."; "`cerne gauntlet record` faz o pull e o envio." Fails: "`cerne gauntlet record F-NNNN --verdict f` writes the round; then run `cerne push`."

**Limit of criterion 9.** A word search does not catch a negation or a false statement; it is the same for both sides.
