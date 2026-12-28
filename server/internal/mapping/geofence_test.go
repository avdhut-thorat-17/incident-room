package mapping

import (
	"testing"

	"github.com/google/uuid"
	"github.com/paulmach/orb"
)

func TestGeofenceTwoFixConfirmationAndAccuracyOverlap(t *testing.T) {
	eval := NewGeofenceEvaluator()
	pid := uuid.New()
	zone := NoGoZone{
		FeatureID: uuid.New(),
		Callsign:  "Z1",
		Label:     "Tank Farm",
		Polygon: orb.Polygon{{{73.855, 18.521}, {73.857, 18.521}, {73.857, 18.522}, {73.855, 18.522}, {73.855, 18.521}}},
	}
	zones := []NoGoZone{zone}

	// Far outside with small accuracy circle -> no hits.
	if hits := eval.Evaluate(pid, 18.519, 73.856, 5, zones); len(hits) != 0 {
		t.Fatalf("expected no hits far outside, got %+v", hits)
	}

	// Just outside (~11m south) with 20m accuracy circle -> may_be_inside!
	hits := eval.Evaluate(pid, 18.52090, 73.856, 20, zones)
	if len(hits) != 1 || hits[0].State != GeofenceMayBeInside {
		t.Fatalf("expected may_be_inside, got %+v", hits)
	}

	// 1st fix inside -> pending_confirm (AlertNow=false).
	hits = eval.Evaluate(pid, 18.5215, 73.856, 5, zones)
	if len(hits) != 1 || hits[0].State != GeofencePending || hits[0].AlertNow {
		t.Fatalf("expected pending_confirm on 1st fix, got %+v", hits)
	}

	// 2nd consecutive fix inside -> inside (AlertNow=true!).
	hits = eval.Evaluate(pid, 18.5215, 73.856, 5, zones)
	if len(hits) != 1 || hits[0].State != GeofenceInsideConfirmed || !hits[0].AlertNow {
		t.Fatalf("expected inside confirmed on 2nd fix, got %+v", hits)
	}

	// Stepping outside resets counter.
	eval.Evaluate(pid, 18.519, 73.856, 5, zones)
	hits = eval.Evaluate(pid, 18.5215, 73.856, 5, zones)
	if len(hits) != 1 || hits[0].State != GeofencePending {
		t.Fatalf("expected counter reset after exit, got %+v", hits)
	}
}
