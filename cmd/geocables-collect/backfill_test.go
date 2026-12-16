package main

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type backfillRoundTripper func(*http.Request) (*http.Response, error)

func (transport backfillRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func backfillResponse(request *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: request}
}

func TestFilterBackfillCSVUsesInclusiveDateBounds(t *testing.T) {
	input := filepath.Join(t.TempDir(), "daily.csv")
	content := "observation_date,probe_city,target_city,target_country,samples,rtt_median_ms,rtt_p90_ms,rtt_min_ms,hops_avg,probe_country,probe_id,target_recheck\n" +
		"2026-06-01,p1,target,US,1,10,12,8,4,DE,p1,no\n" +
		"2026-06-02,p1,target,US,1,10,12,8,4,DE,p1,no\n" +
		"2026-06-03,p1,target,US,1,10,12,8,4,DE,p1,no\n" +
		"2026-06-04,p1,target,US,1,10,12,8,4,DE,p1,no\n"
	if err := os.WriteFile(input, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	start, _ := time.Parse("2006-01-02", "2026-06-02")
	stop, _ := time.Parse("2006-01-02", "2026-06-03")
	filtered, from, to, selected, err := filterBackfillCSV(input, "daily", start, stop)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(filtered)
	if selected != 2 || from != "2026-06-02" || to != "2026-06-03" {
		t.Fatalf("unexpected selected range %d %s %s", selected, from, to)
	}
	file, err := os.Open(filtered)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][0] != "2026-06-02" || rows[2][0] != "2026-06-03" {
		t.Fatalf("unexpected filtered rows: %v", rows)
	}
}

