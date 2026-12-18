package gems

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"nep-server/internal/database"
)

func TestDistance(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		lat1, lon1, lat2, lon2, meters float64
	}{
		{"same point", 10.77, 106.66, 10.77, 106.66, 0},
		{"short walk", 0, 0, 0.0001, 0, 11.119493},
		{"longitude at 60 degrees", 60, 0, 60, 0.001, 55.597463},
		{"date line", 0, 179.999, 0, -179.999, 222.389853},
		{"antipodes", 0, 0, 0, 180, 20015086.796021},
	} {
		got := Distance(tc.lat1, tc.lon1, tc.lat2, tc.lon2)
		if math.IsNaN(got) || math.Abs(got-tc.meters) > 0.001 {
			t.Errorf("%s: got %f m, want %f m", tc.name, got, tc.meters)
		}
	}
}

func TestGemResponseDistances(t *testing.T) {
	const pin = `{"latitude":0.0001,"longitude":0,"distance_m":999}`
	db := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/v1/rpc/nep_nearby":
			fmt.Fprint(w, `[`, pin, `,{"latitude":0,"longitude":0.0002}]`)
		case "/rest/v1/rpc/nep_unlock":
			fmt.Fprint(w, pin)
		default:
			http.NotFound(w, r)
		}
	}))
	defer db.Close()
	client, err := database.Open(db.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	service := Service{repo: &Repository{client: client}}
	zero := 0.0
	center := Coordinates{Latitude: &zero, Longitude: &zero}
	pins, err := service.nearby(t.Context(), center)
	if err != nil || len(pins) != 2 || pins[0].DistanceM != Distance(0, 0, 0.0001, 0) ||
		pins[1].DistanceM != Distance(0, 0, 0, 0.0002) {
		t.Fatalf("unexpected nearby distances: %+v, %v", pins, err)
	}
	gem, err := service.unlock(t.Context(), "user", "gem", Fix{Coordinates: center})
	if err != nil || gem.DistanceM != pins[0].DistanceM {
		t.Fatalf("unexpected unlock distance: %f, %v", gem.DistanceM, err)
	}
}
