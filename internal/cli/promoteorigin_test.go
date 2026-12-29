package cli

import (
	"strings"
	"testing"
)

// promotedCiting is reader's note N-0002, which cites ids, promoted to plat.
func promotedCiting(t *testing.T) (reader, plat linkedProj, table string) {
	t.Helper()
	reader, plat = promoteFixture(t)
	reader.newNote(t, "deploys follow N-0001", "See [[N-0006]], plat:N-0001 and F-0009.",
		"--gist", "Read N-0006 first", "--question", "what does F-0010 ask?")
	return reader, plat, reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--yes")
}

// F-0791 crit. 6
func TestPromoteTableSeparatesIDsFromFiles(t *testing.T) {
	reader, _ := promoteFixture(t)
	for _, f := range []string{"scripts/run.sh", "shot.png"} {
		if err := writeIn(reader.dir, f, "x")(); err != nil {
			t.Fatal(err)
		}
	}
	reader.newNote(t, "a rule", "See plat:N-0001, scripts/run.sh.", "--gist", "Read N-0006 first", "--question", "where is shot.png of F-0010?")
	out := reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--dry-run")
	for _, want := range []string{
		"  ids that are not the base's, written as: origin:N-0006 · origin:F-0010\n",
		"  only in this project: scripts/run.sh · shot.png\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table lacks %q:\n%s", want, out)
		}
	}
}

// F-0791 crit. 10: a third project reads the note, text and --json.
func TestShowNeverGivesAnOriginIDTheBaseName(t *testing.T) {
	reader, _, _ := promotedCiting(t)
	for _, args := range [][]string{{"show", "plat:N-0002"}, {"show", "plat:N-0002", "--json"}} {
		out := reader.ok(t, args...)
		if !strings.Contains(out, "plat:origin:N-0006") || strings.Contains(out, "plat:N-0006") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
}

// F-0791 crit. 10: an id of the origin does not open, and the reason is that.
func TestShowOfAnOriginID(t *testing.T) {
	reader, plat, _ := promotedCiting(t)
	for _, c := range []struct {
		p  linkedProj
		id string
	}{{reader, "plat:origin:N-0006"}, {reader, "plat:origin:outra:N-0001"}, {plat, "origin:N-0006"}, {reader, "origin:outra:N-0001"}, {plat, "origin:origin:N-0006"}, {reader, "plat:origin:origin:N-0006"}} {
		_, _, err := c.p.run(t, "show", c.id)
		if err == nil || !strings.Contains(err.Error(), "the project the note came from") || strings.Contains(err.Error(), "linked base") || strings.Contains(err.Error(), "not to origin") {
			t.Errorf("show %s: %v", c.id, err)
		}
	}
}

// F-0791 crit. 8
func TestLintAcceptsOriginIDs(t *testing.T) {
	reader, plat, _ := promotedCiting(t)
	reader.newNote(t, "cites what show said", "As plat:origin:N-0006 and origin:N-0001 say.")
	plat.ok(t, "pull")
	plat.ok(t, "note", "supersede", "N-0002", "--reason", "old", "--file", bodyFile(t, "deploys follow origin:N-0001"))
	for _, p := range []linkedProj{reader, plat} {
		// untagged notes of the fixture make lint fail; no citation is a finding
		out, errOut, _ := p.run(t, "lint")
		if all := strings.ToLower(out + errOut); strings.Contains(all, "base-ref") || strings.Contains(all, "base origin") || strings.Contains(all, "broken") {
			t.Errorf("%s:\n%s%s", p.dir, out, errOut)
		}
	}
}

// F-0791 crit. 11
func TestLinkRefusesTheNameOrigin(t *testing.T) {
	reader, _ := promoteFixture(t)
	core := newLinkedProj(t, "core", "core rule")
	_, _, err := reader.run(t, "backend", "link", "origin", core.origin)
	if err == nil || !strings.Contains(err.Error(), "origin:N-0006") {
		t.Fatalf("link: %v", err)
	}
	legacy, base := linkedFixture(t)
	linkByHand(t, legacy, "origin", base)
	legacy.ok(t, "pull")
	for _, args := range [][]string{{"backend", "list"}, {"pull"}} {
		out, errOut, err := legacy.run(t, args...)
		if err != nil || !strings.Contains(out+errOut, "origin:N-0006") {
			t.Errorf("%v: %v\n%s%s", args, err, out, errOut)
		}
	}
	if out := legacy.ok(t, "show", "origin:N-0001"); !strings.Contains(out, "platform rule") {
		t.Errorf("show:\n%s", out)
	}
}

// F-0791 crit. 12
func TestPromoteRefusesALineTheMarkTakesPastTheCap(t *testing.T) {
	reader, plat := promoteFixture(t)
	gist := "N-0001 " + strings.Repeat("x", 153)
	reader.newNote(t, "a rule", "body", "--gist", gist)
	head := plat.head(t)
	out, _, err := reader.run(t, "note", "promote", "N-0002", "--to", "plat", "--yes", "--force")
	if err == nil || !strings.Contains(out, "refused: with origin: before its ids the gist has 167 characters, the cap is 160") || plat.head(t) != head {
		t.Errorf("%v\n%s", err, out)
	}
}
