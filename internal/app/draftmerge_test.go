package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// newMergeBackend is newDraftBackend with each document stamped and holding
// three paragraphs far enough apart for two edits not to cross.
func newMergeBackend(t *testing.T, state domain.FeatureState) draftBackend {
	t.Helper()
	b := newDraftBackend(t, state)
	for _, doc := range []string{"spec", "plan", "result"} {
		b.store(doc, "---\ncerne_id: F-0001\n---\n\n"+strings.Replace(b.read(doc), "# Doc\n",
			"# Doc\n\nAlpha.\n\n## Two\n\nBravo.\n\n## Three\n\nCharlie.\n", 1))
	}
	return b
}

// store writes body as doc's text behind every command's back.
func (b draftBackend) store(doc, body string) {
	b.t.Helper()
	if err := os.WriteFile(FeatureDocPath(b.repoDir, "F-0001", doc+".md"), []byte(body), 0o644); err != nil {
		b.t.Fatal(err)
	}
	b.commit("seed " + doc)
}

// edit is the current document with old replaced by new.
func (b draftBackend) edit(doc, old, new string) string {
	b.t.Helper()
	cur := b.read(doc)
	if !strings.Contains(cur, old) {
		b.t.Fatalf("%s has no %q", doc, old)
	}
	return strings.Replace(cur, old, new, 1)
}

// theirs edits doc from another session and comes back to this one.
func (b draftBackend) theirs(doc, old, new string) {
	b.t.Helper()
	as(b.t, "sess-them")
	b.must(doc, b.edit(doc, old, new), nil)
	as(b.t, "sess-me")
}

// stale is this session's draft of doc, edited before the other session's
// write, and the version it started from.
func stale(t *testing.T, state domain.FeatureState, doc string) (b draftBackend, draft, base string) {
	t.Helper()
	b = newMergeBackend(t, state)
	as(t, "sess-me")
	draft, base = b.edit(doc, "Alpha.", "Alpha mine."), b.base(doc)
	b.theirs(doc, "Charlie.", "Charlie theirs.")
	return b, draft, base
}

func (b draftBackend) counts() (events int, commits string) {
	b.t.Helper()
	evs, _ := store.ReadEvents(b.repoDir)
	return len(evs), gitOut(b.t, b.origin, "rev-list", "--count", "HEAD")
}

// F-0719 crit. 3, 9, 10
func TestDraftMergeStoresBothEdits(t *testing.T) {
	for _, tc := range []struct {
		state domain.FeatureState
		doc   string
	}{
		{domain.StateCandidate, "spec"},
		{domain.StateApproved, "plan"},
		{domain.StateInDevelopment, "spec"},
		{domain.StateInDevelopment, "plan"},
		{domain.StateImplemented, "result"},
	} {
		t.Run(string(tc.state)+"-"+tc.doc, func(t *testing.T) {
			b, draft, base := stale(t, tc.state, tc.doc)
			version := b.base(tc.doc)
			evs, _ := store.ReadEvents(b.repoDir)
			head := gitOut(t, b.origin, "rev-parse", "HEAD")
			d := &DraftBase{Hash: base, Merge: version}
			b.must(tc.doc, draft, d)

			got := b.read(tc.doc)
			want := strings.Replace(draft, "Charlie.", "Charlie theirs.", 1)
			if got != want {
				t.Fatalf("stored:\n%s\nwant:\n%s", got, want)
			}
			if after, _ := store.ReadEvents(b.repoDir); len(after) != len(evs)+1 {
				t.Errorf("events = %d, want one more than %d", len(after), len(evs))
			}
			if n := gitOut(t, b.origin, "rev-list", "--count", head+"..HEAD"); n != "1" {
				t.Errorf("commits = %s, want 1", n)
			}
			if got := b.lastEvent().Payload["merged"]; got != version {
				t.Errorf("event merged = %q, want %q", got, version)
			}
			if d.Warning != "" {
				t.Errorf("warning = %q", d.Warning)
			}
			m := d.Merged
			if m == nil {
				t.Fatal("Merged not set")
			}
			if m.Version != version || !strings.HasPrefix(m.LastWrite, "last written by agent:m, session sess-the, ") || m.Approved != "" {
				t.Errorf("Merged = %+v", m)
			}
			if m.Diff != "+ Charlie theirs.\n- Charlie." {
				t.Errorf("diff = %q", m.Diff)
			}
		})
	}
}

