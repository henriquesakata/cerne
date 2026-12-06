package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedFourChannels is a note with a bash: trigger delivered through all four
// channels, one bash line carrying a token.
func seedFourChannels(t *testing.T) (projDir string) {
	projDir, _, repoDir := setupProject(t)
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Served", "b"}})
	n, err := store.LoadNote(repoDir, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	n.When = []string{"bash:go test"}
	if err := store.SaveNote(repoDir, n); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	c := filepath.Dir(repoDir)
	app.RecordNoteDeliveries(c, at, app.DeliveryEdit, "a.go", "s", []string{"N-0001"})
	app.RecordNoteDeliveries(c, at.Add(time.Hour), app.DeliveryBash, `go test ./... -H "token abc123"`, "s", []string{"N-0001"})
	app.RecordNoteDeliveries(c, at.Add(2*time.Hour), app.DeliveryReminder, "", "s", []string{"N-0001"})
	app.RecordNoteDeliveries(c, at.Add(3*time.Hour), app.DeliveryContext, "build it", "s", []string{"N-0001"})
	return projDir
}

// F-0577 crit. 1, crit. 4
func TestNoteShowDeliveriesByChannel(t *testing.T) {
	projDir := seedFourChannels(t)
	out, err := execCerne(t, "note", "show", "N-0001", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"deliveries: 4\nlast delivery: 2026-12-05T13:00:00Z\n",
		"by channel: edit 1 · command 1 · prompt reminder 1 · context pack 1\n",
		"recent deliveries:\n",
		"  2026-12-05T13:00:00Z  context pack  build it\n",
		"  2026-12-05T11:00:00Z  command  go test\n",
		"  2026-12-05T10:00:00Z  edit  a.go\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "abc123") {
		t.Fatalf("command line leaked:\n%s", out)
	}
}

// F-0577 crit. 2, crit. 5
func TestNoteShowJSONDeliveriesByChannel(t *testing.T) {
	projDir := seedFourChannels(t)
	out, err := execCerne(t, "note", "show", "N-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Deliveries   int            `json:"deliveries"`
		LastDelivery string         `json:"last_delivery"`
		ByChannel    map[string]int `json:"by_channel"`
		Recent       []struct {
			TS      string `json:"ts"`
			Channel string `json:"channel"`
			Target  string `json:"target"`
		} `json:"recent_deliveries"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Deliveries != 4 || got.LastDelivery != "2026-12-05T13:00:00Z" {
		t.Fatalf("kept fields changed: %+v", got)
	}
	if got.ByChannel["edit"] != 1 || got.ByChannel["bash"] != 1 || got.ByChannel["prompt"] != 1 || got.ByChannel["context"] != 1 {
		t.Fatalf("by_channel = %+v", got.ByChannel)
	}
	if len(got.Recent) != 4 || got.Recent[0].Channel != "context" || got.Recent[2].Target != "go test" || strings.Contains(out, "abc123") {
		t.Fatalf("recent = %+v\n%s", got.Recent, out)
	}
	// note list keeps its fields (crit. 5)
	out, err = execCerne(t, "note", "list", "--dir", projDir)
	if err != nil || !strings.Contains(out, "deliveries 4 · last 2026-12-05T13:00:00Z") {
		t.Fatalf("list: %v\n%s", err, out)
	}
}
