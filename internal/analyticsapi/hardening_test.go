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
	"time"
)

func request(handler http.Handler, path, authorization string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestUnsupportedMethodsReturnContractError(t *testing.T) {
	w := httptest.NewRecorder()
	New(t.TempDir()).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/overview", nil))
	var body struct {
		Error apiError `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusMethodNotAllowed || body.Error.Code != "method_not_allowed" || w.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("unexpected method response: %d %s", w.Code, w.Body.String())
	}
}

func TestReportTimestampIsNormalizedToUTC(t *testing.T) {
	if got := utcTimestamp("2026-12-05T06:54:33.771248+00:00"); got != "2026-12-05T06:54:33.771248Z" {
		t.Fatalf("unexpected UTC timestamp %q", got)
	}
	if got := utcTimestamp("invalid"); got != "invalid" {
		t.Fatalf("invalid timestamp should remain available for validation, got %q", got)
	}
}

func TestOperationalAccessFailsClosedAndIsNeverCached(t *testing.T) {
	path := "/api/v1/pipeline/status"
	if w := request(New(t.TempDir()), path, "Bearer secret"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured access: %d", w.Code)
	}
	h := NewWithOptions(t.TempDir(), Options{OperationalToken: "secret"})
	for _, auth := range []string{"", "Basic secret", "Bearer wrong"} {
		w := request(h, path, auth)
		if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") != "Bearer" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unauthorized access: %d %v", w.Code, w.Header())
		}
	}
	w := request(h, path, "Bearer secret")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("authorized: %d %v", w.Code, w.Header())
	}
}

func TestInvalidReportIsNotServed(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "20260101.json", `{"summary":{"observations_read":"invalid"}}`)
	w := request(New(root), "/api/v1/overview", "")
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "contract_violation") ||
		w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("invalid report escaped validation: %d %s", w.Code, w.Body.String())
	}
}

func TestRateLimitRefillAndHealthExemption(t *testing.T) {
	l := newRequestLimiter(Options{RequestsPerMinute: 60, Burst: 2})
	now := time.Unix(1000, 0)
	l.now = func() time.Time { return now }
	if !l.allow("192.0.2.1:1") || !l.allow("192.0.2.1:2") || l.allow("192.0.2.1:3") || !l.allow("192.0.2.2:1") {
		t.Fatal("expected separate bounded budgets per address")
	}
	now = now.Add(time.Second)
	if !l.allow("192.0.2.1:4") || l.allow("192.0.2.1:5") {
		t.Fatal("expected one replenished token")
	}
	h := NewWithOptions(t.TempDir(), Options{RequestsPerMinute: 1, Burst: 1})
	if request(h, "/api/v1/methodology", "").Code != 200 {
		t.Fatal("first request rejected")
	}
	w := request(h, "/api/v1/methodology", "")
	if w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("rate response: %d %v", w.Code, w.Header())
	}
	if request(h, "/health", "").Code != 200 {
		t.Fatal("health should remain available")
	}
}

func TestCursorBindsQueryAndSnapshot(t *testing.T) {
	root := t.TempDir()
	fixture := `{"anomalies":[{"observation_date_utc":"2026-01-01","id":"a","path_id":"p|target|US","probe_id":"p","target":"target","target_country":"US","current_median_rtt_ms":100,"baseline_median_rtt_ms":40,"baseline_mad_ms":0,"robust_z_score":null,"relative_increase":2.5,"historical_points":5,"current_samples":10,"prior_samples":50,"p90_rtt_ms":null,"average_hops":null,"target_recheck":false,"consecutive_anomalous_observations":1,"classification":"transient"},{"observation_date_utc":"2026-01-02","id":"b","path_id":"p|target|US","probe_id":"p","target":"target","target_country":"US","current_median_rtt_ms":100,"baseline_median_rtt_ms":40,"baseline_mad_ms":0,"robust_z_score":null,"relative_increase":2.5,"historical_points":5,"current_samples":10,"prior_samples":50,"p90_rtt_ms":null,"average_hops":null,"target_recheck":false,"consecutive_anomalous_observations":1,"classification":"transient"},{"observation_date_utc":"2026-01-03","id":"c","path_id":"p|target|US","probe_id":"p","target":"target","target_country":"US","current_median_rtt_ms":100,"baseline_median_rtt_ms":40,"baseline_mad_ms":0,"robust_z_score":null,"relative_increase":2.5,"historical_points":5,"current_samples":10,"prior_samples":50,"p90_rtt_ms":null,"average_hops":null,"target_recheck":false,"consecutive_anomalous_observations":1,"classification":"transient"}]}`
	writeFixture(t, root, "20260103.json", fixture)
	h := New(root)
	path := "/api/v1/anomalies?limit=1"
	var page struct {
		Data struct {
			Items      []map[string]any `json:"items"`
			Pagination struct {
				Next string `json:"next_cursor"`
			} `json:"pagination"`
		} `json:"data"`
	}
	w := request(h, path, "")
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Data.Items) != 1 || page.Data.Items[0]["id"] != "c" || page.Data.Pagination.Next == "" {
		t.Fatalf("first page: %+v", page)
	}
	cursor := url.QueryEscape(page.Data.Pagination.Next)
	w = request(h, path+"&cursor="+cursor, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"b"`) {
		t.Fatalf("second page: %d %s", w.Code, w.Body.String())
	}
	if w = request(h, path+"&sort=date_asc&cursor="+cursor, ""); w.Code != 400 {
		t.Fatal("cursor accepted with changed query")
	}
	writeFixture(t, root, "20260103.json", strings.Replace(fixture, `"c"`, `"changed"`, 1))
	if w = request(h, path+"&cursor="+cursor, ""); w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_cursor") {
		t.Fatal("cursor accepted after snapshot changed")
	}
}

