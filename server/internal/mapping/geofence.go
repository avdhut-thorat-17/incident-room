package mapping

import (
	"math"
	"sync"

	"github.com/google/uuid"
	"github.com/paulmach/orb"
	"github.com/paulmach/orb/planar"
)

// GeofenceState reports a participant's proximity to a no_go polygon (§6.11).
type GeofenceState string

const (
	GeofenceOutside         GeofenceState = "outside"
	GeofenceMayBeInside     GeofenceState = "may_be_inside"
	GeofencePending         GeofenceState = "pending_confirm" // 1st fix inside; waiting for 2nd consecutive
	GeofenceInsideConfirmed GeofenceState = "inside"          // 2 consecutive fixes inside -> alert!
)

// NoGoZone represents an active no_go polygon for geofence evaluation.
type NoGoZone struct {
	FeatureID uuid.UUID
	Callsign  string
	Label     string
	Polygon   orb.Polygon
}

// GeofenceHit describes a detected overlap or breach.
type GeofenceHit struct {
	Zone     NoGoZone
	State    GeofenceState
	Message  string
	AlertNow bool // true only when InsideConfirmed (2 consecutive fixes) or MayBeInside warning
}

// GeofenceEvaluator tracks consecutive fixes inside each (participant, zone) pair (§6.11).
type GeofenceEvaluator struct {
	mu          sync.Mutex
	consecutive map[string]int
}

// NewGeofenceEvaluator constructs a GeofenceEvaluator.
func NewGeofenceEvaluator() *GeofenceEvaluator {
	return &GeofenceEvaluator{consecutive: make(map[string]int)}
}

// Evaluate tests (lat, lon, accuracyM) against all active no_go zones for participantID.
func (g *GeofenceEvaluator) Evaluate(participantID uuid.UUID, lat, lon, accuracyM float64, zones []NoGoZone) []GeofenceHit {
	pt := orb.Point{lon, lat}
	var hits []GeofenceHit

	g.mu.Lock()
	defer g.mu.Unlock()

	for _, z := range zones {
		key := participantID.String() + ":" + z.FeatureID.String()
		if planar.PolygonContains(z.Polygon, pt) {
			g.consecutive[key]++
			if g.consecutive[key] >= 2 {
				hits = append(hits, GeofenceHit{
					Zone:     z,
					State:    GeofenceInsideConfirmed,
					Message:  "Entered no-go zone " + z.Callsign + " (" + z.Label + ")",
					AlertNow: true,
				})
			} else {
				hits = append(hits, GeofenceHit{
					Zone:     z,
					State:    GeofencePending,
					Message:  "First fix inside " + z.Callsign + " (confirming)",
					AlertNow: false,
				})
			}
			continue
		}

		g.consecutive[key] = 0
		if accuracyM > 0 && accuracyCircleOverlaps(lat, lon, accuracyM, z.Polygon) {
			hits = append(hits, GeofenceHit{
				Zone:     z,
				State:    GeofenceMayBeInside,
				Message:  "May be inside no-go zone " + z.Callsign + " (within accuracy circle)",
				AlertNow: true,
			})
		}
	}
	return hits
}

func accuracyCircleOverlaps(lat, lon, accuracyM float64, poly orb.Polygon) bool {
	if len(poly) == 0 || len(poly[0]) < 3 {
		return false
	}
	const metersPerDegLat = 111_320.0
	cosLat := math.Max(0.01, math.Cos(lat*math.Pi/180))
	ring := poly[0]
	for i := 0; i < len(ring)-1; i++ {
		d := pointToSegmentMeters(
			lat, lon,
			ring[i][1], ring[i][0],
			ring[i+1][1], ring[i+1][0],
			metersPerDegLat, cosLat,
		)
		if d <= accuracyM {
			return true
		}
	}
	return false
}

func pointToSegmentMeters(pLat, pLon, aLat, aLon, bLat, bLon, mLat, cosLat float64) float64 {
	mLon := mLat * cosLat
	px, py := (pLon-aLon)*mLon, (pLat-aLat)*mLat
	bx, by := (bLon-aLon)*mLon, (bLat-aLat)*mLat
	segLenSq := bx*bx + by*by
	if segLenSq == 0 {
		return math.Hypot(px, py)
	}
	t := (px*bx + py*by) / segLenSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-t*bx, py-t*by)
}
