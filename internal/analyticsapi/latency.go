package analyticsapi

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxLatencyCSVBytes int64 = 250_000_000

var latencyCSVName = regexp.MustCompile(`^geocables-latency-daily-.+\.csv$`)

type latencyRow struct {
	Date          string   `json:"date_utc"`
	ProbeID       string   `json:"probe_id"`
	ProbeCountry  string   `json:"probe_country"`
	Target        string   `json:"target"`
	TargetCountry string   `json:"target_country"`
	Samples       int      `json:"samples"`
	Median        *float64 `json:"median_rtt_ms"`
	P90           *float64 `json:"p90_rtt_ms"`
	Minimum       *float64 `json:"minimum_rtt_ms"`
	Hops          *float64 `json:"average_hops"`
}

type latencySeriesPoint struct {
	Date         string   `json:"date_utc"`
	MedianRTTMS  float64  `json:"median_rtt_ms"`
	P90RTTMS     *float64 `json:"p90_rtt_ms"`
	MinimumRTTMS *float64 `json:"minimum_rtt_ms"`
	AverageHops  *float64 `json:"average_hops"`
	PathCount    int      `json:"path_count"`
	SampleCount  int      `json:"sample_count"`
}

func (s *Server) latencyOptions(w http.ResponseWriter, r *http.Request) {
	path, rows, err := s.readLatencyRows()
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "snapshot_unavailable", "No bounded normalized GeoCables daily-latency snapshot is available.")
		return
	}
	probes, countries, targets := map[string]string{}, map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		probes[row.ProbeID] = row.ProbeCountry
		countries[row.TargetCountry] = true
		targets[row.Target] = true
	}
	probeOptions := make([]map[string]string, 0, len(probes))
	for id, country := range probes {
		probeOptions = append(probeOptions, map[string]string{"id": id, "country": country})
	}
	sort.Slice(probeOptions, func(i, j int) bool { return probeOptions[i]["id"] < probeOptions[j]["id"] })
	countryOptions := sortedKeys(countries)
	targetOptions := sortedKeys(targets)
	if len(targetOptions) > 500 {
		targetOptions = targetOptions[:500]
	}
	count := len(rows)
	writeJSON(w, r, http.StatusOK, envelope{Data: map[string]any{"probes": probeOptions, "target_countries": countryOptions, "targets": targetOptions}, SnapshotID: strings.TrimSuffix(filepath.Base(path), ".csv"), Sources: []string{"GeoCables"}, SampleCount: &count})
}

func (s *Server) latency(w http.ResponseWriter, r *http.Request) {
	probeID := strings.TrimSpace(r.URL.Query().Get("probe_id"))
	if probeID == "" {
		writeError(w, r, http.StatusBadRequest, "probe_required", "Select a source measurement point using probe_id.")
		return
	}
	if country := r.URL.Query().Get("target_country"); country != "" &&
		(len(country) != 2 || !isCountryCode(country)) {
		writeError(w, r, http.StatusBadRequest, "invalid_target_country", "target_country must be a two-letter country code.")
		return
	}
	_, _, apiErr := boundedRange(r.URL.Query(), time.Time{})
	if apiErr != nil {
		writeAPIError(w, r, http.StatusBadRequest, apiErr.Code, apiErr.Message)
		return
	}
	limit := 400
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 1000 {
			writeError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be an integer from 1 to 1000.")
			return
		}
		limit = parsed
	}
	metric := r.URL.Query().Get("metric")
	if metric == "" {
		metric = "median"
	}
	if metric != "median" && metric != "p90" && metric != "minimum" && metric != "hops" {
		writeError(w, r, http.StatusBadRequest, "invalid_metric", "metric must be median, p90, minimum, or hops.")
		return
	}
	snapshotPath, rows, err := s.readLatencyRows()
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "snapshot_unavailable", "No bounded normalized GeoCables daily-latency snapshot is available.")
		return
	}
	grouped := map[string][]latencyRow{}
	probeCountry := ""
	var latest time.Time
	for _, row := range rows {
		if row.ProbeID != probeID {
			continue
		}
		if country := r.URL.Query().Get("target_country"); country != "" && !strings.EqualFold(row.TargetCountry, country) {
			continue
		}
		if target := r.URL.Query().Get("target"); target != "" && !strings.EqualFold(row.Target, target) {
			continue
		}
		probeCountry = row.ProbeCountry
		grouped[row.Date] = append(grouped[row.Date], row)
		if day, ok := observationDate(row.Date); ok && day.After(latest) {
			latest = day
		}
	}
	start, stop, apiErr := boundedRange(r.URL.Query(), latest)
	if apiErr != nil {
		writeAPIError(w, r, http.StatusBadRequest, apiErr.Code, apiErr.Message)
		return
	}
	from, to := dateString(start), dateString(stop)
	dates := make([]string, 0, len(grouped))
	for date := range grouped {
		if (from != "" && date < from) || (to != "" && date > to) {
			continue
		}
		dates = append(dates, date)
	}
	sort.Strings(dates)
	points := make([]latencySeriesPoint, 0, len(dates))
	for _, date := range dates {
		dayRows := grouped[date]
		medians, p90s, minima, hops := []float64{}, []float64{}, []float64{}, []float64{}
		samples := 0
		for _, row := range dayRows {
			if row.Median != nil {
				medians = append(medians, *row.Median)
			}
			if row.P90 != nil {
				p90s = append(p90s, *row.P90)
			}
			if row.Minimum != nil {
				minima = append(minima, *row.Minimum)
			}
			if row.Hops != nil {
				hops = append(hops, *row.Hops)
			}
			samples += row.Samples
		}
		if len(medians) == 0 {
			continue
		}
		point := latencySeriesPoint{Date: date, MedianRTTMS: medianOf(medians), P90RTTMS: optionalMedian(p90s), MinimumRTTMS: optionalMedian(minima), AverageHops: optionalMedian(hops), PathCount: len(dayRows), SampleCount: samples}
		points = append(points, point)
	}
	// Page newest first while returning each chart page in chronological order.
	sort.Slice(points, func(i, j int) bool { return points[i].Date > points[j].Date })
	total := len(points)
	points, nextCursor, apiErr := cursorPage(points, limit, r.URL.Query().Get("cursor"), cursorScope(r))
	if apiErr != nil {
		writeAPIError(w, r, http.StatusBadRequest, apiErr.Code, apiErr.Message)
		return
	}
	sort.Slice(points, func(i, j int) bool { return points[i].Date < points[j].Date })
	var values []float64
	for _, point := range points {
		switch metric {
		case "median":
			values = append(values, point.MedianRTTMS)
		case "p90":
			if point.P90RTTMS != nil {
				values = append(values, *point.P90RTTMS)
			}
		case "minimum":
			if point.MinimumRTTMS != nil {
				values = append(values, *point.MinimumRTTMS)
			}
		case "hops":
			if point.AverageHops != nil {
				values = append(values, *point.AverageHops)
			}
		}
	}
	count := len(values)
	var observationRange map[string]any
	if len(points) != 0 {
		observationRange = map[string]any{"from": points[0].Date, "to": points[len(points)-1].Date}
	}
	writeJSON(w, r, http.StatusOK, envelope{Data: map[string]any{"probe_id": probeID, "probe_country": probeCountry, "target_country": r.URL.Query().Get("target_country"), "target": r.URL.Query().Get("target"), "metric": metric, "metric_values": values, "points": points, "pagination": map[string]any{"limit": limit, "total": total, "next_cursor": nextCursor}, "filters": map[string]string{"date_from": from, "date_to": to}, "aggregation": "per UTC day, median of the selected probe's published path-level daily aggregates"}, SnapshotID: strings.TrimSuffix(filepath.Base(snapshotPath), ".csv"), ObservationRange: observationRange, Sources: []string{"GeoCables"}, SampleCount: &count, Warnings: []string{"This is an aggregation of published daily path-level metrics; it is not a packet-level RTT distribution."}})
}

