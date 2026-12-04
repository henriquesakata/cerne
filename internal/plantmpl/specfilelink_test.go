package plantmpl

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// B-0103: spec.md sits next to this document both in .docs/ (F-NNNN-<slug>/)
// and in the backend (content/features/<id>/), so the guide asks for ./spec.md;
// ../<id>/spec.md broke in .docs/, where the folder carries the slug.
func TestGuideLinksSpecInSameFolder(t *testing.T) {
	for _, lang := range []doclang.Lang{doclang.PT, doclang.EN} {
		stub := StubIn(lang, "Title")
		if !strings.Contains(stub, "(./spec.md)") || strings.Contains(stub, "../<id>/spec.md") {
			t.Errorf("%s stub: the spec link guide must ask for ./spec.md, not ../<id>/spec.md", lang)
		}
	}
}
