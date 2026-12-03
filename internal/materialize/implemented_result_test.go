package materialize

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func TestImplementedFeatureProjectsOnlyResult(t *testing.T) {
	backend := seedBackend(t, "core")
	addFeature(t, backend, "F-0001", "Tema escuro", "core", domain.StateImplemented,
		map[string]string{"spec.md": "spec\n", "plan.md": "plan\n", "result.md": "result\n"})
	docsDir := filepath.Join(t.TempDir(), ".docs")
	manifest, err := Materialize(backend, docsDir, "", false)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(docsDir, "current", "features", "F-0001-tema-escuro")
	// F-0555 crit. 1
	if b, err := os.ReadFile(filepath.Join(dir, "result.md")); err != nil || string(b) != "result\n" {
		t.Fatalf("result.md not materialized: %q %v", b, err)
	}
	if _, ok := manifest["current/features/F-0001-tema-escuro/result.md"]; !ok {
		t.Errorf("manifest missing result.md")
	}
	// F-0555 crit. 2
	mustNotExist(t, filepath.Join(dir, "spec.md"))
	mustNotExist(t, filepath.Join(dir, "plan.md"))
	if ctx := readContext(t, docsDir); !strings.Contains(ctx, "[result](current/features/F-0001-tema-escuro/result.md)") ||
		strings.Contains(ctx, "[spec]") {
		t.Errorf("CONTEXT.md docs cell wrong:\n%s", ctx)
	}
}

func TestDoneFeatureLeavesDocsOnNextMaterialize(t *testing.T) {
	backend := seedBackend(t, "core")
	addFeature(t, backend, "F-0001", "Tema escuro", "core", domain.StateImplemented,
		map[string]string{"result.md": "result\n"})
	docsDir := filepath.Join(t.TempDir(), ".docs")
	if _, err := Materialize(backend, docsDir, "", false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(docsDir, "current", "features", "F-0001-tema-escuro")
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("implemented dir missing: %v", err)
	}
	addFeature(t, backend, "F-0001", "Tema escuro", "core", domain.StateDone, nil)
	if _, err := Materialize(backend, docsDir, "", false); err != nil {
		t.Fatal(err)
	}
	// F-0555 crit. 6
	mustNotExist(t, dir)
}

func TestStatsCountsImplementedResultAsCurrent(t *testing.T) {
	backend := seedBackend(t, "core")
	addFeature(t, backend, "F-0001", "Tema escuro", "core", domain.StateImplemented,
		map[string]string{"spec.md": "spec-spec\n", "plan.md": "plan\n", "result.md": "result\n"})
	s, err := ComputeStats(backend)
	if err != nil {
		t.Fatal(err)
	}
	k := s.Kinds["feature"]
	if k.CurrentCount != 1 || k.CurrentBytes != len("result\n") {
		t.Errorf("current = %d feature(s), %d bytes; want 1, %d", k.CurrentCount, k.CurrentBytes, len("result\n"))
	}
}

var _ = store.Feature{}
