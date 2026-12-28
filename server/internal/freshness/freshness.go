// Package freshness provides pure freshness evaluation functions matching §6.4.
// It must not perform any I/O.
package freshness

// State is one of the five canonical freshness states defined in §6.4 and FR-8.1.
type State string

const (
	Live         State = "live"
	Delayed      State = "delayed"
	Stale        State = "stale"
	Disconnected State = "disconnected"
	Unavailable  State = "unavailable"
)

// Source identifies the kind of live data being evaluated.
type Source string

const (
	SourceViewerLink Source = "viewer_link"
	SourcePosition   Source = "position"
	SourceTelemetry  Source = "telemetry"
	SourceVideo      Source = "video"
)

// Evaluate computes the freshness state for a source given its age in milliseconds
// and whether its transport link/track has been lost.
// A nil ageMs means no sample has ever been received or the field is not provided.
func Evaluate(source Source, ageMs *int64, linkLost bool) State {
	if ageMs == nil {
		if linkLost {
			return Disconnected
		}
		return Unavailable
	}
	if linkLost {
		return Disconnected
	}

	age := *ageMs
	if age < 0 {
		age = 0
	}

	switch source {
	case SourceViewerLink:
		if age <= 5_000 {
			return Live
		}
		if age <= 10_000 {
			return Delayed
		}
		return Disconnected
	case SourcePosition:
		if age <= 15_000 {
			return Live
		}
		if age <= 45_000 {
			return Delayed
		}
		return Stale
	case SourceTelemetry:
		if age <= 3_000 {
			return Live
		}
		if age <= 10_000 {
			return Delayed
		}
		return Stale
	case SourceVideo:
		if age <= 1_500 {
			return Live
		}
		if age <= 5_000 {
			return Delayed
		}
		return Stale
	default:
		return Unavailable
	}
}

// Effective returns the worse of source and viewerLink per §6.4.
// Unavailable always remains Unavailable.
func Effective(source, viewerLink State) State {
	if source == Unavailable {
		return Unavailable
	}
	if rank(source) >= rank(viewerLink) {
		return source
	}
	return viewerLink
}

func rank(s State) int {
	switch s {
	case Live:
		return 0
	case Delayed:
		return 1
	case Stale:
		return 2
	case Disconnected:
		return 3
	default:
		return -1
	}
}
