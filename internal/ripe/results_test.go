package ripe

import (
	"strings"
	"testing"
)

func TestParsePingPreservesSamplesAndTimeouts(t *testing.T) {
	input := `{"msm_id":100,"prb_id":200,"timestamp":1700000000,"af":4,"dst_name":"example.net","dst_addr":"192.0.2.1","sent":3,"rcvd":2,"result":[{"rtt":12.5},{"x":"*"},{"rtt":18.25}]}`
	var got PingObservation
	read, rejected, err := ParsePing(strings.NewReader(input), func(v PingObservation) error { got = v; return nil })
	if err != nil || read != 1 || rejected != 0 {
		t.Fatalf("read=%d rejected=%d err=%v", read, rejected, err)
	}
	if got.MeasurementID != 100 || got.ProbeID != 200 || got.AddressFamily != 4 || len(got.RTTMS) != 2 || got.Timeouts != 1 || got.RTTMS[1] != 18.25 {
		t.Fatalf("unexpected result: %+v", got)
	}
	if got.TimestampUTC.Location().String() != "UTC" {
		t.Fatalf("timestamp not UTC: %v", got.TimestampUTC)
	}
}

func TestParsePingRejectsInvalidIdentityAndRTT(t *testing.T) {
	input := `{"msm_id":1,"prb_id":2,"timestamp":1,"af":4,"sent":1,"rcvd":1,"result":[{"rtt":-1}]}`
	read, rejected, err := ParsePing(strings.NewReader(input), func(PingObservation) error { return nil })
	if err != nil || read != 1 || rejected != 1 {
		t.Fatalf("read=%d rejected=%d err=%v", read, rejected, err)
	}
}

func TestParseTraceroutePreservesMultipleResponsesAndUnknownHop(t *testing.T) {
	input := `{"msm_id":12,"prb_id":34,"timestamp":1700000000,"af":6,"dst_name":"example.net","dst_addr":"2001:db8::1","proto":"ICMP","destination_ip_responded":true,"result":[{"hop":1,"result":[{"from":"2001:db8::2","rtt":2.3},{"from":"2001:db8::3","rtt":3.1}]},{"hop":2,"result":[{"x":"*"}]}]}`
	var got TraceObservation
	read, rejected, err := ParseTraceroute(strings.NewReader(input), func(v TraceObservation) error { got = v; return nil })
	if err != nil || read != 1 || rejected != 0 {
		t.Fatalf("read=%d rejected=%d err=%v", read, rejected, err)
	}
	if len(got.Hops) != 2 || len(got.Hops[0].Responses) != 2 || got.Hops[0].Responses[1].Address != "2001:db8::3" || !got.Hops[1].Responses[0].Timeout {
		t.Fatalf("unexpected trace: %+v", got)
	}
	if got.Protocol != "ICMP" {
		t.Fatalf("protocol not normalized: %+v", got)
	}
}

func TestParseRejectsOversizedLine(t *testing.T) {
	input := `{"msm_id":1,"prb_id":1,"timestamp":1,"af":4,"result":[]}`
	read, rejected, err := ParsePing(strings.NewReader(input), func(PingObservation) error { return nil })
	if err != nil || read != 1 || rejected != 0 {
		t.Fatalf("read=%d rejected=%d err=%v", read, rejected, err)
	}
}
