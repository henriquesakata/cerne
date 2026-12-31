package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0775 crit. 1, 2, 3: every bad field comes back in one list, each with the
// option that solves it and the accepted values, and nothing is written.
func TestCreateListsEveryRefusal(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t, "core", "web")
	if _, err := CreateFeature(repoDir, projDir, "Base", "core", "", nil, []string{"testing"}); err != nil {
		t.Fatal(err)
	}
	head, _ := gitback.HeadSHA(origin)
	next, _ := store.NextID(repoDir, "F")

	_, err := CreateLike(repoDir, projDir, "F", "Outra", "nope", "F-9999", "F-8888",
		[]string{"bogus", "code", "wrong"}, []string{"tests"}, []string{"C-9999"}, "", false, "", "p9", "", HoldAsk{}, []string{"I-9999", "zzz"})
	if err == nil {
		t.Fatal("want a refusal")
	}
	msg := err.Error()
	for _, want := range []string{
		"10 problems, nothing was created. Fix them all in one run:\n- ",
		"\n- --facet: unknown facet: bogus (one of ",
		"\n- --facet: unknown facet: wrong (one of ",
		"\n- --priority: invalid priority: p9 (valid: p0, p1, p2, p3)",
		"\n- --module: module \"nope\" does not exist in the project (modules: core, web)",
		"C-9999",
		"\n- --link: cannot link at birth: I-9999 does not exist",
		"\n- --link: cannot link at birth: \"zzz\"",
		"\n- --parent: parent feature (epic) not found: F-9999",
		"\n- --fixes: the feature it fixes was not found: F-8888",
		"\n- --component: ",
		`the existing "testing"`,
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	for _, is := range []error{domain.ErrUnknownFacet, domain.ErrInvalidPriority, ErrUnknownCapability, ErrBirthLink, ErrParentNotFound, ErrFixesNotFound, ErrNearComponent} {
		if !errors.Is(err, is) {
			t.Errorf("errors.Is(%v) = false", is)
		}
	}
	var near *NearComponentError
	if !errors.As(err, &near) {
		t.Error("errors.As(NearComponentError) = false")
	}
	if h, _ := gitback.HeadSHA(origin); h != head {
		t.Error("a refused creation moved the backend")
	}
	if n, _ := store.NextID(repoDir, "F"); n != next {
		t.Errorf("next id = %s, want %s", n, next)
	}
}

// F-0775 crit. 1: the similar card is in the same list, indented under its
// line; a duplicate title does not also list the similar card.
func TestCreateListsSimilarCardOnce(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t, "core", "web")
	if _, err := CreateFeature(repoDir, projDir, "Exportar relatório em CSV", "core", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	_, err := CreateFeature(repoDir, projDir, "Exportar relatório em CSV agora", "", "", nil, nil)
	if !errors.Is(err, ErrSimilarExists) || !strings.Contains(err.Error(), "2 problems") || !strings.Contains(err.Error(), "\n    F-0001") {
		t.Fatalf("err = %v, want module and the similar card, indented", err)
	}
	_, err = CreateFeature(repoDir, projDir, "Exportar relatório em CSV", "", "", nil, nil)
	if !errors.Is(err, ErrDuplicateTitle) || errors.Is(err, ErrSimilarExists) || !strings.Contains(err.Error(), "2 problems") {
		t.Fatalf("err = %v, want module and the duplicate title only", err)
	}
}

// F-0775 crit. 7: one problem comes back as today's error, unwrapped.
func TestCreateSingleRefusalUnchanged(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t, "core", "web")
	_, err := CreateFeature(repoDir, projDir, "X", "", "", nil, nil)
	if want := "--module is required in this project (modules: core, web)"; err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

// F-0775 crit. 7: a backend that cannot be synced does not hide what is
// already known to be wrong with the request.
func TestKnownRefusalSurvivesFailedSync(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	gitOut(t, repoDir, "checkout", "-q", "-b", "elsewhere")
	if _, err := CreateFeature(repoDir, projDir, "X", "", "", nil, nil); !errors.Is(err, gitback.ErrBranchMismatch) {
		t.Fatalf("fixture: err = %v, want the sync to fail", err)
	}
	_, err := CreateFeature(repoDir, projDir, "X", "", "", []string{"bogus"}, nil)
	if !errors.Is(err, domain.ErrUnknownFacet) || errors.Is(err, gitback.ErrBranchMismatch) {
		t.Fatalf("err = %v, want the facet refusal", err)
	}
}
