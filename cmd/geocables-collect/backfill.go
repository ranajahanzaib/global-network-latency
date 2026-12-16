package main

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ranajahanzaib/global-network-latency/internal/archive"
)

const hfRepository = "geocables/internet-latency-and-routing-events"
const zenodoConcept = "22944461"

type backfillManifest struct {
	Version         string `json:"version"`
	License         string `json:"license"`
	LandingPage     string `json:"landing_page"`
	LatencyCoverage string `json:"latency_coverage"`
	Files           []struct {
		Name   string `json:"file"`
		Bytes  int64  `json:"bytes"`
		SHA256 string `json:"sha256"`
	} `json:"files"`
}

type backfillRecord struct {
	ID    int64 `json:"id"`
	Files []struct {
		Key  string `json:"key"`
		Size int64  `json:"size"`
	} `json:"files"`
}

type backfillHFInfo struct {
	SHA string `json:"sha"`
}
type backfillHFManifest struct {
	License       string `json:"license"`
	Attribution   string `json:"attribution"`
	Distributions []struct {
		Name     string `json:"name"`
		Coverage string `json:"temporal_coverage"`
		Bytes    int64  `json:"csv_bytes"`
		SHA256   string `json:"csv_sha256"`
	} `json:"distributions"`
}

type backfillFile struct {
	dataset, version, address, sha256, coverage, license, attribution string
	size                                                              int64
}

func collectBackfill(source, dataset, startText, stopText, outDir string, maxBytes int64) error {
	return collectBackfillWithClient(source, dataset, startText, stopText, outDir, maxBytes, backfillClient())
}

