package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ranajahanzaib/global-network-latency/internal/archive"
	"github.com/ranajahanzaib/global-network-latency/internal/incremental"
	"github.com/ranajahanzaib/global-network-latency/internal/ripe"
)

type manifest struct {
	Source         string    `json:"source"`
	Dataset        string    `json:"dataset"`
	SourceURL      string    `json:"source_url"`
	FetchedAtUTC   time.Time `json:"fetched_at_utc"`
	SHA256         string    `json:"sha256"`
	Bytes          int64     `json:"bytes"`
	RowsRead       uint64    `json:"rows_read"`
	RowsRejected   uint64    `json:"rows_rejected"`
	RowsWritten    uint64    `json:"rows_written"`
	WindowStartUTC time.Time `json:"window_start_utc"`
	WindowStopUTC  time.Time `json:"window_stop_utc"`
	MeasurementID  uint64    `json:"measurement_id"`
	ProbeCountries int       `json:"probe_countries_enriched"`
	ProbeIDs       []uint64  `json:"selected_probe_ids,omitempty"`
	ProbeMetadata  string    `json:"probe_metadata_source,omitempty"`
	TermsReference string    `json:"terms_reference"`
	Attribution    string    `json:"attribution"`
}

func main() {
	kind := flag.String("kind", "", "Measurement result type: ping or traceroute (required)")
	measurement := flag.Uint64("measurement-id", 0, "Existing public RIPE Atlas measurement ID (required)")
	startText := flag.String("start", "", "Window start (RFC3339 UTC or Unix seconds; required)")
	stopText := flag.String("stop", "", "Window stop (RFC3339 UTC or Unix seconds; required)")
	probes := flag.String("probe-ids", "", "Optional comma-separated probe IDs")
	outDir := flag.String("out", "data", "Directory for raw and normalized snapshots")
	maxBytes := flag.Int64("max-bytes", 25_000_000, "Maximum response size (hard archive ceiling: 5,000,000,000 bytes)")
	incDir := flag.String("incremental-dir", "", "Persist incremental runs and checkpoints in this directory")
	input := flag.String("input", "", "Process an existing raw snapshot in incremental mode")
	flag.Parse()
	if *input != "" {
		if *incDir == "" || (*kind != "ping" && *kind != "traceroute") || *measurement == 0 || *maxBytes < 1 || *maxBytes > archive.RawLimitBytes {
			fatal(fmt.Errorf("input requires incremental-dir, kind, measurement-id and a valid size limit"))
		}
		info, err := os.Stat(*input)
		if err != nil || !info.Mode().IsRegular() || info.Size() > *maxBytes {
			fatal(fmt.Errorf("invalid or oversized input"))
		}
		path, err := incremental.Process(*incDir, fmt.Sprintf("ripe/%s/%d", *kind, *measurement), *input)
		if err != nil {
			fatal(err)
		}
		fmt.Println(path)
		return
	}
	start, err := parseTime(*startText)
	if err != nil {
		fatal(err)
	}
	stop, err := parseTime(*stopText)
	if err != nil {
		fatal(err)
	}
	if err := collect(*kind, *measurement, start, stop, *probes, *outDir, *maxBytes, *incDir); err != nil {
		fatal(err)
	}
}

func fatal(err error) { fmt.Fprintln(os.Stderr, "collection failed:", err); os.Exit(1) }

func parseTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, errors.New("-start and -stop are required; select a finite historical window")
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		return time.Unix(seconds, 0).UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid timestamp %q: use RFC3339 or Unix seconds", value)
	}
	return t.UTC(), nil
}

