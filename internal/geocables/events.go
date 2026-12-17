package geocables

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RouteEvent records an upstream GeoCables detector result. It is not an event
// produced by this application's independent analytics engine.
type RouteEvent struct {
	DetectedAtUTC time.Time `json:"detected_at_utc"`
	EventType     string    `json:"event_type"`
	Severity      string    `json:"severity"`
	Source        string    `json:"source_city"`
	Target        string    `json:"target_city"`
	CableID       string    `json:"cable_id"`
	CableName     string    `json:"cable_name"`
	CurrentRTTMS  *float64  `json:"rtt_current_ms"`
	BaselineRTTMS *float64  `json:"rtt_baseline_ms"`
	Ratio         *float64  `json:"ratio"`
	Description   string    `json:"description"`
	CablePage     string    `json:"cable_page"`
	ProbeCountry  string    `json:"probe_country"`
	ProbeID       string    `json:"probe_id"`
}

var routeEventColumns = []string{"detected_at_utc", "event_type", "severity", "source_city", "target_city", "cable_id", "cable_name", "rtt_current_ms", "rtt_baseline_ms", "ratio", "description", "cable_page", "probe_country", "probe_id"}

func ParseRouteEvents(r io.Reader, emit func(RouteEvent) error, reject ...func(uint64, []string, error) error) (read, rejected uint64, err error) {
	return parseRows(r, routeEventColumns, func(row []string, idx map[string]int) error {
		e, err := parseRouteEvent(row, idx)
		if err != nil {
			return err
		}
		if err := emit(e); err != nil {
			return emitError{err}
		}
		return nil
	}, reject...)
}

func parseRouteEvent(row []string, idx map[string]int) (RouteEvent, error) {
	var e RouteEvent
	get := columnGetter(row, idx)
	date, err := get("detected_at_utc")
	if err != nil {
		return e, err
	}
	e.DetectedAtUTC, err = time.Parse("2006-01-02 15:04:05", date)
	if err != nil {
		return e, fmt.Errorf("invalid detected_at_utc")
	}
	e.DetectedAtUTC = e.DetectedAtUTC.UTC()
	if e.EventType, err = get("event_type"); err != nil {
		return e, err
	}
	if !oneOf(e.EventType, "hop_anomaly", "spike", "alert_created", "alert_improving", "alert_resolved", "anomaly_confirmed") {
		return e, fmt.Errorf("invalid event_type")
	}
	if e.Severity, err = get("severity"); err != nil {
		return e, err
	}
	if !oneOf(e.Severity, "info", "warning", "critical") {
		return e, fmt.Errorf("invalid severity")
	}
	for key, dest := range map[string]*string{"source_city": &e.Source, "target_city": &e.Target, "cable_id": &e.CableID, "cable_name": &e.CableName, "description": &e.Description, "cable_page": &e.CablePage, "probe_country": &e.ProbeCountry, "probe_id": &e.ProbeID} {
		*dest, err = get(key)
		if err != nil {
			return e, err
		}
	}
	if e.ProbeCountry != "" && len(e.ProbeCountry) != 2 {
		return e, fmt.Errorf("invalid probe_country")
	}
	if e.CablePage != "" {
		u, parseErr := url.Parse(e.CablePage)
		if parseErr != nil || u.Scheme != "https" || u.Host != "geocables.com" {
			return e, fmt.Errorf("invalid cable_page")
		}
	}
	for key, dest := range map[string]**float64{"rtt_current_ms": &e.CurrentRTTMS, "rtt_baseline_ms": &e.BaselineRTTMS, "ratio": &e.Ratio} {
		value, getErr := get(key)
		if getErr != nil {
			return e, getErr
		}
		if value == "" {
			continue
		}
		n, parseErr := strconv.ParseFloat(value, 64)
		if parseErr != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return e, fmt.Errorf("invalid %s", key)
		}
		*dest = &n
	}
	if e.CurrentRTTMS != nil && e.BaselineRTTMS != nil && *e.BaselineRTTMS == 0 && e.Ratio != nil {
		return e, fmt.Errorf("ratio cannot be checked against a zero baseline")
	}
	return e, nil
}

