package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// F-0577 crit. 1, crit. 4, crit. 6: the log is the F-0572 one, read unchanged.
func TestNoteDeliveriesByChannelAndRecentTargets(t *testing.T) {
	c := t.TempDir()
	raw := `{"ts":"2026-12-05T10:00:00Z","note":"N-0001","channel":"edit","target":"a.go","session":"s"}` + "\n" +
		`{torn` + "\n" +
		`{"ts":"2026-12-05T11:00:00Z","note":"N-0001","channel":"bash","target":"go test ./..."}` + "\n" +
		`{"ts":"2026-12-05T12:00:00Z","note":"N-0001","channel":"prompt"}` + "\n" +
		`{"ts":"2026-12-05T13:00:00Z","note":"N-0001","channel":"context","target":"build the thing"}` + "\n" +
		`{"ts":"2026-12-05T14:00:00Z","note":"N-0001","channel":"bash","target":"curl -H \"Authorization: token abc123\" https://x.io"}` + "\n" +
		`{"ts":"2026-12-05T15:00:00Z","note":"N-0002","channel":"edit","target":"z.go"}` + "\n"
	if err := os.WriteFile(filepath.Join(c, "notedelivery.ndjson"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	st := NoteDeliveries(c)["N-0001"]
	if st.Count != 5 || st.ByChannel[DeliveryEdit] != 1 || st.ByChannel[DeliveryBash] != 2 ||
		st.ByChannel[DeliveryReminder] != 1 || st.ByChannel[DeliveryContext] != 1 {
		t.Fatalf("stat = %+v", st)
	}
	got := RecentNoteDeliveries(c, "N-0001", []string{"bash:go", "bash:go test", "edit:a.go"})
	want := []RecentDelivery{
		{ndT0.Add(4 * time.Hour), DeliveryBash, ""}, // no trigger matches the curl line
		{ndT0.Add(3 * time.Hour), DeliveryContext, "build the thing"},
		{ndT0.Add(2 * time.Hour), DeliveryReminder, ""},
		{ndT0.Add(1 * time.Hour), DeliveryBash, "go test"}, // the longest matching trigger
		{ndT0, DeliveryEdit, "a.go"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	if strings.Contains(fmt.Sprint(got), "abc123") {
		t.Fatalf("command line leaked: %+v", got)
	}
	for i := 0; i < 4; i++ {
		RecordNoteDeliveries(c, ndT0.Add(time.Duration(10+i)*time.Hour), DeliveryEdit, "b.go", "", []string{"N-0001"})
	}
	if n := len(RecentNoteDeliveries(c, "N-0001", nil)); n != 5 {
		t.Fatalf("len = %d, want 5", n)
	}
}
