package incident

import (
	"testing"
	"time"
)

func TestAssessMovementSilentVsStationary(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	// Left participant produces no alert.
	if res := AssessMovement(now, true, false, false, false, 5*time.Minute, nil, time.Minute, 15); res.Kind != MovementNone {
		t.Fatalf("left participant should not alert, got %+v", res)
	}

	// Backgrounded silent participant reports app_background, never injury.
	bgSamples := []MovementSample{{Lat: 18.52, Lon: 73.85, ObservedAt: now.Add(-60 * time.Second)}}
	res := AssessMovement(now, false, false, true, true, 2*time.Second, bgSamples, time.Minute, 15)
	if res.Kind != MovementSilent || res.Reason != "app_background" {
		t.Fatalf("expected silent/app_background, got %+v", res)
	}

	// Disconnected participant reports silent/connection_lost.
	res = AssessMovement(now, false, false, false, false, 30*time.Second, bgSamples, time.Minute, 15)
	if res.Kind != MovementSilent || res.Reason != "connection_lost" {
		t.Fatalf("expected silent/connection_lost, got %+v", res)
	}

	// Updates arriving for 60s within 5m -> stationary (NOT silent!).
	still := []MovementSample{
		{Lat: 18.52000, Lon: 73.85000, ObservedAt: now.Add(-60 * time.Second)},
		{Lat: 18.52002, Lon: 73.85002, ObservedAt: now.Add(-30 * time.Second)},
		{Lat: 18.52003, Lon: 73.85001, ObservedAt: now},
	}
	res = AssessMovement(now, false, false, true, false, 1*time.Second, still, 60*time.Second, 15)
	if res.Kind != MovementStationary || res.Reason != "no_movement" {
		t.Fatalf("expected stationary, got %+v", res)
	}

	// Moved 50m -> no alert.
	moving := []MovementSample{
		{Lat: 18.52000, Lon: 73.85000, ObservedAt: now.Add(-60 * time.Second)},
		{Lat: 18.52050, Lon: 73.85000, ObservedAt: now},
	}
	res = AssessMovement(now, false, false, true, false, 1*time.Second, moving, 60*time.Second, 15)
	if res.Kind != MovementNone {
		t.Fatalf("moving participant should not alert, got %+v", res)
	}
}