func collect(kind string, measurement uint64, start, stop time.Time, probes, outDir string, maxBytes int64, incDir string) error {
	if kind != "ping" && kind != "traceroute" {
		return fmt.Errorf("-kind must be ping or traceroute")
	}
	if measurement == 0 {
		return fmt.Errorf("-measurement-id is required and must refer to an existing measurement")
	}
	if start.IsZero() || stop.IsZero() || !stop.After(start) {
		return fmt.Errorf("a valid finite -start/-stop window is required")
	}
	if stop.Sub(start) > 7*24*time.Hour {
		return fmt.Errorf("window exceeds the 7-day request limit; split it into smaller requests")
	}
	if maxBytes < 1 || maxBytes > archive.RawLimitBytes {
		return fmt.Errorf("-max-bytes must be between 1 and %d", archive.RawLimitBytes)
	}
	probeIDs, err := parseProbeIDs(probes)
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("https://atlas.ripe.net/api/v2/measurements/%d/results/", measurement)
	u, _ := url.Parse(endpoint)
	q := u.Query()
	q.Set("start", strconv.FormatInt(start.Unix(), 10))
	q.Set("stop", strconv.FormatInt(stop.Unix(), 10))
	q.Set("format", "txt")
	if len(probeIDs) > 0 {
		q.Set("probe_ids", strings.Join(probeIDs, ","))
	}
	u.RawQuery = q.Encode()
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	if err := archive.EnsureCapacity(filepath.Join(outDir, "raw"), maxBytes, archive.RawLimitBytes); err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != "atlas.ripe.net" {
			return fmt.Errorf("refusing redirect outside atlas.ripe.net")
		}
		if len(via) >= 3 {
			return fmt.Errorf("too many redirects")
		}
		return nil
	}}
	probeCountries := map[uint64]string{}
	if len(probeIDs) > 0 {
		probeCountries, err = fetchProbeCountries(client, probeIDs)
		if err != nil {
			return fmt.Errorf("fetching selected probe country metadata: %w", err)
		}
	}
	var resp *http.Response
	for attempt := 0; attempt < 3; attempt++ {
		req, _ := http.NewRequest(http.MethodGet, u.String(), nil)
		req.Header.Set("User-Agent", "global-network-latency/0.1 (public research collector)")
		req.Header.Set("Accept", "text/plain, application/json")
		resp, err = client.Do(req)
		if err != nil {
			if attempt == 2 {
				return err
			}
			time.Sleep(time.Duration(attempt+1) * time.Second)
			continue
		}
		if resp.StatusCode == http.StatusOK {
			break
		}
		retry := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		wait := retryDelay(resp.Header.Get("Retry-After"), attempt)
		status := resp.StatusCode
		resp.Body.Close()
		resp = nil
		if !retry || attempt == 2 {
			return fmt.Errorf("RIPE Atlas returned HTTP %d", status)
		}
		time.Sleep(wait)
	}
	if resp == nil {
		return fmt.Errorf("RIPE Atlas request failed")
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxBytes {
		return fmt.Errorf("source advertises %d bytes, limit is %d", resp.ContentLength, maxBytes)
	}
	if incDir != "" {
		path, err := incremental.ArchiveAndProcess(incDir, filepath.Join(outDir, "raw"), fmt.Sprintf("ripe/%s/%d", kind, measurement), resp.Body, maxBytes, probeCountries)
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	}
	rawDir, normDir := filepath.Join(outDir, "raw"), filepath.Join(outDir, "normalized")
	if err := os.MkdirAll(rawDir, 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(normDir, 0755); err != nil {
		return err
	}
	timestamp := time.Now().UTC().Format("20060102T150405Z")
	base := fmt.Sprintf("ripe-%s-msm-%d-%s", kind, measurement, timestamp)
	rawTmp, err := os.CreateTemp(rawDir, ".ripe-raw-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(rawTmp.Name())
	normTmp, err := os.CreateTemp(normDir, ".ripe-normalized-*.tmp")
	if err != nil {
		rawTmp.Close()
		return err
	}
	defer os.Remove(normTmp.Name())
	hasher := sha256.New()
	limited := &io.LimitedReader{R: resp.Body, N: maxBytes + 1}
	bytesRead, copyErr := io.Copy(io.MultiWriter(rawTmp, hasher), limited)
	if copyErr != nil {
		rawTmp.Close()
		normTmp.Close()
		return copyErr
	}
	if bytesRead > maxBytes {
		rawTmp.Close()
		normTmp.Close()
		return fmt.Errorf("response exceeded configured size limit (%d bytes)", maxBytes)
	}
	if err := rawTmp.Sync(); err != nil {
		rawTmp.Close()
		normTmp.Close()
		return err
	}
	if err := rawTmp.Close(); err != nil {
		normTmp.Close()
		return err
	}
	input, err := os.Open(rawTmp.Name())
	if err != nil {
		normTmp.Close()
		return err
	}
	encoder := json.NewEncoder(normTmp)
	var read, rejected uint64
	if kind == "ping" {
		read, rejected, err = ripe.ParsePing(input, func(v ripe.PingObservation) error {
			v.ProbeCountry = probeCountries[v.ProbeID]
			return encoder.Encode(v)
		})
	} else {
		read, rejected, err = ripe.ParseTraceroute(input, func(v ripe.TraceObservation) error {
			v.ProbeCountry = probeCountries[v.ProbeID]
			return encoder.Encode(v)
		})
	}
	input.Close()
	if err != nil {
		normTmp.Close()
		return err
	}
	if read == 0 || rejected > read/100 {
		normTmp.Close()
		return fmt.Errorf("refusing snapshot: %d records read, %d rejected", read, rejected)
	}
	if err := normTmp.Sync(); err != nil {
		normTmp.Close()
		return err
	}
	if err := normTmp.Close(); err != nil {
		return err
	}
	ext := filepath.Join(rawDir, base+".jsonl")
	normalized := filepath.Join(normDir, base+".jsonl")
	if err := os.Rename(rawTmp.Name(), ext); err != nil {
		return err
	}
	if err := os.Rename(normTmp.Name(), normalized); err != nil {
		os.Remove(ext)
		return err
	}
	selectedProbes := make([]uint64, 0, len(probeIDs))
	for _, id := range probeIDs {
		parsed, _ := strconv.ParseUint(id, 10, 64)
		selectedProbes = append(selectedProbes, parsed)
	}
	probeMetadataURL := ""
	if len(selectedProbes) > 0 {
		probeMetadataURL = "https://atlas.ripe.net/api/v2/probes/"
	}
	m := manifest{Source: "RIPE Atlas", Dataset: kind, SourceURL: u.String(), FetchedAtUTC: time.Now().UTC(), SHA256: hex.EncodeToString(hasher.Sum(nil)), Bytes: bytesRead, RowsRead: read, RowsRejected: rejected, RowsWritten: read - rejected, WindowStartUTC: start, WindowStopUTC: stop, MeasurementID: measurement, ProbeCountries: len(probeCountries), ProbeIDs: selectedProbes, ProbeMetadata: probeMetadataURL, TermsReference: "https://atlas.ripe.net/docs/apis/measurement-result-format/", Attribution: "RIPE Atlas — https://atlas.ripe.net/"}
	manifestPath := strings.TrimSuffix(normalized, ".jsonl") + ".manifest.json"
	encoded, _ := json.MarshalIndent(m, "", "  ")
	manifestTmp, err := os.CreateTemp(normDir, ".manifest-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(manifestTmp.Name())
	if _, err := manifestTmp.Write(append(encoded, '\n')); err != nil {
		manifestTmp.Close()
		return err
	}
	if err := manifestTmp.Sync(); err != nil {
		manifestTmp.Close()
		return err
	}
	if err := manifestTmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(manifestTmp.Name(), manifestPath); err != nil {
		return err
	}
	fmt.Printf("saved %d normalized %s results from %d source records (%d rejected, %d bytes)\nraw: %s\nnormalized: %s\nmanifest: %s\n", m.RowsWritten, kind, read, rejected, bytesRead, ext, normalized, manifestPath)
	return nil
}

type probeCountryResponse struct {
	Results []struct {
		ID          uint64 `json:"id"`
		CountryCode string `json:"country_code"`
	} `json:"results"`
}

func fetchProbeCountries(client *http.Client, probeIDs []string) (map[uint64]string, error) {
	countries := make(map[uint64]string, len(probeIDs))
	for start := 0; start < len(probeIDs); start += 100 {
		end := min(start+100, len(probeIDs))
		endpoint, _ := url.Parse("https://atlas.ripe.net/api/v2/probes/")
		query := endpoint.Query()
		query.Set("id__in", strings.Join(probeIDs[start:end], ","))
		query.Set("fields", "id,country_code")
		query.Set("page_size", "100")
		query.Set("format", "json")
		endpoint.RawQuery = query.Encode()
		request, err := http.NewRequest(http.MethodGet, endpoint.String(), nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("User-Agent", "global-network-latency/0.1 (public research collector)")
		response, err := client.Do(request)
		if err != nil {
			return nil, err
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			return nil, fmt.Errorf("RIPE Atlas probe metadata returned HTTP %d", response.StatusCode)
		}
		var payload probeCountryResponse
		decodeErr := json.NewDecoder(io.LimitReader(response.Body, 1_000_000)).Decode(&payload)
		closeErr := response.Body.Close()
		if decodeErr != nil {
			return nil, decodeErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		for _, probe := range payload.Results {
			code := strings.ToUpper(strings.TrimSpace(probe.CountryCode))
			if probe.ID > 0 && len(code) == 2 {
				countries[probe.ID] = code
			}
		}
	}
	return countries, nil
}

func parseProbeIDs(value string) ([]string, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	parts := strings.Split(value, ",")
	seen := map[string]bool{}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		n, err := strconv.ParseUint(id, 10, 64)
		if err != nil || n == 0 {
			return nil, fmt.Errorf("invalid probe ID %q", id)
		}
		id = strconv.FormatUint(n, 10)
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func retryDelay(value string, attempt int) time.Duration {
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 && seconds <= 30 {
		return time.Duration(seconds) * time.Second
	}
	if retryAt, err := http.ParseTime(value); err == nil {
		wait := time.Until(retryAt)
		if wait > 0 && wait <= 30*time.Second {
			return wait
		}
	}
	return time.Duration(attempt+1) * time.Second
}