func TestDateBoundsAndNegotiation(t *testing.T) {
	latest := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	start, stop, err := boundedRange(url.Values{}, latest)
	if err != nil || !stop.Equal(latest) || !start.Equal(latest.AddDate(0, 0, -365)) {
		t.Fatal("incorrect default bounds")
	}
	start, stop, err = boundedRange(url.Values{"date_from": {"2026-01-01"}}, time.Time{})
	if err != nil || stop.Sub(start) != 365*24*time.Hour {
		t.Fatal("incorrect one-sided bounds")
	}
	for _, q := range []url.Values{{"date_from": {"2025-01-01"}, "date_to": {"2026-12-01"}}, {"date_from": {"invalid"}}, {"date_from": {"2026-02-01"}, "date_to": {"2026-01-01"}}} {
		if _, _, err := boundedRange(q, latest); err == nil {
			t.Fatalf("accepted invalid range %v", q)
		}
	}
	for header, want := range map[string]bool{"gzip": true, "gzip;q=0.0": false, "*;q=1,gzip;q=0": false, "br,*;q=0.5": true, "gzip;q=bogus": false} {
		if acceptsGzip(header) != want {
			t.Fatalf("unexpected negotiation for %q", header)
		}
	}
	if !matchesETag(`"other", "abc"`, `W/"abc"`) || matchesETag(`"other"`, `W/"abc"`) {
		t.Fatal("incorrect ETag matching")
	}
}

func TestListOrdersInstantsWithinUTCDay(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/anomalies?sort=date_asc", nil)
	items := []any{
		map[string]any{"date": "2026-01-02T01:00:00+02:00", "id": "early"},
		map[string]any{"date": "2026-01-01T23:30:00Z", "id": "late"},
	}
	page, status, err := paginate(r, items, "date")
	if err != nil || status != 200 || object(page["items"].([]any)[0])["id"] != "early" {
		t.Fatalf("incorrect UTC ordering: %v %v", page, err)
	}
	for _, value := range []string{"NaN", "+Inf", "-1"} {
		if floatPointer(value) != nil {
			t.Fatalf("accepted invalid measurement %q", value)
		}
	}
}

func TestLatencyCursorReturnsEarlierChartPages(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "normalized")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	csv := "observation_date_utc,probe_id,probe_country,target,target_country,samples,median_rtt_ms\n" +
		"2026-01-01,p,DE,t,US,5,10\n2026-01-02,p,DE,t,US,5,20\n2026-01-03,p,DE,t,US,5,30\n"
	if err := os.WriteFile(filepath.Join(dir, "geocables-latency-daily-test.csv"), []byte(csv), 0600); err != nil {
		t.Fatal(err)
	}
	h := New(root)
	var page struct {
		Data struct {
			Points []struct {
				Date string `json:"date_utc"`
			} `json:"points"`
			Pagination struct {
				Next string `json:"next_cursor"`
			} `json:"pagination"`
		} `json:"data"`
	}
	w := request(h, "/api/v1/latency?probe_id=p&limit=2", "")
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || len(page.Data.Points) != 2 || page.Data.Points[0].Date != "2026-01-02" || page.Data.Pagination.Next == "" {
		t.Fatalf("first chart page: %s", w.Body.String())
	}
	w = request(h, "/api/v1/latency?probe_id=p&limit=2&cursor="+url.QueryEscape(page.Data.Pagination.Next), "")
	page.Data.Pagination.Next = ""
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || len(page.Data.Points) != 1 || page.Data.Points[0].Date != "2026-01-01" || page.Data.Pagination.Next != "" {
		t.Fatalf("last chart page: %s", w.Body.String())
	}
}
