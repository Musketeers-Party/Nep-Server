package gems

import "math"

// Distance returns the great-circle distance in meters between two points in degrees.
func Distance(lat1, lon1, lat2, lon2 float64) float64 {
	const R = 6371000.0

	rad := func(deg float64) float64 {
		return deg * math.Pi / 180
	}

	dLat := rad(lat2 - lat1)
	dLon := rad(lon2 - lon1)

	a := math.Pow(math.Sin(dLat/2), 2) +
		math.Cos(rad(lat1))*
			math.Cos(rad(lat2))*
			math.Pow(math.Sin(dLon/2), 2)

	return 2 * R * math.Asin(math.Sqrt(math.Min(1, a)))
}

func (p *Pin) setDistanceFrom(origin Coordinates) {
	if origin.Latitude != nil && origin.Longitude != nil {
		p.DistanceM = Distance(*origin.Latitude, *origin.Longitude, p.Latitude, p.Longitude)
	}
}
