// Package analyticsapi serves bounded, read-only views of local analytical artifacts.
package analyticsapi

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ranajahanzaib/global-network-latency/packages/contracts"
)

const maxArtifactBytes = 50_000_000

var datePattern = regexp.MustCompile(`^\d{8}\.json$`)

type Server struct {
	dataDir        string
	latencyMu      sync.RWMutex
	latencyFile    string
	latencySize    int64
	latencyModTime time.Time
	latencyRows    []latencyRow
}

type envelope struct {
	Data             any            `json:"data"`
	SnapshotID       string         `json:"snapshot_id,omitempty"`
	GeneratedAtUTC   string         `json:"generated_at_utc,omitempty"`
	ObservationRange map[string]any `json:"observation_range,omitempty"`
	Sources          []string       `json:"sources,omitempty"`
	SampleCount      *int           `json:"sample_count,omitempty"`
	Coverage         any            `json:"coverage,omitempty"`
	Warnings         []string       `json:"warnings,omitempty"`
}

type errorResponse struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func New(dataDir string) http.Handler {
	return NewWithOptions(dataDir, Options{})
}

func NewWithOptions(dataDir string, options Options) http.Handler {
	s := &Server{dataDir: dataDir}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /api/v1/overview", s.overview)
	mux.HandleFunc("GET /api/v1/latency/options", s.latencyOptions)
	mux.HandleFunc("GET /api/v1/latency", s.latency)
	mux.HandleFunc("GET /api/v1/coverage", s.coverage)
	mux.HandleFunc("GET /api/v1/map/coverage", s.mapCoverage)
	mux.HandleFunc("GET /api/v1/compare/sources", s.sourceComparison)
	mux.HandleFunc("GET /api/v1/anomalies", s.anomalies)
	mux.HandleFunc("GET /api/v1/incidents", s.incidents)
	mux.HandleFunc("GET /api/v1/paths/changes", s.pathChanges)
	mux.HandleFunc("GET /api/v1/paths", s.pathReport)
	mux.HandleFunc("GET /api/v1/route-events", s.routeEvents)
	mux.HandleFunc("GET /api/v1/exit-networks", s.exitNetworks)
	mux.HandleFunc("GET /api/v1/paths/compare", s.comparePaths)
	mux.HandleFunc("GET /api/v1/regions", s.regions)
	mux.HandleFunc("GET /api/v1/probes", s.probes)
	mux.HandleFunc("GET /api/v1/map/paths", s.mapPaths)
	mux.HandleFunc("GET /api/v1/map/anomalies", s.mapAnomalies)
	mux.HandleFunc("GET /api/v1/latency/matrix", func(w http.ResponseWriter, r *http.Request) { s.latencyAggregate(w, r, "latency/matrix", "", "") })
	mux.HandleFunc("GET /api/v1/latency/distribution", func(w http.ResponseWriter, r *http.Request) { s.latencyAggregate(w, r, "latency/distribution", "", "") })
	mux.HandleFunc("GET /api/v1/paths/{id}", s.pathDetail)
	mux.HandleFunc("GET /api/v1/paths/{id}/{part}", s.pathDetail)
	mux.HandleFunc("GET /api/v1/anomalies/{id}", s.anomalyDetail)
	mux.HandleFunc("GET /api/v1/incidents/{id}", s.incidentDetail)
	mux.HandleFunc("GET /api/v1/incidents/{id}/{part}", s.incidentDetail)
	mux.HandleFunc("GET /api/v1/regions/{code}", s.regionDetail)
	mux.HandleFunc("GET /api/v1/regions/{code}/{part}", s.regionDetail)
	mux.HandleFunc("GET /api/v1/probes/{id}", s.probeDetail)
	mux.HandleFunc("GET /api/v1/probes/{id}/{part}", s.probeDetail)
	mux.HandleFunc("GET /api/v1/asns/{asn}", s.asnDetail)
	mux.HandleFunc("GET /api/v1/compare/agreement", func(w http.ResponseWriter, r *http.Request) {
		s.compareDetail(w, r, "compare/agreement", "day_over_day_direction_checks")
	})
	mux.HandleFunc("GET /api/v1/compare/matches", func(w http.ResponseWriter, r *http.Request) { s.compareDetail(w, r, "compare/matches", "comparisons") })
	mux.HandleFunc("GET /api/v1/replay", s.replay)
	mux.HandleFunc("GET /api/v1/exports", s.exports)
	mux.HandleFunc("GET /api/v1/sources", s.sources)
	mux.HandleFunc("GET /api/v1/data-quality", s.dataQuality)
	mux.HandleFunc("GET /api/v1/pipeline/status", s.pipelineStatus)
	mux.HandleFunc("GET /api/v1/methodology", s.methodology)
	mux.HandleFunc("GET /api/v1/research/evaluation", s.researchEvaluation)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound, "not_found", "No API endpoint matches this path.")
	})
	return secureHandler(validateResourceRequests(mux), options)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusOK, map[string]any{"status": "ok", "service": "global-network-latency-analytics-api", "generated_at_utc": time.Now().UTC().Format(time.RFC3339)})
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	path, value, err := s.latestReport(datePattern)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No latency analysis report is available.")
		return
	}
	data := object(value)
	summary := object(data["summary"])
	count := number(summary["observations_read"])
	writeJSON(w, r, http.StatusOK, envelope{Data: value, SnapshotID: strings.TrimSuffix(filepath.Base(path), ".json"), GeneratedAtUTC: utcTimestamp(data["generated_at_utc"]), ObservationRange: map[string]any{"from": summary["observation_from_utc"], "to": summary["observation_to_utc"]}, Sources: []string{"GeoCables"}, SampleCount: &count, Warnings: []string{"GeoCables records are daily aggregates; statistical candidates do not establish a cause."}})
}