// One revision for a spec or plan amend.
//
// F-0719 crit. 3
func TestDraftMergeKeepsOneRevision(t *testing.T) {
	b, draft, base := stale(t, domain.StateInDevelopment, "spec")
	_, rev, changed, _, err := AmendFeatureDoc(b.repoDir, b.projDir, "F-0001", "spec", draft, "r", false,
		&DraftBase{Hash: base, Merge: b.base("spec")})
	if err != nil || !changed || rev != 2 {
		t.Fatalf("rev = %d, changed = %v, err = %v; want revision 2 (theirs made 1)", rev, changed, err)
	}
}

// F-0719 crit. 3
func TestDraftMergeWhenTheBaseIsCurrentWritesAsToday(t *testing.T) {
	b := newMergeBackend(t, domain.StateInDevelopment)
	as(t, "sess-me")
	draft := b.edit("spec", "Alpha.", "Alpha mine.")
	d := &DraftBase{Hash: b.base("spec"), Merge: "000000000000"}
	b.must("spec", draft, d)
	if b.read("spec") != draft || d.Merged != nil || b.lastEvent().Payload["merged"] != "" {
		t.Errorf("merged = %+v, event %v", d.Merged, b.lastEvent().Payload)
	}
}

// F-0719 crit. 4
func TestDraftMergeStoresNothingWhenItCannotMerge(t *testing.T) {
	const reason = "nothing was written"
	for _, doc := range []string{"spec", "plan", "result"} {
		state := domain.StateInDevelopment
		if doc == "result" {
			state = domain.StateImplemented
		}
		t.Run(doc+"/a write since the refusal", func(t *testing.T) {
			b, draft, base := stale(t, state, doc)
			version := b.base(doc)
			b.theirs(doc, "Bravo.", "Bravo theirs.")
			// The refusal offers the merge again, of the new version.
			b.refused(doc, draft, &DraftBase{Hash: base, Merge: version}, reason, "- Bravo theirs.", "add --merge "+b.base(doc))
		})
		t.Run(doc+"/crossing", func(t *testing.T) {
			b, draft, base := stale(t, state, doc)
			b.theirs(doc, "Alpha.", "Alpha theirs.")
			b.refused(doc, draft, &DraftBase{Hash: base, Merge: b.base(doc)}, reason, "- Alpha theirs.")
		})
		t.Run(doc+"/no base", func(t *testing.T) {
			b, draft, _ := stale(t, state, doc)
			b.refused(doc, draft, &DraftBase{Merge: b.base(doc)}, "does not say which version", "- Charlie theirs.")
		})
		t.Run(doc+"/base not in the history", func(t *testing.T) {
			b, draft, _ := stale(t, state, doc)
			b.refused(doc, draft, &DraftBase{Hash: "000000000000", Merge: b.base(doc)}, reason, "- Charlie theirs.")
		})
	}
}

// A draft that would erase nobody's text but cannot be merged says why in one
// line, with the current version.
//
// F-0719 crit. 4
func TestDraftMergeSaysWhyInOneLine(t *testing.T) {
	// own writes Charlie from this session, so the old draft drops nothing of
	// anybody else.
	own := func(t *testing.T, old, new string) (draftBackend, string, string) {
		b := newMergeBackend(t, domain.StateInDevelopment)
		as(t, "sess-me")
		draft, base := b.edit("spec", "Alpha.", "Alpha mine."), b.base("spec")
		b.must("spec", b.edit("spec", old, new), nil)
		return b, draft, base
	}
	for _, tc := range []struct {
		name, old, new string
		from           func(base, cur string) *DraftBase
		want           string
	}{
		{"named version moved", "Charlie.", "Charlie two.",
			func(base, _ string) *DraftBase { return &DraftBase{Hash: base, Merge: "000000000000"} },
			"--merge names 000000000000, which is not the current version"},
		{"crossing", "Alpha.", "Alpha first.",
			func(base, cur string) *DraftBase { return &DraftBase{Hash: base, Merge: cur} },
			"the two edits could not be merged"},
		{"no base", "Charlie.", "Charlie two.",
			func(_, cur string) *DraftBase { return &DraftBase{Merge: cur} },
			"does not say which version it starts from"},
		{"base not in the history", "Charlie.", "Charlie two.",
			func(_, cur string) *DraftBase { return &DraftBase{Hash: "000000000000", Merge: cur} },
			"was not found in the history"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, draft, base := own(t, tc.old, tc.new)
			if tc.name == "no base" || tc.name == "base not in the history" {
				// Nothing of the current text is missing from this draft.
				draft = strings.Replace(b.read("spec"), "Bravo.", "Bravo.\n\nMore.", 1)
			}
			cur := b.base("spec")
			msg := b.refused("spec", draft, tc.from(base, cur), tc.want, cur, "nothing was written")
			if strings.Contains(msg, "\n") || strings.Contains(msg, "cross") {
				t.Errorf("want one line that claims no crossing:\n%s", msg)
			}
		})
	}
}

