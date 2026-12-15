package geocables

import (
	"strings"
	"testing"
)

func TestParseRouteEventKeepsUpstreamProvenance(t *testing.T) {
	csv := "detected_at_utc,event_type,severity,source_city,target_city,cable_id,cable_name,rtt_current_ms,rtt_baseline_ms,ratio,description,cable_page,probe_country,probe_id\n2026-12-05 08:00:00,spike,warning,KZ-01,Frankfurt,cable-a,Cable A,120,60,2,Latency increased,https://geocables.com/cable/cable-a,KZ,KZ-01\n"
	var got RouteEvent
	read, rejected, err := ParseRouteEvents(strings.NewReader(csv), func(e RouteEvent) error { got = e; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if read != 1 || rejected != 0 || got.EventType != "spike" || got.Ratio == nil || *got.Ratio != 2 || got.DetectedAtUTC.Location().String() != "UTC" {
		t.Fatalf("read=%d rejected=%d event=%+v", read, rejected, got)
	}
}

func TestParseExitNetworkIsPointScoped(t *testing.T) {
	csv := "observation_date,probe_country,probe_id,exit_asn,exit_network,traces,share_pct\n2026-12-04,KZ,KZ-01,AS12345,Example Transit,9,12.5\n"
	var got ExitNetwork
	read, rejected, err := ParseExitNetworks(strings.NewReader(csv), func(n ExitNetwork) error { got = n; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if read != 1 || rejected != 0 || got.Traces != 9 || got.SharePercent != 12.5 || got.ProbeID != "KZ-01" {
		t.Fatalf("read=%d rejected=%d network=%+v", read, rejected, got)
	}
}

func TestParseExitNetworkRejectsOutOfRangeShare(t *testing.T) {
	csv := "observation_date,probe_country,probe_id,exit_asn,exit_network,traces,share_pct\n2026-12-04,KZ,KZ-01,AS12345,Example Transit,9,101\n"
	read, rejected, err := ParseExitNetworks(strings.NewReader(csv), func(ExitNetwork) error { t.Fatal("invalid row emitted"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if read != 1 || rejected != 1 {
		t.Fatalf("read=%d rejected=%d", read, rejected)
	}
}

func TestParseExitNetworkPreservesUnknownASN(t *testing.T) {
	csv := "observation_date,probe_country,probe_id,exit_asn,exit_network,traces,share_pct\n2026-12-04,KZ,KZ-01,unknown,Unclassified,9,12.5\n"
	var got ExitNetwork
	read, rejected, err := ParseExitNetworks(strings.NewReader(csv), func(n ExitNetwork) error { got = n; return nil })
	if err != nil || read != 1 || rejected != 0 || got.ASN != "unknown" {
		t.Fatalf("read=%d rejected=%d network=%+v err=%v", read, rejected, got, err)
	}
}
