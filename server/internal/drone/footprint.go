package drone

import "math"

const (
	metersPerDegLat  = 111_320.0
	maxFootprintDist = 500.0
	minFarAngleDeg   = 5.0
)

// FootprintPoint is a single WGS-84 vertex of a camera footprint polygon.
type FootprintPoint struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// FootprintInput holds the flat-ground camera geometry parameters (§6.9).
// PitchDeg is degrees below horizontal (e.g. 45° forward-down, 90° straight down).
// YawDeg is camera azimuth clockwise from north.
type FootprintInput struct {
	Lat      float64
	Lon      float64
	AltAglM  float64
	PitchDeg float64
	YawDeg   float64
	HfovDeg  float64
	VfovDeg  float64
}

// ComputeFootprint returns the closed 5-point trapezoid (near-left, near-right, far-right, far-left, near-left)
// representing the approximate ground view polygon (§6.9, assumption A4 flat ground).
func ComputeFootprint(in FootprintInput) ([]FootprintPoint, bool) {
	if in.AltAglM <= 0 || in.HfovDeg <= 0 || in.VfovDeg <= 0 || in.HfovDeg >= 170 || in.VfovDeg >= 170 {
		return nil, false
	}

	nearAngle := in.PitchDeg + in.VfovDeg/2
	if nearAngle > 89 {
		nearAngle = 89
	}
	if nearAngle < minFarAngleDeg {
		nearAngle = minFarAngleDeg
	}
	farAngle := in.PitchDeg - in.VfovDeg/2
	if farAngle < minFarAngleDeg {
		farAngle = minFarAngleDeg
	}
	if farAngle > 89 {
		farAngle = 89
	}

	degToRad := math.Pi / 180
	psi := in.YawDeg * degToRad
	sinPsi, cosPsi := math.Sin(psi), math.Cos(psi)
	cosLat := math.Max(0.01, math.Cos(in.Lat*degToRad))
	tanHalfH := math.Tan((in.HfovDeg / 2) * degToRad)

	project := func(angleDeg float64) (left, right FootprintPoint) {
		a := angleDeg * degToRad
		d := in.AltAglM / math.Tan(a)
		if d > maxFootprintDist {
			d = maxFootprintDist
		}
		if d < -maxFootprintDist {
			d = -maxFootprintDist
		}
		w := (in.AltAglM / math.Sin(a)) * tanHalfH
		if w > maxFootprintDist {
			w = maxFootprintDist
		}

		mk := func(side float64) FootprintPoint {
			east := d*sinPsi + side*cosPsi
			north := d*cosPsi - side*sinPsi
			return FootprintPoint{
				Lat: in.Lat + north/metersPerDegLat,
				Lon: in.Lon + east/(metersPerDegLat*cosLat),
			}
		}
		return mk(-w), mk(w)
	}

	nearLeft, nearRight := project(nearAngle)
	farLeft, farRight := project(farAngle)
	return []FootprintPoint{nearLeft, nearRight, farRight, farLeft, nearLeft}, true
}

// CoversPoint reports whether (lat, lon) lies inside the camera footprint polygon
// using a planar ray-casting check (suitable for local site scale < 1 km).
func CoversPoint(poly []FootprintPoint, lat, lon float64) bool {
	if len(poly) < 4 {
		return false
	}
	inside := false
	n := len(poly) - 1
	j := n - 1
	for i := 0; i < n; i++ {
		yi, xi := poly[i].Lat, poly[i].Lon
		yj, xj := poly[j].Lat, poly[j].Lon
		if ((yi > lat) != (yj > lat)) &&
			(lon < (xj-xi)*(lat-yi)/(yj-yi)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}