// F-0719 crit. 6
func TestDraftMergeEqualToTheCurrentTextWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		state domain.FeatureState
		doc   string
	}{{domain.StateCandidate, "spec"}, {domain.StateInDevelopment, "plan"}, {domain.StateImplemented, "result"}} {
		b := newMergeBackend(t, tc.state)
		as(t, "sess-me")
		draft, base := b.edit(tc.doc, "Alpha.", "Alpha both."), b.base(tc.doc)
		b.theirs(tc.doc, "Alpha.", "Alpha both.")
		b.theirs(tc.doc, "Charlie.", "Charlie theirs.")
		evs, commits := b.counts()
		b.must(tc.doc, draft, &DraftBase{Hash: base, Merge: b.base(tc.doc)})
		if e, c := b.counts(); e != evs || c != commits {
			t.Errorf("%s: an equal merge wrote: events %d->%d, commits %s->%s", tc.doc, evs, e, commits, c)
		}
	}
}

// F-0719 crit. 6
func TestDraftMergeRulesApplyToTheMergedText(t *testing.T) {
	t.Run("appended amendment", func(t *testing.T) {
		for _, doc := range []string{"spec", "plan"} {
			b := newMergeBackend(t, domain.StateInDevelopment)
			as(t, "sess-me")
			draft, base := b.edit(doc, "Alpha.", "Alpha mine."), b.base(doc)
			b.store(doc, b.edit(doc, "Charlie.", "Charlie.\n\n## Emenda\n\nDeles."))
			before := b.read(doc)
			err := b.write(doc, draft, &DraftBase{Hash: base, Merge: b.base(doc)})
			if !errors.Is(err, ErrAppendedAmendment) || b.read(doc) != before {
				t.Fatalf("%s: %v", doc, err)
			}
			// The section is the current text's: the message blames no draft line.
			show := "'cerne show F-0001 --doc " + doc + " > <file>'"
			want := "the current " + doc + " of F-0001 holds an amendment appended as a section, which --merge would bring into your draft: nothing was written. " +
				"Write that section into the text it changes first (" + show + ", edit, 'cerne feature amend F-0001 --doc " + doc + ` --file <file> --reason "<why>"'), then run your command again` +
				" with --merge naming the new current version, which 'cerne show F-0001 --doc " + doc + "' prints in its cerne_base line"
			if err.Error() != want {
				t.Errorf("%s:\n%v\nwant:\n%s", doc, err, want)
			}
			// The way on it names works.
			b.must(doc, b.edit(doc, "## Emenda\n\n", ""), &DraftBase{Hash: b.base(doc)})
			b.must(doc, draft, &DraftBase{Hash: base, Merge: b.base(doc)})
			if got := b.read(doc); !strings.Contains(got, "Alpha mine.") || !strings.Contains(got, "Deles.") {
				t.Errorf("%s stored:\n%s", doc, got)
			}
		}
	})
	t.Run("result check", func(t *testing.T) {
		b := newMergeBackend(t, domain.StateImplemented)
		as(t, "sess-me")
		draft, base := b.edit("result", "Alpha.", "Alpha mine."), b.base("result")
		head, _, ok := strings.Cut(b.read("result"), "## Gauntlet")
		if !ok {
			t.Fatal("the seed has no Gauntlet")
		}
		b.store("result", head)
		before := b.read("result")
		err := b.write("result", draft, &DraftBase{Hash: base, Merge: b.base("result")})
		if !errors.Is(err, ErrResultIncomplete) || b.read("result") != before {
			t.Errorf("%v", err)
		}
	})
}

