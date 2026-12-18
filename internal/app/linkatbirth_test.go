package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// linkFixture is a backend with the origin F-0001, the active idea I-0001
// (informed by a reference) and the open pending P-0001.
func linkFixture(t *testing.T) (repoDir, projDir string) {
	t.Helper()
	repoDir, projDir, _ = newFeatureBackend(t)
	if _, err := CreateFeature(repoDir, projDir, "Origem", "", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateIdea(repoDir, projDir, "Uma ideia", "corpo", nil, nil, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := CreatePending(repoDir, projDir, "Uma pendência", "", "F-0001", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	return repoDir, projDir
}

// F-0647 crit. 9: --link I-0001,P-0001 creates the card already linked, in one commit.
func TestLinkAtBirth(t *testing.T) {
	repoDir, projDir := linkFixture(t)
	ref, err := CreateExternalReference(repoDir, projDir, "Fonte", "http://a", "c", []string{"I-0001"}, nil, nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	before := commits(t, repoDir)
	f, err := CreateLike(repoDir, projDir, "F", "Nasce ligada", "", "", "", nil, nil, nil, "", false, "", "", "", []string{"i-0001", "P-0001", "I-0001"})
	if err != nil {
		t.Fatalf("CreateLike: %v", err)
	}
	if got := commits(t, repoDir) - before; got != 1 {
		t.Fatalf("%d commits, want 1", got)
	}
	i, _ := store.LoadIdea(repoDir, "I-0001")
	p, _ := store.LoadPending(repoDir, "P-0001")
	if i.State != domain.IdeaPromoted || i.PromotedTo != f.ID || p.State != domain.PendingPromoted || p.PromotedTo != f.ID {
		t.Fatalf("idea %+v pending %+v, want both promoted to %s", i, p, f.ID)
	}
	got, _ := store.LoadFeature(repoDir, f.ID)
	if got.FromIdea != "I-0001" {
		t.Fatalf("from_idea = %q", got.FromIdea)
	}
	if r, _ := store.LoadReference(repoDir, ref.ID); !slices.Contains(r.Informs, f.ID) {
		t.Fatalf("reference informs %v, want %s carried", r.Informs, f.ID)
	}
	// the linked items are out of the related list
	items, more, err := RelatedToCard(repoDir, "Uma ideia", "Uma ideia uma pendência corpo", nil)
	if err != nil || len(items) != 0 || more != 0 {
		t.Fatalf("related after link: %v %d %v", items, more, err)
	}
}

// F-0647 crit. 10: a bad id refuses before an id is spent; nothing is written.
func TestLinkAtBirthRefuses(t *testing.T) {
	repoDir, projDir := linkFixture(t)
	if _, err := DropIdea(repoDir, projDir, "I-0001", "nao serve"); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateIdea(repoDir, projDir, "Outra", "", nil, nil, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolvePending(repoDir, projDir, "P-0001"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ link, want string }{
		{"X-1", "X-1"},
		{"I-9999", "I-9999"},
		{"I-0001", "dropped"},
		{"P-0001", "resolved"},
		{"I-0002,F-0001", "F-0001"},
	} {
		head, n := backendHead(t, repoDir), commits(t, repoDir)
		_, err := CreateLike(repoDir, projDir, "F", "Nao nasce", "", "", "", nil, nil, nil, "", false, "", "", "", strings.Split(tc.link, ","))
		if !errors.Is(err, ErrBirthLink) || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want ErrBirthLink naming %q", tc.link, err, tc.want)
		}
		if backendHead(t, repoDir) != head || commits(t, repoDir) != n {
			t.Fatalf("%s: the backend moved", tc.link)
		}
	}
	f, err := CreateLike(repoDir, projDir, "F", "Nasce depois", "", "", "", nil, nil, nil, "", false, "", "", "", nil)
	if err != nil || f.ID != "F-0002" {
		t.Fatalf("next id spent: %v %v", f.ID, err)
	}
}