func (s *Server) coverage(w http.ResponseWriter, r *http.Request) {
	path, value, err := s.latestReport(regexp.MustCompile(`^duckdb-coverage-\d{8}\.json$`))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No DuckDB coverage report is available.")
		return
	}
	data := object(value)
	summary := object(data["summary"])
	count := number(summary["measurement_points"])
	writeJSON(w, r, http.StatusOK, envelope{Data: value, SnapshotID: strings.TrimSuffix(filepath.Base(path), ".json"), GeneratedAtUTC: utcTimestamp(data["generated_at_utc"]), Sources: []string{"GeoCables"}, SampleCount: &count})
}

func (s *Server) mapCoverage(w http.ResponseWriter, r *http.Request) {
	path, value, err := s.latestReport(regexp.MustCompile(`^duckdb-coverage-\d{8}\.json$`))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No country coverage report is available.")
		return
	}
	data := object(value)
	countries, _ := data["probe_country_coverage"].([]any)
	writeJSON(w, r, http.StatusOK, envelope{Data: countries, SnapshotID: strings.TrimSuffix(filepath.Base(path), ".json"), GeneratedAtUTC: utcTimestamp(data["generated_at_utc"]), Sources: []string{"GeoCables"}, Warnings: []string{"Coverage is country-level; probe coordinates and physical paths are not available."}})
}

func (s *Server) sourceComparison(w http.ResponseWriter, r *http.Request) {
	value, err := readJSONFile(filepath.Join(s.dataDir, "analysis", "cross-source-comparison.json"))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No cross-source comparison report is available.")
		return
	}
	data := object(value)
	comparisons, _ := data["comparisons"].([]any)
	count := len(comparisons)
	writeJSON(w, r, http.StatusOK, envelope{Data: value, SnapshotID: "cross-source-comparison", GeneratedAtUTC: utcTimestamp(data["generated_at_utc"]), Sources: []string{"GeoCables", "RIPE Atlas"}, SampleCount: &count, Warnings: []string{"Country/day cohorts are not paired by probe, endpoint, or path; differences are descriptive."}})
}

func (s *Server) anomalies(w http.ResponseWriter, r *http.Request) {
	s.listFromAnalysis(w, r, "anomalies", "observation_date_utc")
}

func (s *Server) incidents(w http.ResponseWriter, r *http.Request) {
	s.listFromAnalysis(w, r, "incidents", "candidate_start_utc")
}

