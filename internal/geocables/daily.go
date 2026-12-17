package geocables

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// DailyObservation is GeoCables' published daily aggregate, not packet-level data.
type DailyObservation struct {
	ObservationDate time.Time `json:"observation_date"`
	ProbeID         string    `json:"probe_id"`
	ProbeCountry    string    `json:"probe_country"`
	Target          string    `json:"target_city"`
	TargetCountry   string    `json:"target_country"`
	Samples         uint64    `json:"samples"`
	MedianRTTMS     *float64  `json:"rtt_median_ms"`
	P90RTTMS        *float64  `json:"rtt_p90_ms"`
	MinimumRTTMS    *float64  `json:"rtt_min_ms"`
	AverageHops     float64   `json:"hops_avg"`
	TargetRecheck   bool      `json:"target_recheck"`
}

var dailyColumns = []string{"observation_date", "probe_city", "target_city", "target_country", "samples", "rtt_median_ms", "rtt_p90_ms", "rtt_min_ms", "hops_avg", "probe_country", "probe_id", "target_recheck"}

func ParseDaily(r io.Reader, emit func(DailyObservation) error, reject ...func(uint64, []string, error) error) (read, rejected uint64, err error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true
	header, err := cr.Read()
	if err != nil {
		return 0, 0, fmt.Errorf("read CSV header: %w", err)
	}
	idx := make(map[string]int, len(header))
	for i, name := range header {
		idx[strings.TrimSpace(strings.TrimPrefix(name, "\ufeff"))] = i
	}
	for _, name := range dailyColumns {
		if _, ok := idx[name]; !ok {
			return 0, 0, fmt.Errorf("missing required GeoCables column %q", name)
		}
	}
	for line := uint64(2); ; line++ {
		record, readErr := cr.Read()
		if errors.Is(readErr, io.EOF) {
			return read, rejected, nil
		}
		read++
		if readErr != nil {
			rejected++
			if len(reject) > 0 {
				if err := reject[0](line, record, readErr); err != nil {
					return read, rejected, err
				}
			}
			continue
		}
		observation, parseErr := parseRecord(record, idx)
		if parseErr != nil {
			rejected++
			if len(reject) > 0 {
				if err := reject[0](line, record, parseErr); err != nil {
					return read, rejected, err
				}
			}
			continue
		}
		if err := emit(observation); err != nil {
			return read, rejected, fmt.Errorf("emit row %d: %w", line, err)
		}
	}
}

func parseRecord(row []string, idx map[string]int) (DailyObservation, error) {
	get := func(k string) (string, error) {
		i := idx[k]
		if i >= len(row) {
			return "", fmt.Errorf("column %s missing", k)
		}
		return strings.TrimSpace(row[i]), nil
	}
	var o DailyObservation
	date, e := get("observation_date")
	if e != nil {
		return o, e
	}
	o.ObservationDate, e = time.Parse("2006-01-02", date)
	if e != nil {
		return o, e
	}
	o.ObservationDate = o.ObservationDate.UTC()
	if o.ProbeID, e = get("probe_id"); e != nil || o.ProbeID == "" {
		return o, fmt.Errorf("invalid probe_id")
	}
	if o.ProbeCountry, e = get("probe_country"); e != nil || len(o.ProbeCountry) != 2 {
		return o, fmt.Errorf("invalid probe_country")
	}
	if o.Target, e = get("target_city"); e != nil || o.Target == "" {
		return o, fmt.Errorf("invalid target_city")
	}
	if o.TargetCountry, e = get("target_country"); e != nil || len(o.TargetCountry) != 2 {
		return o, fmt.Errorf("invalid target_country")
	}
	samples, e := get("samples")
	if e != nil {
		return o, e
	}
	o.Samples, e = strconv.ParseUint(samples, 10, 64)
	if e != nil || o.Samples == 0 {
		return o, fmt.Errorf("invalid samples")
	}
	for key, dest := range map[string]*float64{"hops_avg": &o.AverageHops} {
		value, e := get(key)
		if e != nil {
			return o, e
		}
		*dest, e = strconv.ParseFloat(value, 64)
		if e != nil || math.IsNaN(*dest) || math.IsInf(*dest, 0) || *dest < 0 {
			return o, fmt.Errorf("invalid %s", key)
		}
	}
	for key, dest := range map[string]**float64{"rtt_median_ms": &o.MedianRTTMS, "rtt_min_ms": &o.MinimumRTTMS} {
		value, e := get(key)
		if e != nil {
			return o, e
		}
		if value != "" {
			parsed, parseErr := strconv.ParseFloat(value, 64)
			if parseErr != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 {
				return o, fmt.Errorf("invalid %s", key)
			}
			*dest = &parsed
		}
	}
	p90, e := get("rtt_p90_ms")
	if e != nil {
		return o, e
	}
	if p90 != "" {
		value, parseErr := strconv.ParseFloat(p90, 64)
		if parseErr != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return o, fmt.Errorf("invalid rtt_p90_ms")
		}
		o.P90RTTMS = &value
	}
	if o.MinimumRTTMS != nil && o.MedianRTTMS != nil && *o.MinimumRTTMS > *o.MedianRTTMS {
		return o, fmt.Errorf("minimum RTT exceeds median")
	}
	if o.MedianRTTMS != nil && o.P90RTTMS != nil && *o.MedianRTTMS > *o.P90RTTMS {
		return o, fmt.Errorf("RTT quantiles are not ordered")
	}
	recheck, e := get("target_recheck")
	if e != nil {
		return o, e
	}
	o.TargetRecheck = strings.EqualFold(recheck, "yes")
	return o, nil
}

func WriteNormalized(w io.Writer, observations io.Reader) (uint64, uint64, error) {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"observation_date_utc", "probe_id", "probe_country", "target", "target_country", "samples", "median_rtt_ms", "p90_rtt_ms", "minimum_rtt_ms", "average_hops", "target_recheck"})
	read, rejected, err := ParseDaily(observations, func(o DailyObservation) error {
		median, minimum, p90 := "", "", ""
		if o.MedianRTTMS != nil {
			median = strconv.FormatFloat(*o.MedianRTTMS, 'f', -1, 64)
		}
		if o.MinimumRTTMS != nil {
			minimum = strconv.FormatFloat(*o.MinimumRTTMS, 'f', -1, 64)
		}
		if o.P90RTTMS != nil {
			p90 = strconv.FormatFloat(*o.P90RTTMS, 'f', -1, 64)
		}
		return out.Write([]string{o.ObservationDate.Format("2006-01-02T15:04:05Z"), o.ProbeID, strings.ToUpper(o.ProbeCountry), o.Target, strings.ToUpper(o.TargetCountry), strconv.FormatUint(o.Samples, 10), median, p90, minimum, strconv.FormatFloat(o.AverageHops, 'f', -1, 64), strconv.FormatBool(o.TargetRecheck)})
	})
	out.Flush()
	if flushErr := out.Error(); err == nil {
		err = flushErr
	}
	return read, rejected, err
}