// ExitNetwork is a measurement-point observation, not a country-wide traffic share.
type ExitNetwork struct {
	ObservationDate time.Time `json:"observation_date_utc"`
	ProbeCountry    string    `json:"probe_country"`
	ProbeID         string    `json:"probe_id"`
	ASN             string    `json:"exit_asn"`
	Network         string    `json:"exit_network"`
	Traces          uint64    `json:"traces"`
	SharePercent    float64   `json:"share_pct"`
}

var exitColumns = []string{"observation_date", "probe_country", "probe_id", "exit_asn", "exit_network", "traces", "share_pct"}

func ParseExitNetworks(r io.Reader, emit func(ExitNetwork) error, reject ...func(uint64, []string, error) error) (read, rejected uint64, err error) {
	return parseRows(r, exitColumns, func(row []string, idx map[string]int) error {
		var n ExitNetwork
		get := columnGetter(row, idx)
		date, err := get("observation_date")
		if err != nil {
			return err
		}
		n.ObservationDate, err = time.Parse("2006-01-02", date)
		if err != nil {
			return fmt.Errorf("invalid observation_date")
		}
		n.ObservationDate = n.ObservationDate.UTC()
		if n.ProbeCountry, err = get("probe_country"); err != nil || len(n.ProbeCountry) != 2 {
			return fmt.Errorf("invalid probe_country")
		}
		if n.ProbeID, err = get("probe_id"); err != nil || n.ProbeID == "" {
			return fmt.Errorf("invalid probe_id")
		}
		if n.ASN, err = get("exit_asn"); err != nil || !(n.ASN == "" || strings.EqualFold(n.ASN, "unknown") || strings.EqualFold(n.ASN, "unclassified") || (strings.HasPrefix(n.ASN, "AS") && len(n.ASN) >= 3)) {
			return fmt.Errorf("invalid exit_asn")
		}
		if n.Network, err = get("exit_network"); err != nil || n.Network == "" {
			return fmt.Errorf("invalid exit_network")
		}
		traces, err := get("traces")
		if err != nil {
			return err
		}
		n.Traces, err = strconv.ParseUint(traces, 10, 64)
		if err != nil || n.Traces == 0 {
			return fmt.Errorf("invalid traces")
		}
		share, err := get("share_pct")
		if err != nil {
			return err
		}
		n.SharePercent, err = strconv.ParseFloat(share, 64)
		if err != nil || math.IsNaN(n.SharePercent) || math.IsInf(n.SharePercent, 0) || n.SharePercent < 0 || n.SharePercent > 100 {
			return fmt.Errorf("invalid share_pct")
		}
		if err := emit(n); err != nil {
			return emitError{err}
		}
		return nil
	}, reject...)
}

type emitError struct{ error }

func parseRows(r io.Reader, required []string, parse func([]string, map[string]int) error, reject ...func(uint64, []string, error) error) (read, rejected uint64, err error) {
	c := csv.NewReader(r)
	c.FieldsPerRecord = -1
	c.ReuseRecord = true
	header, err := c.Read()
	if err != nil {
		return 0, 0, fmt.Errorf("read CSV header: %w", err)
	}
	idx := make(map[string]int, len(header))
	for i, name := range header {
		idx[strings.TrimSpace(strings.TrimPrefix(name, "\ufeff"))] = i
	}
	for _, name := range required {
		if _, ok := idx[name]; !ok {
			return 0, 0, fmt.Errorf("missing required GeoCables column %q", name)
		}
	}
	for {
		row, readErr := c.Read()
		if errors.Is(readErr, io.EOF) {
			return read, rejected, nil
		}
		read++
		if readErr != nil {
			rejected++
			if len(reject) > 0 {
				if err := reject[0](read+1, row, readErr); err != nil {
					return read, rejected, err
				}
			}
			continue
		}
		if err := parse(row, idx); err != nil {
			var fatal emitError
			if errors.As(err, &fatal) {
				return read, rejected, fatal.error
			}
			rejected++
			if len(reject) > 0 {
				if e := reject[0](read+1, row, err); e != nil {
					return read, rejected, e
				}
			}
		}
	}
}

func columnGetter(row []string, idx map[string]int) func(string) (string, error) {
	return func(key string) (string, error) {
		i, ok := idx[key]
		if !ok {
			return "", fmt.Errorf("missing column %q", key)
		}
		if i >= len(row) {
			return "", fmt.Errorf("missing value for %q", key)
		}
		return strings.TrimSpace(row[i]), nil
	}
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
