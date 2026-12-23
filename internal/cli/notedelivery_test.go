package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

func deliveries(t *testing.T, repoDir, id string) int {
	t.Helper()
	return app.NoteDeliveries(filepath.Dir(repoDir))[id].Count
}

// F-0572 crit. 1: the edit gate records the note it showed. E-0009 crit. 2
func TestNoteDeliveryEdit(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer")
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"t", "run infra/release.sh"}})
	in := editJSON(t, "sess-a", projDir, "infra/release.sh")
	for i := 0; i < 2; i++ { // the second edit shows nothing new and records nothing
		if _, err := execCerneStdin(t, in, "hook", "work-gate"); err != nil {
			t.Fatal(err)
		}
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 1 {
		t.Fatalf("deliveries = %d, want 1", n)
	}
}

// F-0572 crit. 1: the bash trigger records its note.
func TestNoteDeliveryBash(t *testing.T) {
	projDir, repoDir := toolNotesProject(t, []string{"Tag on the merge commit", "bash:git tag"})
	noSSH(t)
	if _, err := execCerneStdin(t, bashJSON(t, "sess-a", projDir, "git tag v1"), "hook", "tool-notes"); err != nil {
		t.Fatal(err)
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 1 {
		t.Fatalf("deliveries = %d, want 1", n)
	}
}

// B-0110: the bash channel logs the note's trigger words, never the command.
func TestNoteDeliveryBashTargetIsTriggerNotCommand(t *testing.T) {
	projDir, repoDir := toolNotesProject(t, []string{"Use the token helper", "bash:curl"})
	noSSH(t)
	cmd := `curl -d segredo123 https://exemplo.invalid`
	if _, err := execCerneStdin(t, bashJSON(t, "sess-a", projDir, cmd), "hook", "tool-notes"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "segredo123") {
		t.Fatalf("log holds the command: %s", raw)
	}
	var d struct{ Target string }
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &d); err != nil || d.Target != "curl" {
		t.Fatalf("target = %q (%v), want curl; log: %s", d.Target, err, raw)
	}
}

