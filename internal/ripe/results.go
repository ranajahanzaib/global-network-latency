// Package ripe parses public RIPE Atlas ping and traceroute result streams.
package ripe

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
)

type PingObservation struct {
	MeasurementID uint64    `json:"measurement_id"`
	ProbeID       uint64    `json:"probe_id"`
	ProbeCountry  string    `json:"probe_country,omitempty"`
	TimestampUTC  time.Time `json:"timestamp_utc"`
	AddressFamily int       `json:"address_family"`
	Target        string    `json:"target,omitempty"`
	DestinationIP string    `json:"destination_ip,omitempty"`
	Sent          int       `json:"sent"`
	Received      int       `json:"received"`
	Timeouts      int       `json:"timeouts"`
	RTTMS         []float64 `json:"rtt_ms"`
	Errors        []string  `json:"errors,omitempty"`
}

type TraceObservation struct {
	MeasurementID          uint64    `json:"measurement_id"`
	ProbeID                uint64    `json:"probe_id"`
	ProbeCountry           string    `json:"probe_country,omitempty"`
	TimestampUTC           time.Time `json:"timestamp_utc"`
	AddressFamily          int       `json:"address_family"`
	Target                 string    `json:"target,omitempty"`
	DestinationIP          string    `json:"destination_ip,omitempty"`
	Protocol               string    `json:"protocol,omitempty"`
	DestinationIPResponded *bool     `json:"destination_ip_responded,omitempty"`
	Hops                   []Hop     `json:"hops"`
}

type Hop struct {
	Position  int        `json:"position"`
	Error     string     `json:"error,omitempty"`
	Responses []Response `json:"responses"`
}

type Response struct {
	Address string   `json:"address,omitempty"`
	RTTMS   *float64 `json:"rtt_ms,omitempty"`
	Timeout bool     `json:"timeout"`
	Late    bool     `json:"late,omitempty"`
	Errors  []string `json:"errors,omitempty"`
}

type resultHeader struct {
	MeasurementID uint64 `json:"msm_id"`
	ProbeID       uint64 `json:"prb_id"`
	Timestamp     int64  `json:"timestamp"`
	AddressFamily int    `json:"af"`
	Target        string `json:"dst_name"`
	DestinationIP string `json:"dst_addr"`
}

type observationHeader struct {
	MeasurementID uint64    `json:"measurement_id"`
	ProbeID       uint64    `json:"probe_id"`
	TimestampUTC  time.Time `json:"timestamp_utc"`
	AddressFamily int       `json:"address_family"`
	Target        string    `json:"target,omitempty"`
	DestinationIP string    `json:"destination_ip,omitempty"`
}

