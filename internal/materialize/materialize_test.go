package materialize

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedBackend creates a plain backend dir (no git) with project.json.
func seedBackend(t testing.TB, modules ...string) string {
	t.Helper()
	dir := t.TempDir()
	if err := store.InitLayout(dir, store.Project{Name: "Demo", Modules: modules}); err != nil {
		t.Fatalf("InitLayout: %v", err)
	}
	return dir
}

var seedTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func addFeature(t *testing.T, backendDir, id, title, module string, state domain.FeatureState, docs map[string]string) {
	t.Helper()
	f := store.Feature{ID: id, Title: title, Module: module, State: state, CreatedAt: seedTime, UpdatedAt: seedTime}
	if err := store.SaveFeature(backendDir, f); err != nil {
		t.Fatalf("SaveFeature %s: %v", id, err)
	}
	for name, body := range docs {
		path := filepath.Join(backendDir, "content", "features", id, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("WriteFile %s/%s: %v", id, name, err)
		}
	}
}

func addDecision(t testing.TB, backendDir, id, title string, state domain.DecisionState, body string) {
	t.Helper()
	d := store.Decision{ID: id, Title: title, State: state, CreatedAt: seedTime, UpdatedAt: seedTime}
	if err := store.SaveDecision(backendDir, d); err != nil {
		t.Fatalf("SaveDecision %s: %v", id, err)
	}
	path := filepath.Join(backendDir, "content", "decisions", id+".md")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("WriteFile %s: %v", path, err)
	}
}

func addReference(t testing.TB, backendDir, id, title string, state domain.ReferenceState, body string) {
	t.Helper()
	r := store.Reference{ID: id, Title: title, State: state, CreatedAt: seedTime, UpdatedAt: seedTime}
	if err := store.SaveReference(backendDir, r); err != nil {
		t.Fatalf("SaveReference %s: %v", id, err)
	}
	path := filepath.Join(backendDir, "content", "references", id+".md")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("WriteFile %s: %v", path, err)
	}
}

func readContext(t *testing.T, docsDir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(docsDir, "CONTEXT.md"))
	if err != nil {
		t.Fatalf("read CONTEXT.md: %v", err)
	}
	return string(data)
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("%s exists, want absent", path)
	} else if !os.IsNotExist(err) {
		t.Fatalf("Stat %s: %v", path, err)
	}
}