func (s *Server) readLatencyRows() (string, []latencyRow, error) {
	directory := filepath.Join(s.dataDir, "normalized")
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() > entries[j].Name() })
	for _, entry := range entries {
		if entry.IsDir() || !latencyCSVName.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		info, statErr := os.Stat(path)
		if statErr != nil {
			return "", nil, statErr
		}
		if info.Size() > maxLatencyCSVBytes {
			return "", nil, fmt.Errorf("daily-latency snapshot exceeds %d bytes", maxLatencyCSVBytes)
		}
		s.latencyMu.RLock()
		if s.latencyFile == path && s.latencySize == info.Size() && s.latencyModTime.Equal(info.ModTime()) && s.latencyRows != nil {
			cached := s.latencyRows
			s.latencyMu.RUnlock()
			return path, cached, nil
		}
		s.latencyMu.RUnlock()
		file, openErr := os.Open(path)
		if openErr != nil {
			return "", nil, openErr
		}
		reader := csv.NewReader(file)
		reader.FieldsPerRecord = -1
		header, readErr := reader.Read()
		if readErr != nil {
			_ = file.Close()
			return "", nil, readErr
		}
		indexes := map[string]int{}
		for i, field := range header {
			indexes[strings.TrimPrefix(strings.TrimSpace(field), "\ufeff")] = i
		}
		rows := make([]latencyRow, 0, 10000)
		for {
			record, rowErr := reader.Read()
			if rowErr == io.EOF {
				break
			}
			if rowErr != nil {
				continue
			}
			get := func(key string) string {
				index, ok := indexes[key]
				if !ok || index >= len(record) {
					return ""
				}
				return record[index]
			}
			date, valid := observationDate(get("observation_date_utc"))
			if !valid {
				continue
			}
			rows = append(rows, latencyRow{Date: dateString(date), ProbeID: get("probe_id"), ProbeCountry: get("probe_country"), Target: get("target"), TargetCountry: get("target_country"), Samples: atoiDefault(get("samples")), Median: floatPointer(get("median_rtt_ms")), P90: floatPointer(get("p90_rtt_ms")), Minimum: floatPointer(get("minimum_rtt_ms")), Hops: floatPointer(get("average_hops"))})
		}
		_ = file.Close()
		s.latencyMu.Lock()
		s.latencyFile, s.latencySize, s.latencyModTime, s.latencyRows = path, info.Size(), info.ModTime(), rows
		s.latencyMu.Unlock()
		return path, rows, nil
	}
	return "", nil, os.ErrNotExist
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func isCountryCode(value string) bool {
	for _, c := range value {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return true
}

func medianOf(values []float64) float64 {
	sort.Float64s(values)
	middle := len(values) / 2
	if len(values)%2 == 1 {
		return values[middle]
	}
	return (values[middle-1] + values[middle]) / 2
}

func optionalMedian(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	value := medianOf(values)
	return &value
}

func floatPointer(value string) *float64 {
	if value == "" {
		return nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 {
		return nil
	}
	return &parsed
}

func atoiDefault(value string) int {
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return parsed
}