func TestFilterBackfillEventsUsesUTCEventDates(t *testing.T) {
	input := filepath.Join(t.TempDir(), "events.csv")
	content := "detected_at_utc,event_type,severity,source_city,target_city,cable_id,cable_name,rtt_current_ms,rtt_baseline_ms,ratio,description,cable_page,probe_country,probe_id\n" +
		"\"2026-06-01 23:59:59\",spike,warning,p1,target,,,,,,,,DE,p1\n" +
		"\"2026-06-02 00:00:00\",spike,warning,p1,target,,,,,,,,DE,p1\n"
	if err := os.WriteFile(input, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	day, _ := time.Parse("2006-01-02", "2026-06-02")
	filtered, from, to, selected, err := filterBackfillCSV(input, "events", day, day)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(filtered)
	if selected != 1 || from != "2026-06-02" || to != "2026-06-02" {
		t.Fatalf("unexpected selected range %d %s %s", selected, from, to)
	}
}

func TestBackfillCoverageAndMirrorHostAllowlist(t *testing.T) {
	from, to, err := parseBackfillCoverage("2026-06-02/2026-11-21")
	if err != nil || from.Format("2006-01-02") != "2026-06-02" || to.Format("2006-01-02") != "2026-11-21" {
		t.Fatalf("unexpected coverage parse: %s %s %v", from, to, err)
	}
	for _, address := range []string{
		"https://zenodo.org/api/records/1",
		"https://huggingface.co/datasets/example",
		"https://us.aws.cdn.hf.co/file",
	} {
		parsed, _ := url.Parse(address)
		if !allowedBackfillURL(parsed) {
			t.Errorf("expected mirror URL to be allowed: %s", address)
		}
	}
	for _, address := range []string{
		"http://zenodo.org/file",
		"https://zenodo.org.attacker.example/file",
		"https://user@huggingface.co/file",
		"https://example.com/file",
	} {
		parsed, _ := url.Parse(address)
		if allowedBackfillURL(parsed) {
			t.Errorf("expected URL to be rejected: %s", address)
		}
	}
}

func TestCollectZenodoBackfillVerifiesAndRecordsSelectedRange(t *testing.T) {
	const sourceCSV = "observation_date,probe_city,target_city,target_country,samples,rtt_median_ms,rtt_p90_ms,rtt_min_ms,hops_avg,probe_country,probe_id,target_recheck\n" +
		"2026-06-01,p1,target,US,1,10,12,8,4,DE,p1,no\n" +
		"2026-06-02,p1,target,US,1,10,12,8,4,DE,p1,no\n" +
		"2026-06-03,p1,target,US,1,10,12,8,4,DE,p1,no\n"
	digest := sha256.Sum256([]byte(sourceCSV))
	checksum := hex.EncodeToString(digest[:])
	manifestJSON := fmt.Sprintf(`{"version":"2026-11","license":"CC BY 4.0","landing_page":"https://geocables.com/dataset","latency_coverage":"2026-06-02/2026-11-21","files":[{"file":"geocables-latency-daily.csv","bytes":%d,"sha256":"%s"}]}`, len(sourceCSV), checksum)
	transport := backfillRoundTripper(func(request *http.Request) (*http.Response, error) {
		switch request.URL.String() {
		case "https://zenodo.org/api/records/22944461":
			return backfillResponse(request, http.StatusOK, fmt.Sprintf(`{"id":24445643,"files":[{"key":"geocables-latency-daily.csv","size":%d}]}`, len(sourceCSV))), nil
		case "https://zenodo.org/records/24445643/files/manifest.json?download=1":
			return backfillResponse(request, http.StatusOK, manifestJSON), nil
		case "https://zenodo.org/records/24445643/files/geocables-latency-daily.csv?download=1":
			return backfillResponse(request, http.StatusOK, sourceCSV), nil
		default:
			return nil, fmt.Errorf("unexpected request %s", request.URL)
		}
	})
	output := t.TempDir()
	client := &http.Client{Transport: transport}
	err := collectBackfillWithClient("zenodo", "daily", "2026-06-02", "2026-06-03", output, 1_000_000, client)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(output, "normalized"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected normalized data and manifest, entries=%v err=%v", entries, err)
	}
	var sourceManifest manifest
	var manifestBytes []byte
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".manifest.json") {
			manifestBytes, err = os.ReadFile(filepath.Join(output, "normalized", entry.Name()))
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if manifestBytes == nil {
		t.Fatal("backfill manifest was not written")
	}
	if err := json.Unmarshal(manifestBytes, &sourceManifest); err != nil {
		t.Fatal(err)
	}
	if sourceManifest.Source != "GeoCables" || sourceManifest.SourceMirror != "zenodo" || sourceManifest.SourceVersion != "2026-11" || sourceManifest.SHA256 != checksum || sourceManifest.RequestedFromUTC != "2026-06-02" || sourceManifest.RequestedToUTC != "2026-06-03" || sourceManifest.ObservedFromUTC != "2026-06-02" || sourceManifest.ObservedToUTC != "2026-06-03" || sourceManifest.RowsWritten != 2 {
		t.Fatalf("unexpected backfill manifest: %+v", sourceManifest)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".csv" {
			payload, err := os.ReadFile(filepath.Join(output, "normalized", entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(payload), "2026-06-01") || !strings.Contains(string(payload), "2026-06-02") || !strings.Contains(string(payload), "2026-06-03") {
				t.Fatalf("normalized CSV did not honor date bounds: %s", payload)
			}
		}
	}
}

func TestDiscoverHuggingFacePinsManifestAndSelectedDataset(t *testing.T) {
	revision := strings.Repeat("a", 40)
	checksum := strings.Repeat("b", 64)
	transport := backfillRoundTripper(func(request *http.Request) (*http.Response, error) {
		switch request.URL.String() {
		case "https://huggingface.co/api/datasets/" + hfRepository:
			return backfillResponse(request, http.StatusOK, fmt.Sprintf(`{"sha":%q}`, revision)), nil
		case "https://huggingface.co/datasets/" + hfRepository + "/resolve/" + revision + "/manifest.json":
			return backfillResponse(request, http.StatusOK, fmt.Sprintf(`{"license":"CC BY 4.0","attribution":"GeoCables","distributions":[{"name":"exit_networks_daily","temporal_coverage":"2026-11-08/2026-12-15","csv_bytes":1234,"csv_sha256":%q}]}`, checksum)), nil
		default:
			return nil, fmt.Errorf("unexpected request %s", request.URL)
		}
	})
	file, err := discoverHuggingFace(&http.Client{Transport: transport}, "exit-networks")
	if err != nil {
		t.Fatal(err)
	}
	if file.version != revision || file.sha256 != checksum || file.size != 1234 || file.coverage != "2026-11-08/2026-12-15" || !strings.Contains(file.address, "/resolve/"+revision+"/") || !strings.HasSuffix(file.address, "geocables-exit-networks-daily.csv") {
		t.Fatalf("unexpected pinned mirror file: %+v", file)
	}
}
