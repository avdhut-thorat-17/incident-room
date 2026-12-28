package scenario

import "testing"

func TestLoadFireScenario(t *testing.T) {
	s, err := Load("fire.yaml")
	if err != nil {
		t.Fatalf("Load(fire.yaml): %v", err)
	}
	if len(s.Drones) != 2 {
		t.Fatalf("expected 2 drones, got %d", len(s.Drones))
	}
	if s.Drones[0].CameraMode != "thermal" {
		t.Fatalf("drone 0 cameraMode = %q, want thermal", s.Drones[0].CameraMode)
	}
	if _, ok := s.Drones[0].Fields["wind_ms"]; !ok {
		t.Fatal("drone 0 missing wind_ms field")
	}
	if _, ok := s.Drones[1].Fields["smoke_density"]; !ok {
		t.Fatal("drone 1 missing smoke_density field")
	}
}