func collectBackfillWithClient(source, dataset, startText, stopText, outDir string, maxBytes int64, client *http.Client) error {
	start, err := time.Parse("2006-01-02", startText)
	if err != nil {
		return fmt.Errorf("start must use YYYY-MM-DD")
	}
	stop, err := time.Parse("2006-01-02", stopText)
	if err != nil || stop.Before(start) {
		return fmt.Errorf("stop must use YYYY-MM-DD and be on or after start")
	}
	if maxBytes < 1 || maxBytes > maxAllowedBytes {
		return fmt.Errorf("max-bytes must be between 1 and %d", maxAllowedBytes)
	}
	if dataset != "daily" && dataset != "events" && dataset != "exit-networks" {
		return fmt.Errorf("unsupported dataset %q", dataset)
	}
	var sourceFile backfillFile
	switch source {
	case "zenodo":
		sourceFile, err = discoverZenodo(client, dataset)
	case "huggingface":
		sourceFile, err = discoverHuggingFace(client, dataset)
	default:
		return fmt.Errorf("source must be zenodo or huggingface")
	}
	if err != nil {
		return err
	}
	if sourceFile.size < 1 || sourceFile.size > maxBytes {
		return fmt.Errorf("mirror file size %d exceeds per-file limit %d", sourceFile.size, maxBytes)
	}
	if sourceFile.coverage != "" {
		from, to, parseErr := parseBackfillCoverage(sourceFile.coverage)
		if parseErr != nil {
			return fmt.Errorf("mirror manifest has invalid coverage")
		}
		if start.Before(from) || stop.After(to) {
			return fmt.Errorf("requested range %s through %s exceeds mirror coverage %s through %s", startText, stopText, from.Format("2006-01-02"), to.Format("2006-01-02"))
		}
	}
	rawDir, normalizedDir := filepath.Join(outDir, "raw"), filepath.Join(outDir, "normalized")
	if err := archive.EnsureCapacity(rawDir, sourceFile.size, maxAllowedBytes); err != nil {
		return err
	}
	if err := os.MkdirAll(rawDir, 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(normalizedDir, 0755); err != nil {
		return err
	}
	fetched := time.Now().UTC()
	stamp := fetched.Format("20060102T150405.000000000Z")
	stem := fmt.Sprintf("geocables-%s-%s-%s-%s-%s", source, dataset, startText, stopText, stamp)
	rawPath := filepath.Join(rawDir, stem+".csv")
	ext := ".jsonl"
	if dataset == "daily" {
		ext = ".csv"
	}
	normalizedPath := filepath.Join(normalizedDir, stem+ext)
	raw, err := os.CreateTemp(rawDir, ".backfill-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(raw.Name())
	hasher := sha256.New()
	bytesRead, err := downloadBackfillFile(client, sourceFile, maxBytes, raw, hasher)
	if err != nil {
		raw.Close()
		return err
	}
	if bytesRead != sourceFile.size {
		raw.Close()
		return fmt.Errorf("mirror size changed during download")
	}
	digest := hex.EncodeToString(hasher.Sum(nil))
	if sourceFile.sha256 != "" && !strings.EqualFold(digest, sourceFile.sha256) {
		raw.Close()
		return fmt.Errorf("mirror SHA-256 checksum mismatch")
	}
	if err := raw.Sync(); err != nil {
		raw.Close()
		return err
	}
	if err := raw.Close(); err != nil {
		return err
	}
	filtered, observedFrom, observedTo, selected, err := filterBackfillCSV(raw.Name(), dataset, start, stop)
	if err != nil {
		return err
	}
	defer os.Remove(filtered)
	if selected == 0 {
		return fmt.Errorf("mirror file has no rows in the requested range")
	}
	selectedFile, err := os.Open(filtered)
	if err != nil {
		return err
	}
	normalized, err := os.CreateTemp(normalizedDir, ".backfill-*.tmp")
	if err != nil {
		selectedFile.Close()
		return err
	}
	defer os.Remove(normalized.Name())
	rows, rejected, parseErr := normalize(dataset, normalized, selectedFile)
	selectedFile.Close()
	if parseErr != nil {
		normalized.Close()
		return parseErr
	}
	if rows == 0 || rejected > rows/100 {
		normalized.Close()
		return fmt.Errorf("refusing output: %d rows read, %d rejected", rows, rejected)
	}
	if err := normalized.Sync(); err != nil {
		normalized.Close()
		return err
	}
	if err := normalized.Close(); err != nil {
		return err
	}
	if err := os.Rename(raw.Name(), rawPath); err != nil {
		return err
	}
	if err := os.Rename(normalized.Name(), normalizedPath); err != nil {
		os.Remove(rawPath)
		return err
	}
	result := manifest{Source: "GeoCables", Dataset: sourceFile.dataset, SourceMirror: source, FetchedAtUTC: fetched, SHA256: digest, Bytes: bytesRead, RowsRead: rows, RowsRejected: rejected, RowsWritten: rows - rejected, License: sourceFile.license, Attribution: sourceFile.attribution, SourceURL: sourceFile.address, SourceVersion: sourceFile.version, RequestedFromUTC: startText, RequestedToUTC: stopText, ObservedFromUTC: observedFrom, ObservedToUTC: observedTo}
	result.Dataset = map[string]string{"daily": "daily-latency", "events": "route-events", "exit-networks": "exit-networks"}[dataset]
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		os.Remove(rawPath)
		os.Remove(normalizedPath)
		return err
	}
	manifestPath := strings.TrimSuffix(normalizedPath, ext) + ".manifest.json"
	manifestTemp, err := os.CreateTemp(normalizedDir, ".backfill-manifest-*.tmp")
	if err != nil {
		os.Remove(rawPath)
		os.Remove(normalizedPath)
		return err
	}
	manifestTempName := manifestTemp.Name()
	defer os.Remove(manifestTempName)
	if _, err := manifestTemp.Write(append(encoded, '\n')); err != nil {
		manifestTemp.Close()
		os.Remove(rawPath)
		os.Remove(normalizedPath)
		return err
	}
	if err := manifestTemp.Sync(); err != nil {
		manifestTemp.Close()
		os.Remove(rawPath)
		os.Remove(normalizedPath)
		return err
	}
	if err := manifestTemp.Close(); err != nil {
		os.Remove(rawPath)
		os.Remove(normalizedPath)
		return err
	}
	if err := os.Rename(manifestTempName, manifestPath); err != nil {
		os.Remove(rawPath)
		os.Remove(normalizedPath)
		return err
	}
	fmt.Printf("saved %d rows from %s %s (%s)\nraw: %s\nnormalized: %s\nmanifest: %s\n", result.RowsWritten, source, dataset, sourceFile.version, rawPath, normalizedPath, manifestPath)
	return nil
}

func backfillClient() *http.Client {
	return &http.Client{Timeout: 4 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !allowedBackfillURL(req.URL) {
			return fmt.Errorf("refusing redirect outside an approved mirror")
		}
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		return nil
	}}
}