func (s *Server) listFromAnalysis(w http.ResponseWriter, r *http.Request, key, dateField string) {
	path, value, err := s.latestReport(datePattern)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No latency analysis report is available.")
		return
	}
	data := object(value)
	items, _ := data[key].([]any)
	page, status, apiErr := paginate(r, items, dateField)
	if apiErr != nil {
		writeAPIError(w, r, status, apiErr.Code, apiErr.Message)
		return
	}
	summary := object(data["summary"])
	writeJSON(w, r, http.StatusOK, envelope{Data: page, SnapshotID: strings.TrimSuffix(filepath.Base(path), ".json"), GeneratedAtUTC: utcTimestamp(data["generated_at_utc"]), ObservationRange: map[string]any{"from": summary["observation_from_utc"], "to": summary["observation_to_utc"]}, Sources: []string{"GeoCables"}, SampleCount: intPointer(len(items)), Warnings: []string{"Anomaly and incident records are candidate evidence, not causal findings."}})
}

func (s *Server) pathChanges(w http.ResponseWriter, r *http.Request) {
	value, err := readJSONFile(filepath.Join(s.dataDir, "analysis", "path-analysis.json"))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No traceroute path-analysis report is available.")
		return
	}
	data := object(value)
	items, _ := data["path_changes"].([]any)
	page, status, apiErr := paginate(r, items, "after_timestamp_utc")
	if apiErr != nil {
		writeAPIError(w, r, status, apiErr.Code, apiErr.Message)
		return
	}
	writeJSON(w, r, http.StatusOK, envelope{Data: page, SnapshotID: "path-analysis", GeneratedAtUTC: utcTimestamp(data["generated_at_utc"]), Sources: []string{"RIPE Atlas"}, SampleCount: intPointer(len(items)), Warnings: []string{"Path changes are fingerprints from adjacent traces and may reflect load balancing or missing responses."}})
}

func (s *Server) pathReport(w http.ResponseWriter, r *http.Request) {
	value, err := readJSONFile(filepath.Join(s.dataDir, "analysis", "path-analysis.json"))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No traceroute path-analysis report is available.")
		return
	}
	data := object(value)
	summary := object(data["summary"])
	count := number(summary["traces_read"])
	writeJSON(w, r, http.StatusOK, envelope{Data: value, SnapshotID: "path-analysis", GeneratedAtUTC: utcTimestamp(data["generated_at_utc"]), Sources: []string{"RIPE Atlas"}, SampleCount: &count})
}

func (s *Server) routeEvents(w http.ResponseWriter, r *http.Request) {
	path, items, err := s.latestJSONLines("normalized", regexp.MustCompile(`^geocables-route-events-.+\.jsonl$`))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "snapshot_unavailable", "No normalized GeoCables route-event snapshot is available.")
		return
	}
	page, status, apiErr := paginate(r, items, "detected_at_utc")
	if apiErr != nil {
		writeAPIError(w, r, status, apiErr.Code, apiErr.Message)
		return
	}
	writeJSON(w, r, http.StatusOK, envelope{Data: page, SnapshotID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), Sources: []string{"GeoCables"}, SampleCount: intPointer(len(items)), Warnings: []string{"Route events are upstream source reports and are not independently verified findings."}})
}

func (s *Server) exitNetworks(w http.ResponseWriter, r *http.Request) {
	value, err := readJSONFile(filepath.Join(s.dataDir, "analysis", "exit-networks.json"))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No exit-network analysis report is available.")
		return
	}
	report := object(value)
	if _, ok := report["probe_days"].([]any); !ok {
		writeError(w, r, http.StatusServiceUnavailable, "invalid_report", "The exit-network report is invalid.")
		return
	}
	writeJSON(w, r, http.StatusOK, envelope{Data: report, SnapshotID: stringValue(report["normalized_sha256"]), Sources: []string{"GeoCables"}, Warnings: []string{"Shares describe observed traces at measurement points, not country-wide market shares."}})
}

