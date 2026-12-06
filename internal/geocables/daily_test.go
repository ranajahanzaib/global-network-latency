package geocables

import (
	"strings"
	"testing"
)

const fixture = "observation_date,probe_city,target_city,target_country,samples,rtt_median_ms,rtt_p90_ms,rtt_min_ms,hops_avg,probe_country,probe_id,target_recheck\n2026-12-04,KZ-01,Frankfurt,DE,25,80.5,110.2,75.1,8.4,KZ,KZ-01,no\n"

func TestParseDailyNormalizesObservation(t *testing.T) {
	var got DailyObservation
	read, rejected, err := ParseDaily(strings.NewReader(fixture), func(o DailyObservation) error { got = o; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if read != 1 || rejected != 0 {
		t.Fatalf("read=%d rejected=%d", read, rejected)
	}
	if got.ProbeID != "KZ-01" || got.Samples != 25 || got.MedianRTTMS == nil || *got.MedianRTTMS != 80.5 || got.ObservationDate.Location().String() != "UTC" {
		t.Fatalf("unexpected observation: %+v", got)
	}
}

func TestParseDailyPreservesMissingMedian(t *testing.T) {
	input := strings.Replace(fixture, "80.5,110.2,75.1", ",110.2,75.1", 1)
	var got DailyObservation
	read, rejected, err := ParseDaily(strings.NewReader(input), func(o DailyObservation) error { got = o; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if read != 1 || rejected != 0 || got.MedianRTTMS != nil {
		t.Fatalf("read=%d rejected=%d median=%v", read, rejected, got.MedianRTTMS)
	}
}

func TestParseDailyRejectsMissingStableIdentity(t *testing.T) {
	input := strings.Replace(fixture, "KZ,KZ-01,no", "KZ,,no", 1)
	var emitted int
	read, rejected, err := ParseDaily(strings.NewReader(input), func(DailyObservation) error { emitted++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if read != 1 || rejected != 1 || emitted != 0 {
		t.Fatalf("read=%d rejected=%d emitted=%d", read, rejected, emitted)
	}
}

func TestParseDailyRejectsInconsistentQuantiles(t *testing.T) {
	input := strings.Replace(fixture, ",80.5,110.2,75.1,", ",130,110.2,75.1,", 1)
	read, rejected, err := ParseDaily(strings.NewReader(input), func(DailyObservation) error { t.Fatal("invalid row emitted"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if read != 1 || rejected != 1 {
		t.Fatalf("read=%d rejected=%d", read, rejected)
	}
}

func TestParseDailyPreservesMissingP90(t *testing.T) {
	input := strings.Replace(fixture, "80.5,110.2,75.1", "80.5,,75.1", 1)
	var got DailyObservation
	read, rejected, err := ParseDaily(strings.NewReader(input), func(o DailyObservation) error { got = o; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if read != 1 || rejected != 0 || got.P90RTTMS != nil {
		t.Fatalf("read=%d rejected=%d P90=%v", read, rejected, got.P90RTTMS)
	}
}

func TestParseDailyRequiresExplicitNewSchema(t *testing.T) {
	legacy := "observation_date,probe_city,target_city,target_country,samples,rtt_median_ms,rtt_p90_ms,rtt_min_ms,hops_avg\n"
	if _, _, err := ParseDaily(strings.NewReader(legacy), func(DailyObservation) error { return nil }); err == nil {
		t.Fatal("expected missing stable-probe schema error")
	}
}