func allowedBackfillURL(address *url.URL) bool {
	if address.Scheme != "https" || address.User != nil || (address.Port() != "" && address.Port() != "443") {
		return false
	}
	host := address.Hostname()
	return host == "zenodo.org" || host == "huggingface.co" || strings.HasSuffix(host, ".hf.co")
}

func getBackfill(client *http.Client, address string, limit int64) (*http.Response, error) {
	parsed, err := url.Parse(address)
	if err != nil || !allowedBackfillURL(parsed) {
		return nil, fmt.Errorf("refusing unapproved mirror URL")
	}
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "global-network-latency/0.1 (research collector)")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("mirror returned HTTP %d", response.StatusCode)
	}
	if response.ContentLength > limit {
		response.Body.Close()
		return nil, fmt.Errorf("mirror response exceeds configured limit")
	}
	return response, nil
}

func readBackfillJSON(client *http.Client, address string, target any) error {
	response, err := getBackfill(client, address, 2_000_000)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 2_000_001))
	if err != nil {
		return err
	}
	if len(body) > 2_000_000 {
		return fmt.Errorf("mirror metadata exceeds the 2 MB limit")
	}
	return json.Unmarshal(body, target)
}

func discoverZenodo(client *http.Client, dataset string) (backfillFile, error) {
	var record backfillRecord
	if err := readBackfillJSON(client, "https://zenodo.org/api/records/"+zenodoConcept, &record); err != nil {
		return backfillFile{}, fmt.Errorf("discover Zenodo record: %w", err)
	}
	if record.ID == 0 {
		return backfillFile{}, fmt.Errorf("Zenodo did not resolve the GeoCables record")
	}
	manifestURL := fmt.Sprintf("https://zenodo.org/records/%d/files/manifest.json?download=1", record.ID)
	var meta backfillManifest
	if err := readBackfillJSON(client, manifestURL, &meta); err != nil {
		return backfillFile{}, fmt.Errorf("read Zenodo manifest: %w", err)
	}
	name := map[string]string{"daily": "geocables-latency-daily.csv", "events": "geocables-route-events.csv"}[dataset]
	if name == "" {
		return backfillFile{}, fmt.Errorf("Zenodo does not publish %s", dataset)
	}
	for _, entry := range meta.Files {
		if entry.Name != name {
			continue
		}
		if !validBackfillSHA256(entry.SHA256) {
			return backfillFile{}, fmt.Errorf("Zenodo manifest has an invalid SHA-256 checksum")
		}
		for _, file := range record.Files {
			if file.Key != name {
				continue
			}
			if file.Size != entry.Bytes || entry.Bytes < 1 {
				return backfillFile{}, fmt.Errorf("Zenodo file metadata disagrees with its manifest")
			}
			coverage := ""
			if dataset == "daily" {
				coverage = meta.LatencyCoverage
			}
			return backfillFile{dataset: dataset, version: meta.Version, size: entry.Bytes, sha256: entry.SHA256, coverage: coverage, address: fmt.Sprintf("https://zenodo.org/records/%d/files/%s?download=1", record.ID, name), license: meta.License, attribution: meta.LandingPage}, nil
		}
	}
	return backfillFile{}, fmt.Errorf("Zenodo manifest does not contain %s", name)
}

