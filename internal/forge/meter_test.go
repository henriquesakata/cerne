package forge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/henriquesakata/cerne/internal/telemetry"
)

// F-0805 crit. 2: a forge request and a forge CLI run are one network trip each.
func TestMeterCountsForgeTrips(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	m := telemetry.StartMeter()
	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := HTTPDo(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if _, err := RunCLI(context.Background(), "go", "version"); err != nil {
		t.Fatal(err)
	}
	if r := m.Stop(); r.Trips != 2 || r.GitMs != 0 {
		t.Errorf("%+v, want 2 trips and no git", r)
	}
}
