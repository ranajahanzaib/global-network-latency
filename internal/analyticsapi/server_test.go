package analyticsapi

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, "analysis", name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAnomaliesPaginationFiltersAndStructuredErrors(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "20261205.json", `{"generated_at_utc":"2026-12-05T00:00:00Z","summary":{"observation_from_utc":"2026-12-01","observation_to_utc":"2026-12-03","observations_read":10},"anomalies":[{"observation_date_utc":"2026-12-01T00:00:00Z","probe_id":"GE-1","path_id":"p|target|US","target":"target","target_country":"US","current_median_rtt_ms":100,"baseline_median_rtt_ms":40,"baseline_mad_ms":0,"robust_z_score":null,"relative_increase":2.5,"historical_points":5,"current_samples":10,"prior_samples":50,"p90_rtt_ms":null,"average_hops":null,"target_recheck":false,"consecutive_anomalous_observations":1,"classification":"transient"},{"observation_date_utc":"2026-12-02T00:00:00Z","probe_id":"RU-1","path_id":"p|target|US","target":"target","target_country":"US","current_median_rtt_ms":100,"baseline_median_rtt_ms":40,"baseline_mad_ms":0,"robust_z_score":null,"relative_increase":2.5,"historical_points":5,"current_samples":10,"prior_samples":50,"p90_rtt_ms":null,"average_hops":null,"target_recheck":false,"consecutive_anomalous_observations":1,"classification":"transient"},{"observation_date_utc":"2026-12-03T00:00:00Z","probe_id":"KZ-1","path_id":"p|target|US","target":"target","target_country":"US","current_median_rtt_ms":100,"baseline_median_rtt_ms":40,"baseline_mad_ms":0,"robust_z_score":null,"relative_increase":2.5,"historical_points":5,"current_samples":10,"prior_samples":50,"p90_rtt_ms":null,"average_hops":null,"target_recheck":false,"consecutive_anomalous_observations":1,"classification":"transient"}],"incidents":[]}`)
	handler := New(root)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/anomalies?date_from=2026-12-02&date_to=2026-12-03&limit=1", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	var payload struct {
		Data struct {
			Items      []map[string]any `json:"items"`
			Pagination struct {
				Total      int     `json:"total"`
				NextCursor *string `json:"next_cursor"`
			} `json:"pagination"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.Pagination.Total != 2 || len(payload.Data.Items) != 1 || payload.Data.Pagination.NextCursor == nil {
		t.Fatalf("unexpected page: %+v", payload.Data)
	}

	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/api/v1/anomalies?limit=101", nil))
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), "invalid_limit") {
		t.Fatalf("expected structured invalid_limit error, got %d %s", bad.Code, bad.Body.String())
	}
}

func TestETagAndGzipForCurrentReport(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "20261205.json", `{"generated_at_utc":"2026-12-05T00:00:00Z","summary":{"observation_from_utc":"2026-12-01","observation_to_utc":"2026-12-03","observations_read":10},"anomalies":[],"incidents":[],"description":"`+strings.Repeat("long evidence description ", 100)+`"}`)
	handler := New(root)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/overview", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected a compressed 200 response, got %d headers=%v", response.Code, response.Header())
	}
	reader, err := gzip.NewReader(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	_ = reader.Close()
	if !strings.Contains(string(body), "2026-12-05T00:00:00Z") {
		t.Fatal("decompressed response is missing report data")
	}

	conditional := httptest.NewRequest(http.MethodGet, "/api/v1/overview", nil)
	conditional.Header.Set("If-None-Match", response.Header().Get("ETag"))
	notModified := httptest.NewRecorder()
	handler.ServeHTTP(notModified, conditional)
	if notModified.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for matching ETag, got %d", notModified.Code)
	}
}

func TestMissingReportsReturnStructuredUnavailableAndHealthWorks(t *testing.T) {
	handler := New(t.TempDir())
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/v1/overview", nil))
	if missing.Code != http.StatusServiceUnavailable || !strings.Contains(missing.Body.String(), "report_unavailable") {
		t.Fatalf("expected structured unavailable response, got %d %s", missing.Code, missing.Body.String())
	}
	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/health", nil))
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), `"status":"ok"`) {
		t.Fatalf("unexpected health response: %d %s", health.Code, health.Body.String())
	}
	notFound := httptest.NewRecorder()
	handler.ServeHTTP(notFound, httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil))
	if notFound.Code != http.StatusNotFound || !strings.Contains(notFound.Body.String(), "not_found") {
		t.Fatalf("expected structured not_found response, got %d %s", notFound.Code, notFound.Body.String())
	}
}

func TestSyntheticResearchEvaluationIsServedWithCaveat(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "detector-evaluation.json", `{"generated_at_utc":"2026-12-05T00:00:00Z","evaluation_design":{"eligible_path_series":12,"labels":"synthetic only"},"results":{}}`)
	response := httptest.NewRecorder()
	New(root).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/research/evaluation", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "synthetic injections only") || !strings.Contains(response.Body.String(), `"sample_count":12`) {
		t.Fatalf("expected labeled synthetic evaluation and warning, got %d %s", response.Code, response.Body.String())
	}
}

func TestLatencyQueryFiltersAndAggregatesDailyPaths(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "normalized")
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	content := "observation_date_utc,probe_id,probe_country,target,target_country,samples,median_rtt_ms,p90_rtt_ms,minimum_rtt_ms,average_hops,target_recheck\n" +
		"2026-12-01T00:00:00Z,GE-01,GE,Frankfurt,DE,10,20,30,10,5,false\n" +
		"2026-12-01T00:00:00Z,GE-01,GE,Berlin,DE,20,40,50,20,7,false\n" +
		"2026-12-02T00:00:00Z,GE-01,GE,Frankfurt,DE,10,30,40,15,6,false\n" +
		"2026-12-01T00:00:00Z,RU-01,RU,Frankfurt,DE,10,99,110,80,9,false\n"
	if err := os.WriteFile(filepath.Join(directory, "geocables-latency-daily-test.csv"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	handler := New(root)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/latency?probe_id=GE-01&target_country=DE&date_from=2026-12-01&date_to=2026-12-02&metric=p90", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	var payload struct {
		Data struct {
			Points []struct {
				Median  float64 `json:"median_rtt_ms"`
				P90     float64 `json:"p90_rtt_ms"`
				Paths   int     `json:"path_count"`
				Samples int     `json:"sample_count"`
			} `json:"points"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data.Points) != 2 || payload.Data.Points[0].Median != 30 || payload.Data.Points[0].P90 != 40 || payload.Data.Points[0].Paths != 2 || payload.Data.Points[0].Samples != 30 {
		t.Fatalf("unexpected aggregated daily points: %+v", payload.Data.Points)
	}
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/api/v1/latency?probe_id=GE-01&metric=unknown", nil))
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), "invalid_metric") {
		t.Fatalf("expected metric validation error, got %d %s", bad.Code, bad.Body.String())
	}
}

func TestExitNetworksReport(t *testing.T) {
	root := t.TempDir()
	handler := New(root)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/exit-networks", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing report: got %d", response.Code)
	}
	writeFixture(t, root, "exit-networks.json", `{"schema_version":1,"source_attribution":"GeoCables","source_file":"fixture","normalized_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","source_manifest":null,"share_basis":"observed trace counts","probe_days":[{"probe_id":"p1","date":"2026-12-01","composition":{"observed_traces":10}}],"country_days":[],"daily_changes":[],"country_daily_changes":[],"range_comparison":null}`)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"snapshot_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`) {
		t.Fatalf("report: %d %s", response.Code, response.Body.String())
	}
}