func (s *Server) sources(w http.ResponseWriter, r *http.Request) {
	analysis, _, analysisErr := s.latestReport(datePattern)
	coverage, _, coverageErr := s.latestReport(regexp.MustCompile(`^duckdb-coverage-\d{8}\.json$`))
	comparison, comparisonErr := os.Stat(filepath.Join(s.dataDir, "analysis", "cross-source-comparison.json"))
	analysisName, coverageName := "", ""
	if analysisErr == nil {
		analysisName = filepath.Base(analysis)
	}
	if coverageErr == nil {
		coverageName = filepath.Base(coverage)
	}
	data := []map[string]any{
		{"id": "geocables", "name": "GeoCables", "available": analysisErr == nil && coverageErr == nil, "analysis_report": analysisName, "coverage_report": coverageName},
		{"id": "ripe-atlas", "name": "RIPE Atlas", "available": comparisonErr == nil && comparison != nil, "role": "bounded public ping/traceroute snapshots and country/day comparison"},
	}
	writeJSON(w, r, http.StatusOK, envelope{Data: data, GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339), Sources: []string{"GeoCables", "RIPE Atlas"}})
}

func (s *Server) dataQuality(w http.ResponseWriter, r *http.Request) {
	_, value, err := s.latestReport(regexp.MustCompile(`^duckdb-coverage-\d{8}\.json$`))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No data-quality report is available.")
		return
	}
	data := object(value)
	writeJSON(w, r, http.StatusOK, envelope{Data: map[string]any{"summary": data["summary"], "daily_coverage": data["daily_coverage"], "quantile_scope": data["quantile_scope"]}, GeneratedAtUTC: utcTimestamp(data["generated_at_utc"]), Sources: []string{"GeoCables"}, Warnings: []string{"Distribution quantiles summarize published daily medians and are not packet-level distributions."}})
}

func (s *Server) pipelineStatus(w http.ResponseWriter, r *http.Request) {
	_, _, analysisErr := s.latestReport(datePattern)
	_, _, coverageErr := s.latestReport(regexp.MustCompile(`^duckdb-coverage-\d{8}\.json$`))
	data := []map[string]any{
		{"stage": "latency_analysis", "status": statusName(analysisErr), "available": analysisErr == nil},
		{"stage": "coverage_report", "status": statusName(coverageErr), "available": coverageErr == nil},
	}
	for _, check := range []struct{ stage, path string }{
		{"source_comparison", filepath.Join(s.dataDir, "analysis", "cross-source-comparison.json")},
		{"path_analysis", filepath.Join(s.dataDir, "analysis", "path-analysis.json")},
	} {
		_, err := os.Stat(check.path)
		data = append(data, map[string]any{"stage": check.stage, "status": statusName(err), "available": err == nil})
	}
	writeJSON(w, r, http.StatusOK, envelope{Data: data, GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339)})
}

func (s *Server) methodology(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{
		"latency":           "GeoCables values are published daily aggregates. The Rust engine compares each daily observation against prior observations for the same source path.",
		"anomalies":         "Robust median/MAD thresholds and retrospective CUSUM changes create candidate evidence; results are not causal findings.",
		"incidents":         "Persistent candidates group consecutive anomalous days; recovery requires later adequately sampled observations within the configured baseline tolerance.",
		"source_comparison": "GeoCables and RIPE Atlas are compared as same-country, same-day target cohorts. Probes, destination endpoints, and paths are not paired.",
		"geography":         "Map shading uses source country metadata and does not show probe coordinates or inferred physical routes.",
	}
	writeJSON(w, r, http.StatusOK, envelope{Data: data, GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339), Sources: []string{"GeoCables", "RIPE Atlas"}})
}

func (s *Server) researchEvaluation(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(s.dataDir, "analysis", "detector-evaluation.json")
	value, err := readJSONFile(path)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "report_unavailable", "No detector evaluation report is available.")
		return
	}
	data := object(value)
	series := int(number(object(data["evaluation_design"])["eligible_path_series"]))
	writeJSON(w, r, http.StatusOK, envelope{
		Data: value, SnapshotID: "detector-evaluation", GeneratedAtUTC: utcTimestamp(data["generated_at_utc"]),
		Sources: []string{"GeoCables"}, SampleCount: &series,
		Warnings: []string{"Results describe deterministic synthetic injections only; real held-out observations have unknown labels and are not validation ground truth."},
	})
}

func statusName(err error) string {
	if err != nil {
		return "unavailable"
	}
	return "available"
}

