package contracts

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/ranajahanzaib/global-network-latency/internal/geocables"
	"github.com/ranajahanzaib/global-network-latency/internal/ripe"
)

func TestCanonicalFixtures(t *testing.T) {
	payload, err := os.ReadFile("test/fixtures/canonical.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fixtures); err != nil {
		t.Fatal(err)
	}
	if len(fixtures) != 22 {
		t.Fatalf("expected 22 entities, got %d", len(fixtures))
	}
	for name, value := range fixtures {
		if err := Validate(name, value); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestGoOutputContracts(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := map[string]any{
		"GoDaily":       geocables.DailyObservation{ObservationDate: at, ProbeID: "p", ProbeCountry: "DE", Target: "target", TargetCountry: "US", Samples: 10},
		"GoRouteEvent":  geocables.RouteEvent{DetectedAtUTC: at, EventType: "spike", Severity: "warning"},
		"GoExitNetwork": geocables.ExitNetwork{ObservationDate: at, ProbeCountry: "DE", ProbeID: "p", ASN: "AS64500", Network: "network", Traces: 10, SharePercent: 100},
		"GoPing":        ripe.PingObservation{MeasurementID: 1, ProbeID: 2, TimestampUTC: at, AddressFamily: 4, Sent: 1, Received: 1, RTTMS: []float64{10}},
		"GoTrace":       ripe.TraceObservation{MeasurementID: 1, ProbeID: 2, TimestampUTC: at, AddressFamily: 6, Hops: []ripe.Hop{{Position: 1, Responses: []ripe.Response{{Timeout: true}}}}},
	}
	for name, value := range cases {
		payload, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := Validate(name, payload); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