func discoverHuggingFace(client *http.Client, dataset string) (backfillFile, error) {
	var info backfillHFInfo
	if err := readBackfillJSON(client, "https://huggingface.co/api/datasets/"+hfRepository, &info); err != nil {
		return backfillFile{}, fmt.Errorf("discover Hugging Face snapshot: %w", err)
	}
	if len(info.SHA) != 40 || !isHex(info.SHA) {
		return backfillFile{}, fmt.Errorf("Hugging Face did not return a pinned revision")
	}
	manifestURL := "https://huggingface.co/datasets/" + hfRepository + "/resolve/" + info.SHA + "/manifest.json"
	var meta backfillHFManifest
	if err := readBackfillJSON(client, manifestURL, &meta); err != nil {
		return backfillFile{}, fmt.Errorf("read Hugging Face manifest: %w", err)
	}
	distribution := map[string]string{"daily": "latency_daily", "events": "route_events", "exit-networks": "exit_networks_daily"}[dataset]
	name := map[string]string{"daily": "geocables-latency-daily.csv", "events": "geocables-route-events.csv", "exit-networks": "geocables-exit-networks-daily.csv"}[dataset]
	for _, item := range meta.Distributions {
		if item.Name == distribution {
			if item.Bytes < 1 || !validBackfillSHA256(item.SHA256) {
				return backfillFile{}, fmt.Errorf("Hugging Face manifest has invalid file metadata")
			}
			return backfillFile{dataset: dataset, version: info.SHA, size: item.Bytes, sha256: item.SHA256, coverage: item.Coverage, address: "https://huggingface.co/datasets/" + hfRepository + "/resolve/" + info.SHA + "/" + name, license: meta.License, attribution: meta.Attribution}, nil
		}
	}
	return backfillFile{}, fmt.Errorf("Hugging Face manifest does not publish %s", dataset)
}

func validBackfillSHA256(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func isHex(value string) bool {
	_, err := hex.DecodeString(value)
	return err == nil
}

func parseBackfillCoverage(value string) (time.Time, time.Time, error) {
	startText, stopText, ok := strings.Cut(value, "/")
	if !ok {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid range")
	}
	start, err := time.Parse("2006-01-02", startText)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	stop, err := time.Parse("2006-01-02", stopText)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if stop.Before(start) {
		return time.Time{}, time.Time{}, fmt.Errorf("coverage stop precedes start")
	}
	return start, stop, nil
}

func downloadBackfillFile(client *http.Client, source backfillFile, maxBytes int64, output io.Writer, hasher hash.Hash) (int64, error) {
	response, err := getBackfill(client, source.address, maxBytes)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	limited := &io.LimitedReader{R: response.Body, N: maxBytes + 1}
	bytesRead, err := io.Copy(io.MultiWriter(output, hasher), limited)
	if err != nil {
		return bytesRead, err
	}
	if bytesRead > maxBytes {
		return bytesRead, fmt.Errorf("mirror download exceeded configured limit")
	}
	return bytesRead, nil
}

func filterBackfillCSV(input, dataset string, start, stop time.Time) (string, string, string, uint64, error) {
	source, err := os.Open(input)
	if err != nil {
		return "", "", "", 0, err
	}
	defer source.Close()
	reader := csv.NewReader(source)
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return "", "", "", 0, err
	}
	column := map[string]string{"daily": "observation_date", "events": "detected_at_utc", "exit-networks": "observation_date"}[dataset]
	index := -1
	for i, name := range header {
		if strings.TrimSpace(strings.TrimPrefix(name, "\ufeff")) == column {
			index = i
			break
		}
	}
	if index < 0 {
		return "", "", "", 0, fmt.Errorf("mirror CSV has no %s column", column)
	}
	filtered, err := os.CreateTemp("", "geocables-backfill-*.csv")
	if err != nil {
		return "", "", "", 0, err
	}
	path := filtered.Name()
	writer := csv.NewWriter(filtered)
	if err := writer.Write(header); err != nil {
		filtered.Close()
		os.Remove(path)
		return "", "", "", 0, err
	}
	layout := "2006-01-02"
	if dataset == "events" {
		layout = "2006-01-02 15:04:05"
	}
	var selected uint64
	from, to := "", ""
	for {
		row, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			filtered.Close()
			os.Remove(path)
			return "", "", "", 0, readErr
		}
		if index >= len(row) {
			continue
		}
		parsed, parseErr := time.Parse(layout, strings.TrimSpace(row[index]))
		if parseErr != nil {
			continue
		}
		parsed = parsed.UTC()
		day := parsed.Format("2006-01-02")
		if day < start.Format("2006-01-02") || day > stop.Format("2006-01-02") {
			continue
		}
		if err := writer.Write(row); err != nil {
			filtered.Close()
			os.Remove(path)
			return "", "", "", 0, err
		}
		selected++
		if from == "" || day < from {
			from = day
		}
		if day > to {
			to = day
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		filtered.Close()
		os.Remove(path)
		return "", "", "", 0, err
	}
	if err := filtered.Close(); err != nil {
		os.Remove(path)
		return "", "", "", 0, err
	}
	return path, from, to, selected, nil
}