// F-0719 crit. 6
func TestDraftMergeDoesNotSkipTheSessionGuard(t *testing.T) {
	b, draft, base := stale(t, domain.StateInDevelopment, "spec")
	if err := store.SaveWork(b.repoDir, store.Work{ID: "W-0001", Actor: "agent:other", State: domain.WorkActive, Refs: []string{"F-0001"}, Title: "t"}); err != nil {
		t.Fatal(err)
	}
	b.commit("work")
	from := &DraftBase{Hash: base, Merge: b.base("spec")}
	before := b.read("spec")
	if err := b.write("spec", draft, from); !errors.Is(err, ErrActiveWorkElsewhere) || b.read("spec") != before {
		t.Fatalf("without --force: %v", err)
	}
	if _, _, _, _, err := AmendFeatureDoc(b.repoDir, b.projDir, "F-0001", "spec", draft, "r", true, from); err != nil {
		t.Fatalf("with --force: %v", err)
	}
	if p := b.lastEvent().Payload; p["guard"] != "forced" || p["merged"] == "" || !strings.Contains(b.read("spec"), "Charlie theirs.") {
		t.Errorf("event %v", p)
	}
}

// The lines this session wrote in between, and the ones another removed, are
// listed too.
//
// F-0719 crit. 7
func TestDraftMergeListsEveryLineItBrought(t *testing.T) {
	b := newMergeBackend(t, domain.StateInDevelopment)
	as(t, "sess-me")
	draft, base := b.edit("spec", "Alpha.", "Alpha mine."), b.base("spec")
	b.must("spec", b.edit("spec", "Charlie.", "Charlie own."), nil)
	b.theirs("spec", "Bravo.\n\n", "")
	d := &DraftBase{Hash: base, Merge: b.base("spec")}
	b.must("spec", draft, d)
	for _, w := range []string{"- Bravo.", "- Charlie.", "+ Charlie own."} {
		if d.Merged == nil || !strings.Contains(d.Merged.Diff, w) {
			t.Errorf("diff lacks %q: %+v", w, d.Merged)
		}
	}
}

// F-0719 crit. 8
func TestDraftMergeOverAnApprovedText(t *testing.T) {
	for _, state := range []domain.FeatureState{domain.StateApproved, domain.StateInDevelopment} {
		t.Run(string(state), func(t *testing.T) {
			b, draft, base := stale(t, state, "spec")
			asPerson(t)
			b.approve()
			as(t, "sess-me")
			d := &DraftBase{Hash: base, Merge: b.base("spec")}
			msg := b.refused("spec", draft, &DraftBase{Hash: base}, "a human approved this text on ")
			b.must("spec", draft, d)
			if d.Merged == nil || d.Merged.Approved == "" || !strings.Contains(msg, "approved this text on "+d.Merged.Approved) {
				t.Errorf("Merged = %+v\n%s", d.Merged, msg)
			}
			f, err := store.LoadFeature(b.repoDir, "F-0001")
			if err != nil || f.State != state {
				t.Fatalf("state = %s, %v", f.State, err)
			}
			if stale, _, _ := lint.SpecChangedAfterApproval(b.repoDir, f); state == domain.StateApproved && !stale {
				t.Error("the approval is not stale")
			}
			evs, _ := store.ReadEvents(b.repoDir)
			n := 0
			for _, ev := range evs {
				if ev.Type == "feature.approved" {
					n++
				}
			}
			if n != 1 {
				t.Errorf("approvals = %d: a merge is not an approval", n)
			}
		})
	}
}

// The result amended after the delivery record and the cost stamp, which cerne
// wrote itself: both stay, the cost block intact.
//
// F-0719 crit. 10
func TestDraftMergeResultAfterCernesOwnWrites(t *testing.T) {
	b := newMergeBackend(t, domain.StateImplemented)
	as(t, "sess-me")
	draft, base := b.edit("result", "Alpha.", "Alpha mine."), b.base("result")
	cost := "\n## Custo\n\n| modelo | tokens |\n|---|---|\n| m | 1 |\n"
	b.store("result", b.read("result")+"\n## Entrega\n\ncommit abc\n"+cost)
	d := &DraftBase{Hash: base, Merge: b.base("result")}
	b.must("result", draft, d)
	got := b.read("result")
	if !strings.Contains(got, "Alpha mine.") || !strings.Contains(got, "commit abc") || !strings.HasSuffix(got, cost) {
		t.Errorf("stored:\n%s", got)
	}
}