func (s *Server) latestReport(pattern *regexp.Regexp) (string, any, error) {
	directory := filepath.Join(s.dataDir, "analysis")
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", nil, err
	}
	files := make([]string, 0)
	for _, entry := range entries {
		if !entry.IsDir() && pattern.MatchString(entry.Name()) {
			files = append(files, entry.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	if len(files) == 0 {
		return "", nil, os.ErrNotExist
	}
	path := filepath.Join(directory, files[0])
	value, err := readJSONFile(path)
	return path, value, err
}

func (s *Server) latestJSONLines(directory string, pattern *regexp.Regexp) (string, []any, error) {
	root := filepath.Join(s.dataDir, directory)
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", nil, err
	}
	files := make([]string, 0)
	for _, entry := range entries {
		if !entry.IsDir() && pattern.MatchString(entry.Name()) {
			files = append(files, entry.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	if len(files) == 0 {
		return "", nil, os.ErrNotExist
	}
	path := filepath.Join(root, files[0])
	info, err := os.Stat(path)
	if err != nil {
		return "", nil, err
	}
	if info.Size() > maxArtifactBytes {
		return "", nil, fmt.Errorf("artifact exceeds %d byte response limit", maxArtifactBytes)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 2_000_000)
	items := make([]any, 0)
	for scanner.Scan() {
		if len(strings.TrimSpace(scanner.Text())) == 0 {
			continue
		}
		var item any
		if err := json.Unmarshal(scanner.Bytes(), &item); err != nil {
			return "", nil, err
		}
		items = append(items, item)
	}
	if err := scanner.Err(); err != nil {
		return "", nil, err
	}
	return path, items, nil
}

func readJSONFile(path string) (any, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > maxArtifactBytes {
		return nil, fmt.Errorf("artifact exceeds %d byte response limit", maxArtifactBytes)
	}
	var value any
	if err := json.NewDecoder(io.LimitReader(file, maxArtifactBytes+1)).Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}

func paginate(r *http.Request, source []any, dateField string) (map[string]any, int, *apiError) {
	query := r.URL.Query()
	limit := 50
	if raw := query.Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			return nil, http.StatusBadRequest, &apiError{Code: "invalid_limit", Message: "limit must be an integer from 1 to 100"}
		}
		limit = value
	}
	sortOrder := query.Get("sort")
	if sortOrder == "" {
		sortOrder = "date_desc"
	}
	if sortOrder != "date_asc" && sortOrder != "date_desc" {
		return nil, http.StatusBadRequest, &apiError{Code: "invalid_sort", Message: "sort must be date_asc or date_desc"}
	}
	queryFilters := map[string]string{}
	for _, key := range []string{"probe_id", "target_country", "target", "classification", "state"} {
		if value := query.Get(key); value != "" {
			if len(value) > 512 || key == "target_country" && !isCountryCode(value) {
				return nil, 400, &apiError{"invalid_filter", "Invalid source filter."}
			}
			queryFilters[key] = value
		}
	}
	if len(queryFilters) > 0 {
		filtered := make([]any, 0, len(source))
		for _, item := range source {
			row := object(item)
			matches := true
			for key, value := range queryFilters {
				actual := stringValue(row[key])
				if key == "probe_id" && actual == "" {
					if n, ok := row[key].(float64); ok {
						actual = strconv.FormatFloat(n, 'f', -1, 64)
					}
					if actual == "" {
						parts := strings.Split(stringValue(row["path_id"]), "|")
						if len(parts) > 2 && parts[0] == "ripe-atlas" {
							actual = parts[2]
						}
					}
				}
				if actual != value {
					matches = false
					break
				}
			}
			if matches {
				filtered = append(filtered, item)
			}
		}
		source = filtered
	}
	var latest time.Time
	for _, item := range source {
		if date, ok := observationDate(stringValue(object(item)[dateField])); ok && date.After(latest) {
			latest = date
		}
	}
	start, stop, rangeErr := boundedRange(query, latest)
	if rangeErr != nil {
		return nil, http.StatusBadRequest, rangeErr
	}
	items := make([]any, 0, len(source))
	for _, item := range source {
		date, valid := observationDate(stringValue(object(item)[dateField]))
		if !valid || (!start.IsZero() && date.Before(start)) || (!stop.IsZero() && date.After(stop)) {
			continue
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, _ := observationInstant(stringValue(object(items[i])[dateField]))
		right, _ := observationInstant(stringValue(object(items[j])[dateField]))
		if sortOrder == "date_asc" {
			return left.Before(right)
		}
		return left.After(right)
	})
	page, cursor, err := cursorPage(items, limit, query.Get("cursor"), cursorScope(r))
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	return map[string]any{"items": page, "pagination": map[string]any{"limit": limit, "total": len(items), "next_cursor": cursor},
		"filters": map[string]any{"date_from": dateString(start), "date_to": dateString(stop), "sort": sortOrder}}, http.StatusOK, nil
}

func parseDate(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	return time.Parse("2006-01-02", value)
}

func observationDate(value string) (time.Time, bool) {
	instant, ok := observationInstant(value)
	if !ok {
		return time.Time{}, false
	}
	utc := instant.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC), true
}

func observationInstant(value string) (time.Time, bool) {
	if date, err := time.Parse("2006-01-02", value); err == nil {
		return date, true
	}
	if instant, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return instant.UTC(), true
	}
	return time.Time{}, false
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeAPIError(w, r, status, code, message)
}

