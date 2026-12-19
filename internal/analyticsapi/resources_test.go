package analyticsapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func resourceFixtures(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "20261205.json", `{"anomalies":[{"observation_date_utc":"2026-12-01","path_id":"p|target|US","probe_id":"GE-01","target":"target","target_country":"US","classification":"transient"}],"incidents":[{"incident_id":"inc-1","candidate_start_utc":"2026-12-01","target_country":"US","source_country":"GE","paths":[{"candidate_start_utc":"2026-12-01"}],"state_history":[{"date_utc":"2026-12-01","state":"detected"}],"recovery_status":"unknown"}]}`)
	writeFixture(t, root, "path-analysis.json", `{"source_file":"ripe-traceroute-msm-test.jsonl","trace_evidence":[{"path_id":"ripe-atlas|1|42|4|ICMP|1.1.1.1|target","timestamp_utc":"2026-12-01T00:00:00Z"}],"path_changes":[{"path_id":"ripe-atlas|1|42|4|ICMP|1.1.1.1|target","probe_id":42,"after_timestamp_utc":"2026-12-02T00:00:00Z"}]}`)
	writeFixture(t, root, "duckdb-coverage-20261205.json", `{"probe_country_coverage":[{"country_code":"GE","measurement_points":1,"observations":5}]}`)
	writeFixture(t, root, "cross-source-comparison.json", `{"comparisons":[{"date_utc":"2026-12-01","probe_country":"GE"}],"day_over_day_direction_checks":[{"to_date_utc":"2026-12-02","probe_country":"GE","same_direction":true}]}`)
	writeFixture(t, root, "exit-networks.json", `{"probe_days":[{"date":"2026-12-01","probe_id":"GE-01","country":"GE","composition":{"networks":[{"asn":123,"traces":2}]}}]}`)
	dir := filepath.Join(root, "normalized")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geocables-latency-daily-test.csv":  "observation_date_utc,probe_id,probe_country,target,target_country,samples,median_rtt_ms\n2026-12-01,GE-01,GE,target,US,5,20\n2026-12-02,GE-01,GE,target,US,5,40\n",
		"ripe-traceroute-msm-test.jsonl":    `{"measurement_id":1,"probe_id":42,"address_family":4,"protocol":"ICMP","destination_ip":"1.1.1.1","target":"target","timestamp_utc":"2026-12-01T00:00:00Z","hops":[]}` + "\n",
		"ripe-ping-msm-test.jsonl":          `{"probe_id":42,"target":"target","timestamp_utc":"2026-12-01T00:00:00Z","rtt_ms":[10,20,30]}` + "\n",
		"geocables-route-events-test.jsonl": `{"detected_at_utc":"2026-12-01","event_type":"spike"}` + "\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
func TestResourceRoutes(t *testing.T) {
	root := resourceFixtures(t)
	h := New(root)
	path := url.PathEscape("ripe-atlas|1|42|4|ICMP|1.1.1.1|target")
	key := anomalyKey(map[string]any{"observation_date_utc": "2026-12-01", "path_id": "p|target|US", "probe_id": "GE-01", "target": "target", "target_country": "US"})
	cases := []string{"map/paths", "map/anomalies", "latency/matrix", "latency/distribution", "paths/" + path,
		"paths/" + path + "/history", "paths/" + path + "/traceroutes", "paths/" + path + "/changes", "paths/" + path + "/topology",
		"paths/compare?left=" + path + "&right=" + path, "anomalies/" + key, "incidents/inc-1", "incidents/inc-1/evidence",
		"incidents/inc-1/recovery", "incidents/inc-1/history", "regions", "regions/GE", "regions/GE/coverage",
		"regions/GE/latency", "regions/GE/anomalies", "regions/GE/incidents", "asns/123", "compare/agreement", "compare/matches",
		"replay", "probes", "probes/GE-01", "probes/GE-01/latency", "probes/42/paths", "probes/ripe-atlas:42", "probes/ripe-atlas:42/latency", "probes/ripe-atlas:42/paths", "probes/GE-01/exit-networks",
		"exports?resource=anomalies"}
	for _, route := range cases {
		t.Run(route, func(t *testing.T) {
			w := request(h, "/api/v1/"+route, "")
			if w.Code != http.StatusOK {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			var body struct {
				Data struct {
					Resource string           `json:"resource"`
					Items    []map[string]any `json:"items"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Data.Resource == "" || body.Data.Items == nil {
				t.Fatalf("invalid resource: %s", w.Body.String())
			}
			if len(body.Data.Items) == 0 {
				t.Fatalf("unexpected empty resource: %s", w.Body.String())
			}
		})
	}
}
func TestResourceValidationPaginationAndExport(t *testing.T) {
	h := New(resourceFixtures(t))
	for _, route := range []string{"map/paths?limit=0", "map/anomalies?date_from=bad", "replay?unknown=x", "latency/matrix?metric=bogus",
		"regions/xx", "asns/0", "paths/compare?left=x", "exports?resource=bad", "exports?resource=anomalies&format=xml", "probes?limit=1&limit=2"} {
		w := request(h, "/api/v1/"+route, "")
		if w.Code != 400 {
			t.Errorf("%s: %d %s", route, w.Code, w.Body.String())
		}
	}
	for _, route := range []string{"anomalies/missing", "incidents/missing", "paths/missing", "probes/missing", "asns/999", "regions/ZZ", "incidents/inc-1/nope"} {
		w := request(h, "/api/v1/"+route, "")
		if w.Code != 404 {
			t.Errorf("%s: %d %s", route, w.Code, w.Body.String())
		}
	}
	w := request(h, "/api/v1/exports?resource=anomalies&format=csv", "")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") || !strings.Contains(w.Body.String(), "evidence_json") {
		t.Fatalf("CSV: %d %s", w.Code, w.Body.String())
	}
	w = request(h, "/api/v1/map/anomalies?probe_id=missing", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("filter: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	New(t.TempDir()).ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/map/paths", nil))
	if w.Code != 503 {
		t.Fatalf("missing artifact: %d %s", w.Code, w.Body.String())
	}
}