func TestMaterializeStateProjection(t *testing.T) {
	backend := seedBackend(t, "finance", "core")
	specBody := "---\ncerne_id: F-0003\n---\n\n# Parcelamento\n\nDividir compras em parcelas.\n"
	addFeature(t, backend, "F-0001", "Login social", "core", domain.StateCandidate,
		map[string]string{"spec.md": "spec F-0001\n"})
	addFeature(t, backend, "F-0002", "Exportar CSV", "core", domain.StateApproved,
		map[string]string{"spec.md": "spec F-0002\n", "plan.md": "plan F-0002\n"})
	addFeature(t, backend, "F-0003", "Parcelamento", "finance", domain.StateInDevelopment,
		map[string]string{"spec.md": specBody, "plan.md": "plan F-0003\n"})
	addFeature(t, backend, "F-0004", "Tema escuro", "core", domain.StateImplemented,
		map[string]string{"spec.md": "spec F-0004\n", "plan.md": "plan F-0004\n", "result.md": "result F-0004\n"})
	addFeature(t, backend, "F-0005", "Upload FTP", "core", domain.StateRejected,
		map[string]string{"spec.md": "spec F-0005\n"})
	addFeature(t, backend, "F-0006", "Senha local", "core", domain.StateSuperseded,
		map[string]string{"spec.md": "spec F-0006\n"})
	addDecision(t, backend, "D-0001", "Usar Postgres", domain.DecisionActive, "decision D-0001\n")
	addDecision(t, backend, "D-0002", "Usar MySQL", domain.DecisionSuperseded, "decision D-0002\n")
	addReference(t, backend, "R-0001", "Mapa do dominio", domain.ReferenceCurrent, "reference R-0001\n")
	addReference(t, backend, "R-0002", "Arquitetura antiga", domain.ReferenceObsolete, "reference R-0002\n")

	docsDir := filepath.Join(t.TempDir(), ".docs")
	manifest, err := Materialize(backend, docsDir, "", false)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}

	// Active-ish features materialized with their existing docs.
	for _, rel := range []string{
		"current/features/F-0001-login-social/spec.md",
		"current/features/F-0002-exportar-csv/spec.md",
		"current/features/F-0002-exportar-csv/plan.md",
		"current/features/F-0003-parcelamento/spec.md",
		"current/features/F-0003-parcelamento/plan.md",
		"current/decisions/D-0001-usar-postgres.md",
		"current/references/R-0001-mapa-do-dominio.md",
	} {
		if _, err := os.Stat(filepath.Join(docsDir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("expected materialized file %s: %v", rel, err)
		}
		if _, ok := manifest[rel]; !ok {
			t.Errorf("manifest missing %s", rel)
		}
	}

	// implemented keeps only its result (F-0555); rejected / superseded never materialize.
	if _, err := os.Stat(filepath.Join(docsDir, "current", "features", "F-0004-tema-escuro", "result.md")); err != nil {
		t.Errorf("implemented result.md not materialized: %v", err)
	}
	mustNotExist(t, filepath.Join(docsDir, "current", "features", "F-0004-tema-escuro", "spec.md"))
	mustNotExist(t, filepath.Join(docsDir, "current", "features", "F-0005-upload-ftp"))
	mustNotExist(t, filepath.Join(docsDir, "current", "features", "F-0006-senha-local"))
	mustNotExist(t, filepath.Join(docsDir, "current", "decisions", "D-0002-usar-mysql.md"))
	mustNotExist(t, filepath.Join(docsDir, "current", "references", "R-0002-arquitetura-antiga.md"))

	ctx := readContext(t, docsDir)

	// The key product guarantee: superseded and rejected absent everywhere.
	for _, banned := range []string{"F-0005", "Upload FTP", "F-0006", "Senha local", "D-0002", "Usar MySQL", "R-0002", "Arquitetura antiga"} {
		if strings.Contains(ctx, banned) {
			t.Errorf("CONTEXT.md leaks %q:\n%s", banned, ctx)
		}
	}

	// Group order: in_development, approved, candidate, implemented.
	for _, pair := range [][2]string{{"F-0003", "F-0002"}, {"F-0002", "F-0001"}, {"F-0001", "F-0004"}} {
		if strings.Index(ctx, pair[0]) >= strings.Index(ctx, pair[1]) {
			t.Errorf("CONTEXT.md order: %s should come before %s:\n%s", pair[0], pair[1], ctx)
		}
	}

	// Implemented row present, state shown, Docs column links the result only.
	if !strings.Contains(ctx, "| F-0004 | implemented |  | core | Tema escuro | [result](current/features/F-0004-tema-escuro/result.md) |") {
		t.Errorf("CONTEXT.md missing implemented row without docs:\n%s", ctx)
	}

	// Manifest hashes: verify one manually.
	wantSum := sha256.Sum256([]byte(specBody))
	if got := manifest["current/features/F-0003-parcelamento/spec.md"]; got != hex.EncodeToString(wantSum[:]) {
		t.Errorf("manifest sha256 = %s, want %s", got, hex.EncodeToString(wantSum[:]))
	}
	if _, ok := manifest["CONTEXT.md"]; !ok {
		t.Errorf("manifest missing CONTEXT.md")
	}
	if _, ok := manifest[".gitkeep"]; ok {
		t.Errorf("manifest must not include .gitkeep")
	}
	// Every manifest entry hashes an existing file with matching content.
	for rel, wantHex := range manifest {
		data, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("manifest entry %s unreadable: %v", rel, err)
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != wantHex {
			t.Errorf("manifest entry %s hash mismatch", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(docsDir, ".gitkeep")); err != nil {
		t.Errorf(".gitkeep missing after materialize: %v", err)
	}
}

// TestMaterializeDoneNotMaterializedButCounted (F-0131 crit. 5, revised by
// E-0005 criterion 1): a done feature yields no .docs/ content files (same as
// implemented) and no roster row — what it delivered is in the code — but the
// map still counts it, with the command that lists it.
func TestMaterializeDoneNotMaterializedButCounted(t *testing.T) {
	backend := seedBackend(t, "core")
	addFeature(t, backend, "F-0001", "Tema escuro", "core", domain.StateDone,
		map[string]string{"spec.md": "spec F-0001\n", "plan.md": "plan F-0001\n", "result.md": "result F-0001\n"})

	docsDir := filepath.Join(t.TempDir(), ".docs")
	manifest, err := Materialize(backend, docsDir, "", false)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}

	mustNotExist(t, filepath.Join(docsDir, "current", "features", "F-0001-tema-escuro"))
	for rel := range manifest {
		if strings.Contains(rel, "F-0001") {
			t.Errorf("manifest leaks done feature content: %s", rel)
		}
	}

	ctx := readContext(t, docsDir)
	if strings.Contains(ctx, "F-0001") || !strings.Contains(ctx, "Not listed: 1 done — 'cerne feature list --state <state>' lists them.") {
		t.Errorf("CONTEXT.md lists the done feature, or does not count it:\n%s", ctx)
	}
}

// TestMaterializeContextOwnerPriority pins F-0204's criterion 5: the
// CONTEXT.md roster row shows owner/priority as "[owner] [pN]" suffixes when
// present, and a feature with neither renders its plain title (no suffix).
func TestMaterializeContextOwnerPriority(t *testing.T) {
	backend := seedBackend(t, "core")
	f1 := store.Feature{ID: "F-0001", Title: "Com dono", Module: "core", State: domain.StateCandidate,
		Owner: "ana", Priority: "p1", CreatedAt: seedTime, UpdatedAt: seedTime}
	if err := store.SaveFeature(backend, f1); err != nil {
		t.Fatalf("SaveFeature F-0001: %v", err)
	}
	f2 := store.Feature{ID: "F-0002", Title: "Sem dono", Module: "core", State: domain.StateCandidate,
		CreatedAt: seedTime, UpdatedAt: seedTime}
	if err := store.SaveFeature(backend, f2); err != nil {
		t.Fatalf("SaveFeature F-0002: %v", err)
	}

	docsDir := filepath.Join(t.TempDir(), ".docs")
	if _, err := Materialize(backend, docsDir, "", false); err != nil {
		t.Fatalf("Materialize: %v", err)
	}

	ctx := readContext(t, docsDir)
	if !strings.Contains(ctx, "| F-0001 | candidate |  | core | Com dono [ana] [p1] |") {
		t.Errorf("CONTEXT.md missing owner/priority suffix:\n%s", ctx)
	}
	if !strings.Contains(ctx, "| F-0002 | candidate |  | core | Sem dono |") {
		t.Errorf("CONTEXT.md row without owner/priority should render the plain title:\n%s", ctx)
	}
}

func TestMaterializeScope(t *testing.T) {
	backend := seedBackend(t, "finance", "core")
	addFeature(t, backend, "F-0001", "Parcelamento", "finance", domain.StateInDevelopment,
		map[string]string{"spec.md": "spec F-0001\n"})
	addFeature(t, backend, "F-0002", "Tema escuro", "core", domain.StateCandidate,
		map[string]string{"spec.md": "spec F-0002\n"})
	addDecision(t, backend, "D-0001", "Usar Postgres", domain.DecisionActive, "decision D-0001\n")
	addReference(t, backend, "R-0001", "Mapa do dominio", domain.ReferenceCurrent, "reference R-0001\n")

	docsDir := filepath.Join(t.TempDir(), ".docs")
	manifest, err := Materialize(backend, docsDir, "finance", false)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}

	if _, ok := manifest["current/features/F-0001-parcelamento/spec.md"]; !ok {
		t.Errorf("scoped feature missing from manifest: %v", manifest)
	}
	mustNotExist(t, filepath.Join(docsDir, "current", "features", "F-0002-tema-escuro"))

	ctx := readContext(t, docsDir)
	if strings.Contains(ctx, "F-0002") || strings.Contains(ctx, "Tema escuro") {
		t.Errorf("CONTEXT.md leaks out-of-scope feature:\n%s", ctx)
	}
	// Decisions and references are project-wide: always included (a
	// reference as a count since E-0005, its file still materialized).
	for _, want := range []string{"D-0001", "1 current reference"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("CONTEXT.md missing project-wide entry %s:\n%s", want, ctx)
		}
	}
	if _, ok := manifest["current/references/R-0001-mapa-do-dominio.md"]; !ok {
		t.Errorf("project-wide reference not materialized: %v", manifest)
	}
}

