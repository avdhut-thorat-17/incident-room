package obs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsExposeRequiredSeries(t *testing.T) {
	m := &Metrics{}
	m.OpenSockets.Store(4)
	m.SlowConsumerDisconnects.Add(1)
	m.IngestFrames.Add(12)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"ir_open_sockets 4",
		"ir_slow_consumer_disconnects_total 1",
		"ir_ingest_frames_total 12",
		"ir_upload_failures_total 0",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics output missing %q:\n%s", want, body)
		}
	}
}
