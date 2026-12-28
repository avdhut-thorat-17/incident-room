package drone

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTokenStoreLifecycle(t *testing.T) {
	store := NewTokenStore()
	incID := uuid.New()
	droneID := uuid.New()

	tok, err := store.Issue(incID, droneID, "sim-a", time.Hour)
	if err != nil || len(tok) < 40 {
		t.Fatalf("unexpected token: %q err=%v", tok, err)
	}
	scope, ok := store.Lookup(tok)
	if !ok || scope.IncidentID != incID || scope.DroneID != droneID {
		t.Fatalf("unexpected scope: %+v ok=%v", scope, ok)
	}
	store.RevokeByDrone(droneID)
	if _, ok := store.Lookup(tok); ok {
		t.Fatal("revoked token should not validate")
	}
}

func TestIngestValidationAndLimits(t *testing.T) {
	// Reject wrong protocol.
	if _, err := ParseHello([]byte(`{"t":"hello","protocol":"other/1","drone":{"externalId":"a","name":"A"}}`)); err != ErrBadProtocol {
		t.Fatalf("expected ErrBadProtocol, got %v", err)
	}
	// Reject oversized frame (>4KB).
	huge := bytes.Repeat([]byte("a"), MaxFrameBytes+1)
	if _, err := ParseTelemetry(huge); err != ErrFrameTooLarge {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
	// Valid telemetry with unknown free-form field.
	tf, err := ParseTelemetry([]byte(`{"t":"telemetry","ageMs":40,"core":{"battery":{"pct":72}},"fields":{"wind_ms":4.2,"custom_sensor":"ok"}}`))
	if err != nil || tf.Fields["custom_sensor"] != "ok" || tf.Core.Battery == nil || tf.Core.Battery.Pct != 72 {
		t.Fatalf("unexpected parsed telemetry: %+v err=%v", tf, err)
	}
	// Reject >5 Hz.
	rg := NewRateGate(5)
	id := uuid.New()
	now := time.Now()
	for i := 0; i < 5; i++ {
		if !rg.Allow(id, now) {
			t.Fatalf("frame %d should be allowed", i)
		}
	}
	if rg.Allow(id, now) {
		t.Fatal("6th frame within 1s must be rejected")
	}
}