func TestMaterializeSlugCollision(t *testing.T) {
	backend := seedBackend(t)
	addFeature(t, backend, "F-0001", "Backup", "", domain.StateCandidate,
		map[string]string{"spec.md": "spec F-0001\n"})
	addFeature(t, backend, "F-0002", "Backup", "", domain.StateCandidate,
		map[string]string{"spec.md": "spec F-0002\n"})

	docsDir := filepath.Join(t.TempDir(), ".docs")
	manifest, err := Materialize(backend, docsDir, "", false)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	for _, rel := range []string{
		"current/features/F-0001-backup/spec.md",
		"current/features/F-0002-backup/spec.md",
	} {
		if _, ok := manifest[rel]; !ok {
			t.Errorf("manifest missing %s (same title must not collide): %v", rel, manifest)
		}
	}
}

// TestEntryNameCapsLongTitle guards the ENAMETOOLONG regression: a title long
// enough that its slug overflows NAME_MAX (255 bytes) must yield a capped name so
// the on-disk file (name + ".md") and feature dir stay materializable on macOS /
// Linux. Before the cap, such an entry made `cerne pull` abort, blocking the whole
// snapshot for everyone on a 255-byte-NAME_MAX filesystem.
func TestEntryNameCapsLongTitle(t *testing.T) {
	longTitle := strings.Repeat("identity ui catchall layout dead code ", 20) // slugifies to >700 bytes
	name := entryName("N-0037", longTitle)

	if got := len(name + ".md"); got > 255 {
		t.Fatalf("entry file name %d bytes, want <=255 (NAME_MAX)", got)
	}
	if len(name) > maxEntryName {
		t.Fatalf("entryName len %d, want <=%d", len(name), maxEntryName)
	}
	if !strings.HasPrefix(name, "N-0037-") {
		t.Fatalf("entryName %q must keep the ID prefix (uniqueness)", name)
	}
	if strings.HasSuffix(name, "-") {
		t.Fatalf("entryName %q must not end in a hyphen", name)
	}

	// Short titles round-trip unchanged.
	if got, want := entryName("F-0001", "Identity Service"), "F-0001-identity-service"; got != want {
		t.Fatalf("entryName(short) = %q, want %q", got, want)
	}
	// A title that slugifies to nothing falls back to the bare ID.
	if got := entryName("D-0001", "!!!"); got != "D-0001" {
		t.Fatalf("entryName(empty slug) = %q, want D-0001", got)
	}
}