// competing moves origin once, under the write and before its push reads the
// remote head: the push is refused and the write reruns on the new tip.
func (b draftBackend) competing(path, old, new string) {
	b.t.Helper()
	other := filepath.Join(b.t.TempDir(), "other")
	if err := gitback.Clone(b.origin, other); err != nil {
		b.t.Fatal(err)
	}
	p := filepath.Join(other, filepath.FromSlash(path))
	cur, _ := os.ReadFile(p)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(cur), old, new, 1)), 0o644); err != nil {
		b.t.Fatal(err)
	}
	gitOut(b.t, other, "add", "-A")
	gitOut(b.t, other, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-m", "theirs")
	flag, pack := filepath.Join(other, ".git", "armed"), filepath.Join(other, ".git", "receive-pack")
	script := "#!/bin/sh\nif [ -f '" + flag + "' ]; then\n  rm '" + flag + "'\n  (unset GIT_DIR GIT_WORK_TREE; git -C '" + other + "' push -q origin HEAD) >&2\nfi\nexec git-receive-pack \"$@\"\n"
	for f, body := range map[string]string{flag: "", pack: script} {
		if err := os.WriteFile(f, []byte(body), 0o755); err != nil {
			b.t.Fatal(err)
		}
	}
	gitOut(b.t, b.repoDir, "config", "remote.origin.receivepack", "'"+filepath.ToSlash(pack)+"'")
}

// F-0719 crit. 4, 10
func TestDraftMergeAfterALostRace(t *testing.T) {
	const spec = "content/features/F-0001/spec.md"
	t.Run("the same document moved", func(t *testing.T) {
		b, draft, base := stale(t, domain.StateInDevelopment, "spec")
		b.competing(spec, "Bravo.", "Bravo theirs.")
		if err := b.write("spec", draft, &DraftBase{Hash: base, Merge: b.base("spec")}); err == nil {
			t.Fatal("the write stood over a text it did not merge")
		}
		got := gitOut(t, b.origin, "show", "HEAD:"+spec)
		if strings.Contains(got, "Alpha mine.") || !strings.Contains(got, "Bravo theirs.") {
			t.Errorf("origin:\n%s", got)
		}
	})
	// The revision this write minted was taken: the write runs again, and merges again.
	t.Run("the write reruns", func(t *testing.T) {
		b, draft, base := stale(t, domain.StateInDevelopment, "spec")
		rev, err := filepath.Rel(b.repoDir, filepath.Join(b.repoDir, "content", "revisions", "F-0001", "spec", "r2.md"))
		if err != nil {
			t.Fatal(err)
		}
		b.competing(filepath.ToSlash(rev), "", "theirs\n")
		d := &DraftBase{Hash: base, Merge: b.base("spec")}
		_, n, changed, _, err := AmendFeatureDoc(b.repoDir, b.projDir, "F-0001", "spec", draft, "r", false, d)
		if err != nil || !changed || n != 3 {
			t.Fatalf("rev = %d, changed = %v, err = %v; want the rerun's revision 3", n, changed, err)
		}
		if d.Merged == nil || d.Merged.Diff != "+ Charlie theirs.\n- Charlie." {
			t.Errorf("Merged = %+v", d.Merged)
		}
		if got := gitOut(t, b.origin, "show", "HEAD:"+spec); !strings.Contains(got, "Alpha mine.") || !strings.Contains(got, "Charlie theirs.") {
			t.Errorf("origin:\n%s", got)
		}
	})
}

