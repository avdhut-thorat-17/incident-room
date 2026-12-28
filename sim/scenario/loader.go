package scenario

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Scenario defines a scripted multi-drone incident simulation loaded from YAML.
type Scenario struct {
	Name            string           `yaml:"name"`
	DurationSeconds int              `yaml:"durationSeconds"`
	SiteCenter      LatLon           `yaml:"siteCenter"`
	Drones          []DroneProfile   `yaml:"drones"`
	Events          []ScriptedEvent  `yaml:"events"`
}

// LatLon represents a WGS-84 coordinate.
type LatLon struct {
	Lat float64 `yaml:"lat"`
	Lon float64 `yaml:"lon"`
}

// FieldDescriptor describes a free-form drone telemetry field.
type FieldDescriptor struct {
	Key   string `yaml:"key" json:"key"`
	Label string `yaml:"label" json:"label"`
	Unit  string `yaml:"unit,omitempty" json:"unit,omitempty"`
	Kind  string `yaml:"kind" json:"kind"`
}

// DroneProfile configures one simulated drone's orbit, camera, and custom fields.
type DroneProfile struct {
	ExternalID         string            `yaml:"externalId"`
	Name               string            `yaml:"name"`
	CameraMode         string            `yaml:"cameraMode"`
	AltAglM            float64           `yaml:"altAglM"`
	PitchDeg           float64           `yaml:"pitchDeg"`
	HfovDeg            float64           `yaml:"hfovDeg"`
	VfovDeg            float64           `yaml:"vfovDeg"`
	OrbitRadiusM       float64           `yaml:"orbitRadiusM"`
	SpeedDegPerSec     float64           `yaml:"speedDegPerSec"`
	BatteryStartPct    float64           `yaml:"batteryStartPct"`
	BatteryDrainPerMin float64           `yaml:"batteryDrainPerMin"`
	Descriptors        []FieldDescriptor `yaml:"descriptors"`
	Fields             map[string]any    `yaml:"fields"`
}

// ScriptedEvent fires at a specified offset into the scenario.
type ScriptedEvent struct {
	AtSeconds int            `yaml:"atSeconds"`
	DroneID   string         `yaml:"droneId"`
	Kind      string         `yaml:"kind"`
	Data      map[string]any `yaml:"data"`
}

// Load reads and validates a YAML scenario file.
func Load(path string) (Scenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Scenario{}, fmt.Errorf("read scenario: %w", err)
	}
	var s Scenario
	if err := yaml.Unmarshal(raw, &s); err != nil {
		return Scenario{}, fmt.Errorf("parse scenario yaml: %w", err)
	}
	if len(s.Drones) == 0 {
		return Scenario{}, fmt.Errorf("scenario must define at least one drone")
	}
	return s, nil
}
