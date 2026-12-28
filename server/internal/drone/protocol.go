package drone

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	// ProtocolVersion is the wire identifier for the simulator ingest protocol (§6.9).
	ProtocolVersion = "drone-sim/1"
	// MaxFieldsPerFrame caps free-form telemetry keys (§6.9).
	MaxFieldsPerFrame = 100
	// MaxFrameBytes caps raw JSON ingest frame size (§6.9).
	MaxFrameBytes = 4 * 1024
	// MaxIngestHz caps telemetry frame rate per drone (§6.9).
	MaxIngestHz = 5
)

var (
	ErrFrameTooLarge = errors.New("ingest frame exceeds 4 KB limit")
	ErrBadProtocol   = errors.New("unsupported protocol; expected drone-sim/1")
	ErrTooManyFields = errors.New("telemetry exceeds 100 fields limit")
	ErrRateLimited   = errors.New("telemetry exceeds 5 Hz limit")
	ErrInvalidFrame  = errors.New("invalid ingest frame")
)

// IngestScope binds a bearer token to exactly one incident and one drone.
type IngestScope struct {
	IncidentID uuid.UUID
	DroneID    uuid.UUID
	ExternalID string
	ExpiresAt  time.Time
}

// TokenStore holds SHA-256 hashes of active drone ingest tokens (raw tokens never stored).
type TokenStore struct {
	mu     sync.RWMutex
	tokens map[[32]byte]IngestScope
}

// NewTokenStore creates an empty in-memory ingest token store.
func NewTokenStore() *TokenStore {
	return &TokenStore{tokens: make(map[[32]byte]IngestScope)}
}

// Issue creates a 256-bit bearer token scoped to one incident and drone.
func (s *TokenStore) Issue(incidentID, droneID uuid.UUID, externalID string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	raw := base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(raw))

	s.mu.Lock()
	s.tokens[sum] = IngestScope{
		IncidentID: incidentID,
		DroneID:    droneID,
		ExternalID: externalID,
		ExpiresAt:  time.Now().UTC().Add(ttl),
	}
	s.mu.Unlock()
	return raw, nil
}

// Lookup validates a raw bearer token and returns its scoped incident/drone.
func (s *TokenStore) Lookup(raw string) (IngestScope, bool) {
	if raw == "" {
		return IngestScope{}, false
	}
	sum := sha256.Sum256([]byte(raw))
	s.mu.RLock()
	scope, ok := s.tokens[sum]
	s.mu.RUnlock()
	if !ok || !scope.ExpiresAt.After(time.Now().UTC()) {
		return IngestScope{}, false
	}
	return scope, true
}

// RevokeByDrone removes all tokens issued for a drone.
func (s *TokenStore) RevokeByDrone(droneID uuid.UUID) {
	s.mu.Lock()
	for k, v := range s.tokens {
		if v.DroneID == droneID {
			delete(s.tokens, k)
		}
	}
	s.mu.Unlock()
}

// RevokeByIncident removes all tokens issued for an incident.
func (s *TokenStore) RevokeByIncident(incidentID uuid.UUID) {
	s.mu.Lock()
	for k, v := range s.tokens {
		if v.IncidentID == incidentID {
			delete(s.tokens, k)
		}
	}
	s.mu.Unlock()
}

// FieldDescriptor describes a free-form telemetry key (§6.9).
type FieldDescriptor struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Unit  string `json:"unit,omitempty"`
	Kind  string `json:"kind"` // number, string, bool
}

// HelloFrame is the initial handshake frame sent by a simulator session.
type HelloFrame struct {
	T        string `json:"t"`
	Protocol string `json:"protocol"`
	Drone    struct {
		ExternalID string `json:"externalId"`
		Name       string `json:"name"`
	} `json:"drone"`
	Fields []FieldDescriptor `json:"fields"`
	Video  struct {
		Available bool `json:"available"`
	} `json:"video"`
}

// CoreTelemetry contains optional standard blocks (§6.9).
type CoreTelemetry struct {
	Position *struct {
		Lat     float64 `json:"lat"`
		Lon     float64 `json:"lon"`
		AltAglM float64 `json:"altAglM"`
	} `json:"position,omitempty"`
	Attitude *struct {
		HeadingDeg float64 `json:"headingDeg"`
	} `json:"attitude,omitempty"`
	Camera *struct {
		PitchDeg float64 `json:"pitchDeg"`
		YawDeg   float64 `json:"yawDeg"`
		HfovDeg  float64 `json:"hfovDeg"`
		VfovDeg  float64 `json:"vfovDeg"`
		Mode     string  `json:"mode"`
	} `json:"camera,omitempty"`
	Battery *struct {
		Pct float64 `json:"pct"`
	} `json:"battery,omitempty"`
	FlightState string `json:"flightState,omitempty"`
}