var refusalStamp = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d UTC`)

// todaysRefusal is the whole refusal of a spec draft in development, written by
// sess-them after base, when no merge is offered: the F-0714 text.
func todaysRefusal(base, now string, lines []string, more, onPurpose string) string {
	return "the spec of F-0001 changed after the version your draft starts from (" + base + ", now " + now + "): nothing was written\n" +
		"last written by agent:m, session sess-the, TIME\n" +
		"in_development: the spec amend takes effect at once, with no re-approval\n" +
		`your draft would drop what was written since then ("-": missing from it, "+": removed there, back in it):` + "\n" +
		strings.Join(lines, "\n") + "\n" + more +
		"bring these lines into your draft and run the command again, or start over from 'cerne show F-0001 --doc spec > <file>'\n" +
		"to replace them on purpose, " + onPurpose
}

func manyLines(n int) (added string, lost []string) {
	for i := range n {
		added += fmt.Sprintf("Theirs %02d.\n", i)
		lost = append(lost, fmt.Sprintf("- Theirs %02d.", i))
	}
	return added, lost
}

// F-0719 crit. 1
func TestDraftMergeOfferedByTheRefusal(t *testing.T) {
	b := newMergeBackend(t, domain.StateInDevelopment)
	as(t, "sess-me")
	draft, base := b.edit("spec", "Alpha.", "Alpha mine."), b.base("spec")
	added, lost := manyLines(23)
	b.theirs("spec", "Charlie.\n", "Charlie.\n"+added)
	now := b.base("spec")
	msg := b.refused("spec", draft, &DraftBase{Hash: base})
	want := strings.Replace(todaysRefusal(base, now, lost, "", "add --base "+now), "to replace them on purpose",
		"the two edits touch separate parts: to store your draft with these changes in it, add --merge "+now+"\nto replace them on purpose", 1)
	if got := refusalStamp.ReplaceAllString(msg, "TIME"); got != want {
		t.Errorf("refusal:\n%s\nwant:\n%s", got, want)
	}
}

// F-0719 crit. 2
func TestDraftMergeNotOfferedKeepsTodaysRefusal(t *testing.T) {
	added, lost := manyLines(23)
	lost, more := lost[:20], "(3 more not shown)\n"
	for _, tc := range []struct {
		name, old, new string // theirs
		lost           []string
		more           string
	}{
		{"the same line", "Alpha.\n", "Alpha theirs.\n" + added, append([]string{"- Alpha theirs."}, lost[:19]...), "(4 more not shown)\n"},
		{"neighbouring lines", "Alpha.\n\n", "Alpha.\nNext.\n", []string{"- Next."}, ""},
		{"additions at the same point", "Bravo.\n", "Bravo.\n" + added, lost, more},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newMergeBackend(t, domain.StateInDevelopment)
			as(t, "sess-me")
			draft, base := b.edit("spec", "Alpha.", "Alpha mine."), b.base("spec")
			if tc.name == "additions at the same point" {
				draft = b.edit("spec", "Bravo.\n", "Bravo.\nMine.\n")
			}
			b.theirs("spec", tc.old, tc.new)
			msg := b.refused("spec", draft, &DraftBase{Hash: base})
			want := todaysRefusal(base, b.base("spec"), tc.lost, tc.more, "add --base "+b.base("spec"))
			if got := refusalStamp.ReplaceAllString(msg, "TIME"); got != want {
				t.Errorf("refusal:\n%s\nwant:\n%s", got, want)
			}
		})
	}
	// Separate edits, which only a command with --merge may be told about.
	t.Run("cerne push", func(t *testing.T) {
		b, draft, base := stale(t, domain.StateInDevelopment, "spec")
		msg := b.refused("spec", draft, &DraftBase{Hash: base, Pushed: true})
		want := todaysRefusal(base, b.base("spec"), []string{"- Charlie theirs.", "+ Charlie."}, "", "change the draft's cerne_base line to "+b.base("spec"))
		if got := refusalStamp.ReplaceAllString(msg, "TIME"); got != want {
			t.Errorf("refusal:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("base not in the history", func(t *testing.T) {
		b, draft, _ := stale(t, domain.StateInDevelopment, "spec")
		msg := b.refused("spec", draft, &DraftBase{Hash: "000000000000"})
		want := todaysRefusal("000000000000", b.base("spec"), []string{"- Alpha.", "- Charlie theirs."}, "", "add --base "+b.base("spec"))
		if got := refusalStamp.ReplaceAllString(msg, "TIME"); got != want {
			t.Errorf("refusal:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("no base", func(t *testing.T) {
		b, draft, _ := stale(t, domain.StateInDevelopment, "spec")
		now := b.base("spec")
		msg := b.refused("spec", draft, &DraftBase{})
		want := "your draft of the spec of F-0001 does not say which version it starts from and lacks text of the current one (" + now + "): nothing was written\n" +
			"last written by agent:m, session sess-the, TIME\n" +
			"in_development: the spec amend takes effect at once, with no re-approval\n" +
			"your draft lacks these lines of the current text:\n- Alpha.\n- Charlie theirs.\n" +
			"bring these lines into your draft and run the command again, or start over from 'cerne show F-0001 --doc spec > <file>'\n" +
			"to replace them on purpose, add --base " + now
		if got := refusalStamp.ReplaceAllString(msg, "TIME"); got != want {
			t.Errorf("refusal:\n%s\nwant:\n%s", got, want)
		}
	})
}