func ParsePing(r io.Reader, emit func(PingObservation) error, reject ...func(uint64, json.RawMessage, error) error) (read, rejected uint64, err error) {
	return parseLines(r, func(raw json.RawMessage) error {
		var v struct {
			resultHeader
			Sent     int               `json:"sent"`
			Received int               `json:"rcvd"`
			Result   []json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		h, err := header(v.resultHeader)
		if err != nil {
			return err
		}
		o := PingObservation{MeasurementID: h.MeasurementID, ProbeID: h.ProbeID, TimestampUTC: h.TimestampUTC, AddressFamily: h.AddressFamily, Target: h.Target, DestinationIP: h.DestinationIP}
		if v.Sent < 0 || v.Received < 0 || v.Received > v.Sent {
			return fmt.Errorf("invalid packet counts")
		}
		o.Sent, o.Received = v.Sent, v.Received
		for _, item := range v.Result {
			var sample map[string]json.RawMessage
			if err := json.Unmarshal(item, &sample); err != nil {
				return err
			}
			if _, ok := sample["x"]; ok {
				o.Timeouts++
				continue
			}
			if message := errorMessage(sample["error"]); message != "" {
				o.Errors = append(o.Errors, message)
				continue
			}
			var rtt float64
			if b, ok := sample["rtt"]; !ok {
				continue
			} else if err := json.Unmarshal(b, &rtt); err != nil || !finiteNonnegative(rtt) {
				return fmt.Errorf("invalid RTT sample")
			}
			o.RTTMS = append(o.RTTMS, rtt)
		}
		if o.Received < len(o.RTTMS) {
			return fmt.Errorf("received count smaller than successful RTT samples")
		}
		if err := emit(o); err != nil {
			return emitError{err}
		}
		return nil
	}, reject...)
}

func ParseTraceroute(r io.Reader, emit func(TraceObservation) error, reject ...func(uint64, json.RawMessage, error) error) (read, rejected uint64, err error) {
	return parseLines(r, func(raw json.RawMessage) error {
		var v struct {
			resultHeader
			Protocol             string            `json:"proto"`
			DestinationResponded *bool             `json:"destination_ip_responded"`
			Result               []json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		h, err := header(v.resultHeader)
		if err != nil {
			return err
		}
		o := TraceObservation{MeasurementID: h.MeasurementID, ProbeID: h.ProbeID, TimestampUTC: h.TimestampUTC, AddressFamily: h.AddressFamily, Target: h.Target, DestinationIP: h.DestinationIP}
		o.Protocol, o.DestinationIPResponded = v.Protocol, v.DestinationResponded
		for _, rawHop := range v.Result {
			var hop struct {
				Position int               `json:"hop"`
				Error    string            `json:"error"`
				Result   []json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal(rawHop, &hop); err != nil {
				return err
			}
			position := hop.Position
			if position < 1 {
				return fmt.Errorf("invalid hop position")
			}
			h := Hop{Position: position, Error: hop.Error}
			for _, rawResponse := range hop.Result {
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(rawResponse, &fields); err != nil {
					return err
				}
				resp := Response{}
				if _, ok := fields["x"]; ok {
					resp.Timeout = true
				}
				if _, ok := fields["late"]; ok {
					resp.Late = true
				}
				_ = json.Unmarshal(fields["from"], &resp.Address)
				if b, ok := fields["rtt"]; ok {
					var value float64
					if err := json.Unmarshal(b, &value); err != nil || !finiteNonnegative(value) {
						return fmt.Errorf("invalid hop RTT")
					}
					resp.RTTMS = &value
				}
				if message := errorMessage(fields["err"]); message != "" {
					resp.Errors = append(resp.Errors, message)
				}
				h.Responses = append(h.Responses, resp)
			}
			o.Hops = append(o.Hops, h)
		}
		if err := emit(o); err != nil {
			return emitError{err}
		}
		return nil
	}, reject...)
}

func header(h resultHeader) (observationHeader, error) {
	if h.MeasurementID == 0 || h.ProbeID == 0 || h.Timestamp <= 0 || (h.AddressFamily != 4 && h.AddressFamily != 6) {
		return observationHeader{}, fmt.Errorf("missing or invalid measurement identity, timestamp, or address family")
	}
	return observationHeader{MeasurementID: h.MeasurementID, ProbeID: h.ProbeID, TimestampUTC: time.Unix(h.Timestamp, 0).UTC(), AddressFamily: h.AddressFamily, Target: h.Target, DestinationIP: h.DestinationIP}, nil
}

type emitError struct{ error }

func parseLines(r io.Reader, parse func(json.RawMessage) error, reject ...func(uint64, json.RawMessage, error) error) (read, rejected uint64, err error) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" {
			continue
		}
		read++
		if e := parse(json.RawMessage(line)); e != nil {
			var fatal emitError
			if errors.As(e, &fatal) {
				return read, rejected, fatal.error
			}
			rejected++
			if len(reject) > 0 {
				if err := reject[0](read, json.RawMessage(line), e); err != nil {
					return read, rejected, err
				}
			}
			continue
		}
	}
	if e := s.Err(); e != nil {
		return read, rejected, e
	}
	return read, rejected, nil
}

func errorMessage(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		if s, ok := obj["message"].(string); ok {
			return s
		}
		if s, ok := obj["error"].(string); ok {
			return s
		}
	}
	return strings.TrimSpace(string(raw))
}

func finiteNonnegative(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 }