func writeAPIError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, r, status, errorResponse{Error: apiError{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		body = []byte(`{"error":{"code":"serialization_error","message":"The response could not be encoded."}}`)
		status = http.StatusInternalServerError
	}
	name := contracts.ResponseContract(r.URL.EscapedPath(), status)
	if name == "" || contracts.Validate(name, body) != nil {
		slog.Error("API response failed contract validation", "contract", name)
		body = []byte(`{"error":{"code":"contract_violation","message":"The response could not be validated."}}`)
		status = http.StatusInternalServerError
	}
	digest := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(digest[:]) + `"`
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if status >= 400 || r.URL.Path == "/api/v1/pipeline/status" {
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=30, stale-while-revalidate=60")
	}
	etag = "W/" + etag
	w.Header().Set("ETag", etag)
	w.Header().Add("Vary", "Accept-Encoding")
	if status == http.StatusOK && r.URL.Path != "/api/v1/pipeline/status" && matchesETag(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if len(body) >= 512 && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		var compressed bytes.Buffer
		writer := gzip.NewWriter(&compressed)
		if _, err := writer.Write(body); err == nil && writer.Close() == nil {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Length", strconv.Itoa(compressed.Len()))
			w.WriteHeader(status)
			_, _ = w.Write(compressed.Bytes())
			return
		}
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func matchesETag(header, etag string) bool {
	for _, tag := range strings.Split(header, ",") {
		tag = strings.TrimSpace(tag)
		if tag == "*" || strings.TrimPrefix(tag, "W/") == strings.TrimPrefix(etag, "W/") {
			return true
		}
	}
	return false
}

func acceptsGzip(value string) bool {
	wildcard := false
	for _, coding := range strings.Split(value, ",") {
		parts := strings.Split(strings.TrimSpace(coding), ";")
		name := strings.ToLower(strings.TrimSpace(parts[0]))
		if name != "gzip" && name != "*" {
			continue
		}
		quality := 1.0
		for _, parameter := range parts[1:] {
			key, parameterValue, ok := strings.Cut(strings.TrimSpace(parameter), "=")
			if ok && strings.EqualFold(strings.TrimSpace(key), "q") {
				parsed, err := strconv.ParseFloat(strings.TrimSpace(parameterValue), 64)
				if err != nil || !(parsed >= 0 && parsed <= 1) {
					quality = 0
				} else {
					quality = parsed
				}
			}
		}
		if name == "gzip" {
			return quality > 0
		}
		wildcard = quality > 0
	}
	return wildcard
}

func object(value any) map[string]any {
	if result, ok := value.(map[string]any); ok {
		return result
	}
	return map[string]any{}
}

// utcTimestamp preserves invalid values for contract validation to reject.
func utcTimestamp(value any) string {
	raw := stringValue(value)
	if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return parsed.UTC().Format(time.RFC3339Nano)
	}
	return raw
}

func stringValue(value any) string {
	result, _ := value.(string)
	return result
}

func number(value any) int {
	if result, ok := value.(float64); ok {
		return int(result)
	}
	return 0
}

func intPointer(value int) *int { return &value }