func TestMaterializeContextGolden(t *testing.T) {
	backend := seedBackend(t, "finance", "core")
	addFeature(t, backend, "F-0001", "Parcelamento", "finance", domain.StateInDevelopment,
		map[string]string{"spec.md": "spec F-0001\n", "plan.md": "plan F-0001\n"})
	addFeature(t, backend, "F-0002", "Tema escuro", "core", domain.StateImplemented,
		map[string]string{"spec.md": "spec F-0002\n"})
	addDecision(t, backend, "D-0001", "Usar Postgres", domain.DecisionActive, "decision D-0001\n")

	docsDir := filepath.Join(t.TempDir(), ".docs")
	if _, err := Materialize(backend, docsDir, "", false); err != nil {
		t.Fatalf("Materialize: %v", err)
	}

	want := `# Demo — current state

> Generated by cerne. Do not edit: run 'cerne pull' to update.
> History and superseded documents: 'cerne search'.
> For "why/how we decided X", use 'cerne ask "<question>"' — a synthesized, cited answer, no need to open file by file.

## Features

| ID | State | Epic | Module | Title | Docs |
|---|---|---|---|---|---|
| F-0001 | in_development |  | finance | Parcelamento | [spec](current/features/F-0001-parcelamento/spec.md), [plan](current/features/F-0001-parcelamento/plan.md) |
| F-0002 | implemented |  | core | Tema escuro |  |

## Epics

_None._

## Active decisions

- [D-0001 — Usar Postgres](current/decisions/D-0001-usar-postgres.md)

## Runbooks

_None._

## Knowledge

_None._
`
	if got := readContext(t, docsDir); got != want {
		t.Errorf("CONTEXT.md mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestMaterializeContextEpics(t *testing.T) {
	backend := seedBackend(t)
	save := func(f store.Feature) {
		t.Helper()
		f.CreatedAt, f.UpdatedAt = seedTime, seedTime
		if err := store.SaveFeature(backend, f); err != nil {
			t.Fatalf("SaveFeature %s: %v", f.ID, err)
		}
	}
	save(store.Feature{ID: "F-0001", Title: "Revamp de assinaturas", State: domain.StateInDevelopment})
	save(store.Feature{ID: "F-0002", Title: "Tela de planos", Parent: "F-0001", State: domain.StateImplemented})
	save(store.Feature{ID: "F-0003", Title: "Cobrança recorrente", Parent: "F-0001", State: domain.StateApproved})
	save(store.Feature{ID: "F-0004", Title: "Ideia descartada", Parent: "F-0001", State: domain.StateRejected})
	save(store.Feature{ID: "F-0005", Title: "Feature solta", State: domain.StateCandidate})

	docsDir := filepath.Join(t.TempDir(), ".docs")
	if _, err := Materialize(backend, docsDir, "", false); err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	ctx := readContext(t, docsDir)

	// Épico column carries the parent ID on a child row.
	if !strings.Contains(ctx, "| F-0003 | approved | F-0001 |  | Cobrança recorrente |  |") {
		t.Errorf("missing child row with Épico column:\n%s", ctx)
	}
	// Épicos breakdown: progress counts only live children (rejected excluded → 1/2).
	if !strings.Contains(ctx, "### F-0001 — Revamp de assinaturas (1/2 implemented)") {
		t.Errorf("missing epic heading with progress:\n%s", ctx)
	}
	for _, want := range []string{
		"- F-0002 — Tela de planos (implemented)",
		"- F-0003 — Cobrança recorrente (approved)",
	} {
		if !strings.Contains(ctx, want) {
			t.Errorf("missing epic child %q:\n%s", want, ctx)
		}
	}
	if strings.Contains(ctx, "Ideia descartada") {
		t.Errorf("rejected child leaked into CONTEXT.md:\n%s", ctx)
	}
	if strings.Contains(ctx, "### F-0005") {
		t.Errorf("non-epic F-0005 rendered as an epic:\n%s", ctx)
	}
}

func addNote(t testing.TB, backendDir, id, title string, state domain.NoteState, body string) {
	t.Helper()
	n := store.Note{ID: id, Title: title, State: state, CreatedAt: seedTime, UpdatedAt: seedTime}
	if err := store.SaveNote(backendDir, n); err != nil {
		t.Fatalf("SaveNote %s: %v", id, err)
	}
	path := filepath.Join(backendDir, "content", "notes", id+".md")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("WriteFile %s: %v", path, err)
	}
}

func TestMaterializeNotes(t *testing.T) {
	backend := seedBackend(t)
	addNote(t, backend, "N-0001", "go-git ignora ssh config", domain.NoteActive,
		"---\ncerne_id: N-0001\n---\n\nUse key-file fallback.\n")
	addNote(t, backend, "N-0002", "Conhecimento velho", domain.NoteSuperseded,
		"---\ncerne_id: N-0002\n---\n\nObsoleto.\n")

	docsDir := filepath.Join(t.TempDir(), ".docs")
	manifest, err := Materialize(backend, docsDir, "", false)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	ctx := readContext(t, docsDir)

	// Active note is materialized and counted under Knowledge (E-0005: no
	// line per note, the group search instead).
	if !strings.Contains(ctx, "## Knowledge\n\n1 active note, 0 current references.\nPull the notes of a group: cerne note list --component a,b,c") {
		t.Errorf("CONTEXT.md missing the active note count under Knowledge:\n%s", ctx)
	}
	rel := "current/notes/N-0001-go-git-ignora-ssh-config.md"
	if _, ok := manifest[rel]; !ok {
		t.Errorf("manifest missing materialized active note %s: %v", rel, manifest)
	}
	if _, err := os.Stat(filepath.Join(docsDir, filepath.FromSlash(rel))); err != nil {
		t.Errorf("active note not written to .docs/current/notes/: %v", err)
	}

	// Superseded note is history: never materialized nor listed.
	if strings.Contains(ctx, "N-0002") {
		t.Errorf("superseded note leaked into CONTEXT.md:\n%s", ctx)
	}
	if _, ok := manifest["current/notes/N-0002-conhecimento-velho.md"]; ok {
		t.Errorf("superseded note materialized:\n%v", manifest)
	}
}

func TestMaterializeEmptyBackend(t *testing.T) {
	backend := seedBackend(t)
	docsDir := filepath.Join(t.TempDir(), ".docs")
	manifest, err := Materialize(backend, docsDir, "", false)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	ctx := readContext(t, docsDir)
	for _, want := range []string{
		"## Features\n\n_None._\n",
		"## Epics\n\n_None._\n",
		"## Active decisions\n\n_None._\n",
		"## Knowledge\n\n_None._\n",
	} {
		if !strings.Contains(ctx, want) {
			t.Errorf("CONTEXT.md missing empty section %q:\n%s", want, ctx)
		}
	}
	if len(manifest) != 1 {
		t.Errorf("manifest = %v, want only CONTEXT.md", manifest)
	}
}

func TestMaterializeEntryWithoutContentDoc(t *testing.T) {
	backend := seedBackend(t)
	// Active decision whose content doc is missing in the backend: listed
	// as plain text (no dead link), nothing materialized for it.
	d := store.Decision{ID: "D-0001", Title: "Usar Postgres", State: domain.DecisionActive, CreatedAt: seedTime, UpdatedAt: seedTime}
	if err := store.SaveDecision(backend, d); err != nil {
		t.Fatalf("SaveDecision: %v", err)
	}

	docsDir := filepath.Join(t.TempDir(), ".docs")
	manifest, err := Materialize(backend, docsDir, "", false)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	ctx := readContext(t, docsDir)
	if !strings.Contains(ctx, "- D-0001 — Usar Postgres\n") {
		t.Errorf("CONTEXT.md missing plain bullet for content-less decision:\n%s", ctx)
	}
	if strings.Contains(ctx, "](current/decisions/") {
		t.Errorf("CONTEXT.md links a decision with no materialized content:\n%s", ctx)
	}
	if _, ok := manifest["current/decisions/D-0001-usar-postgres.md"]; ok {
		t.Errorf("manifest tracks a file that was never written: %v", manifest)
	}
}

func TestMaterializeWipesSupersededOnRerun(t *testing.T) {
	backend := seedBackend(t)
	addFeature(t, backend, "F-0001", "Login social", "", domain.StateInDevelopment,
		map[string]string{"spec.md": "spec F-0001\n", "plan.md": "plan F-0001\n"})

	docsDir := filepath.Join(t.TempDir(), ".docs")
	if _, err := Materialize(backend, docsDir, "", false); err != nil {
		t.Fatalf("first Materialize: %v", err)
	}
	featureDir := filepath.Join(docsDir, "current", "features", "F-0001-login-social")
	if _, err := os.Stat(filepath.Join(featureDir, "spec.md")); err != nil {
		t.Fatalf("spec.md after first run: %v", err)
	}

	// Feature transitions to superseded: re-running must remove its dir.
	f, err := store.LoadFeature(backend, "F-0001")
	if err != nil {
		t.Fatalf("LoadFeature: %v", err)
	}
	f.State = domain.StateSuperseded
	if err := store.SaveFeature(backend, f); err != nil {
		t.Fatalf("SaveFeature: %v", err)
	}

	manifest, err := Materialize(backend, docsDir, "", false)
	if err != nil {
		t.Fatalf("second Materialize: %v", err)
	}
	mustNotExist(t, featureDir)
	if strings.Contains(readContext(t, docsDir), "F-0001") {
		t.Errorf("CONTEXT.md still mentions superseded F-0001")
	}
	for rel := range manifest {
		if strings.Contains(rel, "F-0001") {
			t.Errorf("manifest still tracks %s", rel)
		}
	}
}

// F-0724 crit. 1, 2: a pull keeps the requests and answers waiting in the
// .pending folder of each area, and still clears everything else, a linked
// folder included, without following the link.
func TestMaterializeKeepsPendingAnswers(t *testing.T) {
	backend := seedBackend(t)
	docsDir := filepath.Join(t.TempDir(), ".docs")
	elsewhere := filepath.Join(t.TempDir(), "links")
	write := func(p string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("kept"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	var keep, clear []string
	for _, rel := range []string{"dream/.pending/notes-1.json", "import/.pending/plan.json", "wiki/.pending/modules/finance.md"} {
		keep = append(keep, write(filepath.Join(docsDir, filepath.FromSlash(rel))))
	}
	for _, rel := range []string{"wiki/old.md", "wiki/modules/old.md", "dream/x.md", "current/.pending/x.md", "current/notes/N-0099-x.md", "other/.pending/x", ".pending/x", "old.md"} {
		clear = append(clear, write(filepath.Join(docsDir, filepath.FromSlash(rel))))
	}
	target := write(filepath.Join(elsewhere, "mine.md"))
	if err := os.Symlink(elsewhere, filepath.Join(docsDir, "links")); err != nil {
		t.Skip("no symlinks here")
	}
	manifest, err := Materialize(backend, docsDir, "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range append(keep, target) {
		if got, err := os.ReadFile(p); err != nil || string(got) != "kept" {
			t.Errorf("%s = %q, %v; want it kept", p, got, err)
		}
	}
	for _, p := range append(clear, filepath.Join(docsDir, "links")) {
		mustNotExist(t, p)
	}
	for rel := range manifest {
		if strings.Contains(rel, ".pending") {
			t.Errorf("the manifest tracks %s", rel)
		}
	}

	// A .docs that is itself a link is replaced, never emptied through it.
	linked := filepath.Join(t.TempDir(), ".docs")
	if err := os.Symlink(elsewhere, linked); err != nil {
		t.Fatal(err)
	}
	if _, err := Materialize(backend, linked, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("a linked .docs was emptied: %v", err)
	}
}
