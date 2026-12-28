package incident

import (
	"math"
	"time"
)

const (
	// DefaultStationaryRadiusM matches §6.4 (15 m).
	DefaultStationaryRadiusM = 15.0
	// DefaultStationaryWindow matches §6.4 (10 min; configurable to 60 s for demos).
	DefaultStationaryWindow = 10 * time.Minute
	// SilentPositionAfter matches §6.4 stale threshold (45 s).
	SilentPositionAfter = 45 * time.Second
)

// MovementKind distinguishes silent (no updates) from stationary (updates arriving, not moving).
type MovementKind string

const (
	MovementNone       MovementKind = ""
	MovementSilent     MovementKind = "silent"
	MovementStationary MovementKind = "stationary"
)

// MovementSample is a single observed position sample ordered chronologically.
type MovementSample struct {
	Lat        float64
	Lon        float64
	ObservedAt time.Time
}

// MovementAssessment describes the detected alert state for one participant.
type MovementAssessment struct {
	Kind       MovementKind
	Reason     string // honest known reason: "left", "app_background", "connection_lost", "no_movement"
	Age        time.Duration
	LastLat    float64
	LastLon    float64
	HasLastPos bool
}

// AssessMovement evaluates silent vs stationary honestly per §6.4.
// Never assumes injury or safety; reports only observable facts.
func AssessMovement(
	now time.Time,
	left, removed, online, hidden bool,
	lastFrameAge time.Duration,
	samples []MovementSample,
	stationaryWindow time.Duration,
	stationaryRadiusM float64,
) MovementAssessment {
	if left || removed {
		return MovementAssessment{Kind: MovementNone}
	}
	if stationaryWindow <= 0 {
		stationaryWindow = DefaultStationaryWindow
	}
	if stationaryRadiusM <= 0 {
		stationaryRadiusM = DefaultStationaryRadiusM
	}

	var last MovementSample
	hasLast := len(samples) > 0
	if hasLast {
		last = samples[len(samples)-1]
	}

	// Silent check: link lost or no fresh position update arriving.
	if !online || lastFrameAge > 12*time.Second {
		reason := "connection_lost"
		if hidden {
			reason = "app_background"
		}
		return MovementAssessment{
			Kind:       MovementSilent,
			Reason:     reason,
			Age:        maxDuration(0, lastFrameAge),
			LastLat:    last.Lat,
			LastLon:    last.Lon,
			HasLastPos: hasLast,
		}
	}
	if hasLast {
		fixAge := maxDuration(0, now.Sub(last.ObservedAt))
		if fixAge > SilentPositionAfter {
			reason := "connection_lost"
			if hidden {
				reason = "app_background"
			}
			return MovementAssessment{
				Kind:       MovementSilent,
				Reason:     reason,
				Age:        fixAge,
				LastLat:    last.Lat,
				LastLon:    last.Lon,
				HasLastPos: true,
			}
		}
	}

	// Stationary check: updates ARE arriving, and all samples within the window stay within radius.
	if !hasLast {
		return MovementAssessment{Kind: MovementNone}
	}
	windowStart := now.Add(-stationaryWindow)
	var inWindow []MovementSample
	for _, s := range samples {
		if !s.ObservedAt.Before(windowStart) {
			inWindow = append(inWindow, s)
		}
	}
	if len(inWindow) < 2 {
		return MovementAssessment{Kind: MovementNone}
	}
	// Must span at least the stationary window to avoid false positives on newly joined crews.
	if last.ObservedAt.Sub(inWindow[0].ObservedAt) < stationaryWindow {
		return MovementAssessment{Kind: MovementNone}
	}
	anchor := inWindow[0]
	for _, s := range inWindow[1:] {
		if HaversineMeters(anchor.Lat, anchor.Lon, s.Lat, s.Lon) > stationaryRadiusM {
			return MovementAssessment{Kind: MovementNone}
		}
	}

	return MovementAssessment{
		Kind:       MovementStationary,
		Reason:     "no_movement",
		Age:        maxDuration(0, now.Sub(last.ObservedAt)),
		LastLat:    last.Lat,
		LastLon:    last.Lon,
		HasLastPos: true,
	}
}

// HaversineMeters returns great-circle distance between two WGS-84 coordinates in meters.
func HaversineMeters(lat1, lon1, lat2, lon2 float64) float64 {
	const earthR = 6_371_000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthR * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func maxDuration(a, b time.Duration) time.Duration {
	if a >= b {
		return a
	}
	return b
}