// TelemetryFrame carries optional core telemetry plus free-form fields.
type TelemetryFrame struct {
	T      string         `json:"t"`
	AgeMs  int64          `json:"ageMs"`
	Core   CoreTelemetry  `json:"core"`
	Fields map[string]any `json:"fields"`
}

// WarningFrame reports active or cleared drone warnings (§6.9).
type WarningFrame struct {
	T          string `json:"t"`
	Code       string `json:"code"`
	Severity   string `json:"severity"`
	Active     bool   `json:"active"`
	EtaSeconds *int   `json:"etaSeconds,omitempty"`
	Message    string `json:"message"`
}

// EventFrame carries a discrete simulator event (e.g. person_detected, tank_failure).
type EventFrame struct {
	T    string         `json:"t"`
	Kind string         `json:"kind"`
	Data map[string]any `json:"data"`
}

// ParseHello validates a hello frame against protocol version and field limits.
func ParseHello(raw []byte) (HelloFrame, error) {
	if len(raw) > MaxFrameBytes {
		return HelloFrame{}, ErrFrameTooLarge
	}
	var h HelloFrame
	if err := json.Unmarshal(raw, &h); err != nil {
		return HelloFrame{}, fmt.Errorf("%w: %v", ErrInvalidFrame, err)
	}
	if h.T != "hello" {
		return HelloFrame{}, ErrInvalidFrame
	}
	if h.Protocol != ProtocolVersion {
		return HelloFrame{}, ErrBadProtocol
	}
	if len(h.Fields) > MaxFieldsPerFrame {
		return HelloFrame{}, ErrTooManyFields
	}
	h.Drone.ExternalID = strings.TrimSpace(h.Drone.ExternalID)
	h.Drone.Name = strings.TrimSpace(h.Drone.Name)
	if h.Drone.ExternalID == "" || h.Drone.Name == "" {
		return HelloFrame{}, fmt.Errorf("%w: drone.externalId and drone.name required", ErrInvalidFrame)
	}
	return h, nil
}

// ParseTelemetry validates size, field count, and numeric ranges on a telemetry frame.
func ParseTelemetry(raw []byte) (TelemetryFrame, error) {
	if len(raw) > MaxFrameBytes {
		return TelemetryFrame{}, ErrFrameTooLarge
	}
	var tf TelemetryFrame
	if err := json.Unmarshal(raw, &tf); err != nil {
		return TelemetryFrame{}, fmt.Errorf("%w: %v", ErrInvalidFrame, err)
	}
	if tf.T != "telemetry" {
		return TelemetryFrame{}, ErrInvalidFrame
	}
	if len(tf.Fields) > MaxFieldsPerFrame {
		return TelemetryFrame{}, ErrTooManyFields
	}
	if tf.AgeMs < 0 {
		tf.AgeMs = 0
	}
	if pos := tf.Core.Position; pos != nil {
		if math.IsNaN(pos.Lat) || math.IsNaN(pos.Lon) || pos.Lat < -90 || pos.Lat > 90 || pos.Lon < -180 || pos.Lon > 180 {
			return TelemetryFrame{}, fmt.Errorf("%w: position out of range", ErrInvalidFrame)
		}
	}
	if tf.Core.Battery != nil && (tf.Core.Battery.Pct < 0 || tf.Core.Battery.Pct > 100) {
		return TelemetryFrame{}, fmt.Errorf("%w: battery pct out of range", ErrInvalidFrame)
	}
	return tf, nil
}

// RateGate enforces MaxIngestHz (5 Hz) per drone.
type RateGate struct {
	mu      sync.Mutex
	maxPerS int
	counts  map[uuid.UUID]struct {
		sec   int64
		count int
	}
}

// NewRateGate creates a per-drone rate limiter.
func NewRateGate(maxHz int) *RateGate {
	if maxHz <= 0 {
		maxHz = MaxIngestHz
	}
	return &RateGate{
		maxPerS: maxHz,
		counts: make(map[uuid.UUID]struct {
			sec   int64
			count int
		}),
	}
}

// Allow reports whether droneID may send another frame at now.
func (rg *RateGate) Allow(droneID uuid.UUID, now time.Time) bool {
	sec := now.Unix()
	rg.mu.Lock()
	defer rg.mu.Unlock()
	st := rg.counts[droneID]
	if st.sec != sec {
		rg.counts[droneID] = struct {
			sec   int64
			count int
		}{sec: sec, count: 1}
		return true
	}
	if st.count >= rg.maxPerS {
		return false
	}
	st.count++
	rg.counts[droneID] = st
	return true
}
