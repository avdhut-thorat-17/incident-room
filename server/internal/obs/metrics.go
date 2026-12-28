package obs

import (
	"fmt"
	"net/http"
	"sync/atomic"
)

// Metrics holds zero-dependency atomic counters and gauges exported at GET /metrics (§9.2).
type Metrics struct {
	OpenSockets             atomic.Int64
	EventsAppended          atomic.Int64
	AppendDurationMsLast    atomic.Int64
	FanoutLagMsLast         atomic.Int64
	SlowConsumerDisconnects atomic.Int64
	IngestFrames            atomic.Int64
	UploadFailures          atomic.Int64
	JoinToSnapshotMsLast    atomic.Int64
}

// Default is the process-wide metrics registry.
var Default = &Metrics{}

// ServeHTTP writes metrics in Prometheus text exposition format.
func (m *Metrics) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "# HELP ir_open_sockets Currently open realtime WebSocket connections.\n")
	fmt.Fprintf(w, "# TYPE ir_open_sockets gauge\n")
	fmt.Fprintf(w, "ir_open_sockets %d\n", m.OpenSockets.Load())
	fmt.Fprintf(w, "# HELP ir_events_appended_total Total durable events appended.\n")
	fmt.Fprintf(w, "# TYPE ir_events_appended_total counter\n")
	fmt.Fprintf(w, "ir_events_appended_total %d\n", m.EventsAppended.Load())
	fmt.Fprintf(w, "# HELP ir_append_duration_ms_last Most recent event append duration in ms.\n")
	fmt.Fprintf(w, "# TYPE ir_append_duration_ms_last gauge\n")
	fmt.Fprintf(w, "ir_append_duration_ms_last %d\n", m.AppendDurationMsLast.Load())
	fmt.Fprintf(w, "# HELP ir_fanout_lag_ms_last Most recent fan-out lag in ms.\n")
	fmt.Fprintf(w, "# TYPE ir_fanout_lag_ms_last gauge\n")
	fmt.Fprintf(w, "ir_fanout_lag_ms_last %d\n", m.FanoutLagMsLast.Load())
	fmt.Fprintf(w, "# HELP ir_slow_consumer_disconnects_total Connections closed with 4008 slow consumer.\n")
	fmt.Fprintf(w, "# TYPE ir_slow_consumer_disconnects_total counter\n")
	fmt.Fprintf(w, "ir_slow_consumer_disconnects_total %d\n", m.SlowConsumerDisconnects.Load())
	fmt.Fprintf(w, "# HELP ir_ingest_frames_total Total drone telemetry frames ingested.\n")
	fmt.Fprintf(w, "# TYPE ir_ingest_frames_total counter\n")
	fmt.Fprintf(w, "ir_ingest_frames_total %d\n", m.IngestFrames.Load())
	fmt.Fprintf(w, "# HELP ir_upload_failures_total Total failed media uploads.\n")
	fmt.Fprintf(w, "# TYPE ir_upload_failures_total counter\n")
	fmt.Fprintf(w, "ir_upload_failures_total %d\n", m.UploadFailures.Load())
	fmt.Fprintf(w, "# HELP ir_join_to_snapshot_ms_last Latest client join-to-snapshot duration in ms.\n")
	fmt.Fprintf(w, "# TYPE ir_join_to_snapshot_ms_last gauge\n")
	fmt.Fprintf(w, "ir_join_to_snapshot_ms_last %d\n", m.JoinToSnapshotMsLast.Load())
}