// F-0572 crit. 1: the prompt reminder records its note.
func TestNoteDeliveryReminder(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedEditNotes(t, repoDir, map[string][2]string{
		"N-0001": {"Webhook do cliente retorna timeout após deploy", "body"},
	})
	if _, err := execCerneStdin(t, promptJSON(t, "sess-a", projDir, promptSymptom), "hook", "prompt-notes"); err != nil {
		t.Fatal(err)
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 1 {
		t.Fatalf("deliveries = %d, want 1", n)
	}
}

// F-0572 crit. 1: the task package (cerne context) and the binding index
// (printTaskIndex) record the notes they list.
func TestNoteDeliveryContext(t *testing.T) {
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	if n := deliveries(t, repoDir, "N-0001"); n != 0 {
		t.Fatalf("before: %d", n)
	}
	if out, err := execCerne(t, "context", "F-0001", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 1 {
		t.Fatalf("after context: %d, want 1", n)
	}
	printTaskIndex(io.Discard, projDir, repoDir, "F-0001", "", true) // what feature start, work start and handoff take print
	if n := deliveries(t, repoDir, "N-0001"); n != 2 {
		t.Fatalf("after the binding index: %d, want 2", n)
	}
}

// F-0572 crit. 4: note list and note show carry the count and the last delivery. E-0009 crit. 2
func TestNoteDeliveryInListAndShow(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Served", "b"}, "N-0002": {"Silent", "b"}})
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cache := filepath.Dir(repoDir)
	app.RecordNoteDeliveries(cache, at.Add(-time.Hour), app.DeliveryEdit, "a.go", "s", []string{"N-0001"})
	app.RecordNoteDeliveries(cache, at, app.DeliveryReminder, "", "s", []string{"N-0001"})

	out, err := execCerne(t, "note", "list", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "deliveries 2 · last 2026-12-05T10:00:00Z") || !strings.Contains(out, "deliveries 0") {
		t.Fatalf("list:\n%s", out)
	}
	out, err = execCerne(t, "note", "list", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Notes []struct {
			ID           string `json:"id"`
			Deliveries   int    `json:"deliveries"`
			LastDelivery string `json:"last_delivery"`
		} `json:"notes"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	for _, n := range got.Notes {
		switch n.ID {
		case "N-0001":
			if n.Deliveries != 2 || n.LastDelivery != "2026-12-05T10:00:00Z" {
				t.Fatalf("N-0001 = %+v", n)
			}
		case "N-0002":
			if n.Deliveries != 0 || n.LastDelivery != "" {
				t.Fatalf("N-0002 = %+v", n)
			}
		}
	}
	out, err = execCerne(t, "note", "show", "N-0001", "--dir", projDir)
	if err != nil || !strings.Contains(out, "deliveries: 2\nlast delivery: 2026-12-05T10:00:00Z\n") {
		t.Fatalf("show: %v\n%s", err, out)
	}
	out, err = execCerne(t, "note", "show", "N-0001", "--json", "--dir", projDir)
	if err != nil || !strings.Contains(out, `"deliveries": 2`) || !strings.Contains(out, `"last_delivery": "2026-12-05T10:00:00Z"`) {
		t.Fatalf("show json: %v\n%s", err, out)
	}
}

// BenchmarkNoteDelivery measures the edit hook delivering one note with the
// log writing and with the log blocked (a directory sits where the file goes),
// each iteration under a fresh session so the note is delivered every time.
// F-0572 crit. 3: the difference of the medians must stay within 5 ms.
func BenchmarkNoteDelivery(b *testing.B) {
	for _, mode := range []string{"without", "with"} {
		b.Run(mode, func(b *testing.B) {
			projDir, _, repoDir := setupProject(b)
			seedEditNotes(b, repoDir, map[string][2]string{"N-0001": {"t", "run infra/release.sh"}})
			if mode == "without" {
				if err := os.Mkdir(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"), 0o755); err != nil {
					b.Fatal(err)
				}
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				in := editJSON(b, fmt.Sprintf("sess-%d", i), projDir, "infra/release.sh")
				b.StartTimer()
				if out, err := execCerneStdin(b, in, "hook", "work-gate"); err != nil || !strings.Contains(out, "N-0001") {
					b.Fatalf("%v %q", err, out)
				}
			}
		})
	}
}

// F-0692 crit. 2: the binding index records the session, so a later read of
// the note matches its delivery.
func TestBindingIndexDeliveryCarriesTheSession(t *testing.T) {
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	t.Setenv("CERNE_SESSION", "sess-bind")
	printTaskIndex(io.Discard, projDir, repoDir, "F-0001", "", true)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"session":"sess-bind"`) {
		t.Fatalf("delivery without the session: %s", raw)
	}
}

// F-0692 crit. 1: show and note show of a note leave a use line for the
// session; a show of a feature, or one with no session, leaves none.
func TestShowOfANoteRecordsItsUse(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Served", "b"}})
	cache := filepath.Dir(repoDir)
	if _, err := execCerne(t, "show", "N-0001", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	if got := app.NoteDeliveries(cache)["N-0001"]; got.Spontaneous != 0 {
		t.Fatalf("a read with no session recorded a use: %+v", got)
	}
	t.Setenv("CERNE_SESSION", "sess-use")
	// F-0721 crit. 3: a person's own read in a shell that carries a session.
	t.Setenv("CERNE_ACTOR", "human")
	for _, args := range [][]string{{"show", "N-0001"}, {"note", "show", "N-0001"}} {
		if _, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
			t.Fatal(err)
		}
	}
	if got := app.NoteDeliveries(cache)["N-0001"]; got.Spontaneous != 0 {
		t.Fatalf("a person's read recorded a use: %+v", got)
	}
	t.Setenv("CERNE_ACTOR", "agent")
	for _, args := range [][]string{{"show", "N-0001"}, {"note", "show", "N-0001"}, {"show", "F-0001"}} {
		if _, err := execCerne(t, append(args, "--dir", projDir)...); err != nil && args[1] != "F-0001" {
			t.Fatal(err)
		}
	}
	if got := app.NoteDeliveries(cache)["N-0001"]; got.Spontaneous != 2 {
		t.Fatalf("uses = %+v, want 2 spontaneous reads", got)
	}
	raw, _ := os.ReadFile(filepath.Join(cache, "notedelivery.ndjson"))
	if strings.Contains(string(raw), "F-0001") {
		t.Fatalf("a feature show left a line: %s", raw)
	}
}

// F-0692 crit. 3: note show and note list --json say, per channel, how many
// deliveries were used, and the spontaneous reads apart; a log with no use
// line says nothing about use.
func TestNoteShowAndListCarryDeliveredAndUsed(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Served", "b"}, "N-0002": {"Other", "b"}})
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cache := filepath.Dir(repoDir)
	app.RecordNoteDeliveries(cache, at, app.DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	app.RecordNoteDeliveries(cache, at.Add(time.Minute), app.DeliveryReminder, "", "s1", []string{"N-0001", "N-0002"})

	out, err := execCerne(t, "note", "show", "N-0001", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "used") || strings.Contains(out, "spontaneous") {
		t.Fatalf("a log with no use line says something about use:\n%s", out)
	}
	if out, err = execCerne(t, "note", "list", "--json", "--dir", projDir); err != nil || strings.Contains(out, `"used`) || strings.Contains(out, "spontaneous") {
		t.Fatalf("list json before the measure: %v\n%s", err, out)
	}

	app.RecordNoteUse(cache, "N-0001", "s1", at.Add(2*time.Minute))
	app.RecordNoteUse(cache, "N-0001", "s9", at.Add(3*time.Minute))
	out, err = execCerne(t, "note", "show", "N-0001", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"by channel: edit 1 (used 0) · prompt reminder 1 (used 1)", "used after delivery: 1 of 2", "spontaneous reads: 1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	out, err = execCerne(t, "note", "list", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Notes []struct {
			ID            string         `json:"id"`
			Deliveries    int            `json:"deliveries"`
			Used          *int           `json:"used"`
			UsedByChannel map[string]int `json:"used_by_channel"`
			Spontaneous   *int           `json:"spontaneous_reads"`
		} `json:"notes"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	for _, n := range got.Notes {
		if n.Used == nil || n.Spontaneous == nil {
			t.Fatalf("%s: measured note without the fields: %+v", n.ID, n)
		}
		if n.ID == "N-0001" && (*n.Used != 1 || n.UsedByChannel["prompt"] != 1 || *n.Spontaneous != 1) {
			t.Fatalf("N-0001 = %+v", n)
		}
		if n.ID == "N-0002" && (*n.Used != 0 || *n.Spontaneous != 0) {
			t.Fatalf("N-0002 = %+v", n)
		}
	}
}
