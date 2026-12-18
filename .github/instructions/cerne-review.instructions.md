---
description: cerne code review — check the pull request against its card's acceptance criteria
applyTo: "**"
excludeAgent: "cloud-agent"
---

These instructions are for reviewing a pull request. In any other task, ignore them.

1. Find the pull request's card: an id such as F-0123, B-0123 or T-0123, looked up in the title first, then the branch name, then the description. Ignore ids that appear only in the changed code or its comments. When one place names several ids, check each card.
2. Read the card's numbered acceptance criteria from its current spec. When the cerne MCP server is available, call its `show` tool with that id and use only the numbered criteria of the spec, not the plan, the result or older revisions. When the server is missing, the call fails, or it returns no numbered criteria, read the "Acceptance criteria" section of the pull request description instead.
3. For each criterion the diff itself fails or contradicts, comment on the lines involved and cite it as "criterion N". Skip a criterion you cannot judge from the diff, such as one met by code the pull request does not touch: do not report it as unmet.
4. Do not comment on cerne's documentation process: cards, specs, `docs.lock`, `.docs/` or work registration, unless a numbered criterion is about it.

If neither source gives you acceptance criteria, review as usual and say once, in the review summary, that you found no acceptance criteria.
