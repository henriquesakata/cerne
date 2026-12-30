package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/henriquesakata/cerne/internal/telemetry"
)

// F-0805 crit. 2: an LLM call, by HTTP or by its CLI, is one network trip.
func TestMeterCountsLLMTrips(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	p := &openaiProvider{baseURL: srv.URL, model: "m", httpClient: http.DefaultClient}
	m := telemetry.StartMeter()
	if _, err := p.Complete(context.Background(), "q"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := execRun(context.Background(), t.TempDir(), "go", []string{"version"}, ""); err != nil {
		t.Fatal(err)
	}
	if r := m.Stop(); r.Trips != 2 {
		t.Errorf("%+v, want 2 trips", r)
	}
}
