package drone

import (
	"math"
	"testing"
)

func TestComputeFootprintAndCoverage(t *testing.T) {
	tests := []struct {
		name       string
		in         FootprintInput
		wantValid  bool
		probeLat   float64
		probeLon   float64
		wantInside bool
	}{
		{
			name: "h=60 pitch=45 north covers point 60m north",
			in: FootprintInput{
				Lat: 18.52, Lon: 73.85, AltAglM: 60, PitchDeg: 45, YawDeg: 0, HfovDeg: 70, VfovDeg: 43,
			},
			wantValid:  true,
			probeLat:   18.52 + 60.0/111_320.0,
			probeLon:   73.85,
			wantInside: true,
		},
		{
			name: "h=60 pitch=45 east covers point 60m east",
			in: FootprintInput{
				Lat: 18.52, Lon: 73.85, AltAglM: 60, PitchDeg: 45, YawDeg: 90, HfovDeg: 70, VfovDeg: 43,
			},
			wantValid:  true,
			probeLat:   18.52,
			probeLon:   73.85 + 60.0/(111_320.0*math.Cos(18.52*math.Pi/180)),
			wantInside: true,
		},
		{
			name: "point behind drone is outside footprint",
			in: FootprintInput{
				Lat: 18.52, Lon: 73.85, AltAglM: 60, PitchDeg: 45, YawDeg: 0, HfovDeg: 70, VfovDeg: 43,
			},
			wantValid:  true,
			probeLat:   18.52 - 30.0/111_320.0,
			probeLon:   73.85,
			wantInside: false,
		},
		{
			name: "shallow pitch clamps far distance to 500m",
			in: FootprintInput{
				Lat: 18.52, Lon: 73.85, AltAglM: 60, PitchDeg: 10, YawDeg: 0, HfovDeg: 60, VfovDeg: 40,
			},
			wantValid:  true,
			probeLat:   18.52 + 450.0/111_320.0,
			probeLon:   73.85,
			wantInside: true,
		},
		{
			name:      "zero altitude invalid",
			in:        FootprintInput{Lat: 18.52, Lon: 73.85, AltAglM: 0, PitchDeg: 45, YawDeg: 0, HfovDeg: 60, VfovDeg: 40},
			wantValid: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			poly, ok := ComputeFootprint(tc.in)
			if ok != tc.wantValid {
				t.Fatalf("ok = %v, want %v", ok, tc.wantValid)
			}
			if !ok {
				return
			}
			if len(poly) != 5 {
				t.Fatalf("len(poly) = %d, want 5", len(poly))
			}
			if got := CoversPoint(poly, tc.probeLat, tc.probeLon); got != tc.wantInside {
				t.Fatalf("CoversPoint() = %v, want %v (poly=%+v)", got, tc.wantInside, poly)
			}
			if tc.name == "shallow pitch clamps far distance to 500m" {
				distNorth := (poly[2].Lat - tc.in.Lat) * 111_320.0
				if distNorth > 500.5 {
					t.Fatalf("expected far edge clamped <= 500m, got %.2fm", distNorth)
				}
			}
		})
	}
}
