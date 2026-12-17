package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ranajahanzaib/global-network-latency/internal/archive"
	"github.com/ranajahanzaib/global-network-latency/internal/geocables"
	"github.com/ranajahanzaib/global-network-latency/internal/incremental"
)

const maxAllowedBytes int64 = 5_000_000_000

type manifest struct {
	Source           string    `json:"source"`
	Dataset          string    `json:"dataset"`
	FetchedAtUTC     time.Time `json:"fetched_at_utc"`
	SHA256           string    `json:"sha256"`
	Bytes            int64     `json:"bytes"`
	RowsRead         uint64    `json:"rows_read"`
	RowsRejected     uint64    `json:"rows_rejected"`
	RowsWritten      uint64    `json:"rows_written"`
	License          string    `json:"license"`
	Attribution      string    `json:"attribution"`
	SourceMirror     string    `json:"source_mirror,omitempty"`
	SourceURL        string    `json:"source_url,omitempty"`
	SourceVersion    string    `json:"source_version,omitempty"`
	RequestedFromUTC string    `json:"requested_from_utc,omitempty"`
	RequestedToUTC   string    `json:"requested_to_utc,omitempty"`
	ObservedFromUTC  string    `json:"observed_from_utc,omitempty"`
	ObservedToUTC    string    `json:"observed_to_utc,omitempty"`
}

func main() {
	endpoint := flag.String("url", "", "GeoCables CSV URL (defaults to the selected dataset endpoint)")
	dataset := flag.String("dataset", "daily", "Dataset: daily, events, or exit-networks")
	inputFile := flag.String("input", "", "Normalize an existing raw CSV snapshot without downloading it")
	backfillSource := flag.String("source", "", "Historical mirror: zenodo or huggingface")
	backfillStart := flag.String("start", "", "Inclusive UTC start date (YYYY-MM-DD)")
	backfillStop := flag.String("stop", "", "Inclusive UTC stop date (YYYY-MM-DD)")
	outDir := flag.String("out", "data", "Directory for immutable raw snapshots and normalized CSV")
	maxBytes := flag.Int64("max-bytes", 200_000_000, "Maximum download size (hard ceiling: 5,000,000,000 bytes)")
	incDir := flag.String("incremental-dir", "", "Persist incremental runs and checkpoints in this directory")
	flag.Parse()
	if *incDir != "" && *backfillSource != "" {
		fmt.Fprintln(os.Stderr, "incremental mode cannot be combined with mirror backfill; process its raw snapshot with -input")
		os.Exit(2)
	}
	if *incDir != "" && *inputFile != "" {
		info, err := os.Stat(*inputFile)
		if err != nil || !info.Mode().IsRegular() || *maxBytes < 1 || *maxBytes > maxAllowedBytes || info.Size() > *maxBytes {
			fmt.Fprintln(os.Stderr, "invalid or oversized input")
			os.Exit(1)
		}
		path, err := incremental.Process(*incDir, "geocables/"+*dataset, *inputFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(path)
		return
	}
	if *inputFile != "" {
		if err := normalizeFile(*inputFile, *dataset, *outDir, *maxBytes); err != nil {
			fmt.Fprintln(os.Stderr, "normalization failed:", err)
			os.Exit(1)
		}
		return
	}
	if *backfillSource != "" {
		if err := collectBackfill(*backfillSource, *dataset, *backfillStart, *backfillStop, *outDir, *maxBytes); err != nil {
			fmt.Fprintln(os.Stderr, "backfill failed:", err)
			os.Exit(1)
		}
		return
	}
	if err := collect(*endpoint, *dataset, *outDir, *maxBytes, *incDir); err != nil {
		fmt.Fprintln(os.Stderr, "collection failed:", err)
		os.Exit(1)
	}
}

func normalizeFile(input, dataset, outDir string, maxBytes int64) error {
	if dataset != "daily" && dataset != "events" && dataset != "exit-networks" {
		return fmt.Errorf("unsupported dataset %q", dataset)
	}
	info, err := os.Stat(input)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("input must be a regular file")
	}
	if maxBytes < 1 || maxBytes > maxAllowedBytes || info.Size() > maxBytes {
		return fmt.Errorf("input size %d exceeds configured limit %d", info.Size(), maxBytes)
	}
	timestamp := time.Now().UTC().Format("20060102T150405Z")
	base := "geocables-" + map[string]string{"daily": "latency-daily", "events": "route-events", "exit-networks": "exit-networks"}[dataset]
	ext := ".jsonl"
	if dataset == "daily" {
		ext = ".csv"
	}
	outPath := filepath.Join(outDir, "normalized", base+"-"+timestamp+ext)
	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(outPath), ".normalized-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	source, err := os.Open(input)
	if err != nil {
		tmp.Close()
		return err
	}
	defer source.Close()
	hasher := sha256.New()
	read, rejected, err := normalize(dataset, tmp, io.TeeReader(source, hasher))
	if err != nil {
		tmp.Close()
		return err
	}
	if read == 0 || rejected > read/100 {
		tmp.Close()
		return fmt.Errorf("refusing normalized output: %d rows read, %d rejected", read, rejected)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), outPath); err != nil {
		return err
	}
	manifestDataset := map[string]string{"daily": "daily-latency", "events": "route-events", "exit-networks": "exit-networks"}[dataset]
	m := manifest{Source: "GeoCables", Dataset: manifestDataset, FetchedAtUTC: info.ModTime().UTC(), SHA256: hex.EncodeToString(hasher.Sum(nil)), Bytes: info.Size(), RowsRead: read, RowsRejected: rejected, RowsWritten: read - rejected, License: "CC BY 4.0", Attribution: "GeoCables — https://geocables.com/dataset"}
	mPath := strings.TrimSuffix(outPath, ext) + ".manifest.json"
	encoded, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(mPath, append(encoded, '\n'), 0644); err != nil {
		return err
	}
	fmt.Printf("normalized %d rows from %s (%d rejected)\noutput: %s\nmanifest: %s\n", m.RowsWritten, filepath.Base(input), rejected, outPath, mPath)
	return nil
}

func collect(endpoint, dataset, outDir string, maxBytes int64, incDir string) error {
	if dataset != "daily" && dataset != "events" && dataset != "exit-networks" {
		return fmt.Errorf("unsupported dataset %q", dataset)
	}
	if endpoint == "" {
		path := map[string]string{"daily": "geocables-latency-daily.csv", "events": "geocables-route-events.csv", "exit-networks": "geocables-exit-networks-daily.csv"}[dataset]
		endpoint = "https://geocables.com/data/" + path
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host != "geocables.com" || u.User != nil {
		return fmt.Errorf("URL must use HTTPS on geocables.com")
	}
	if maxBytes < 1 || maxBytes > maxAllowedBytes {
		return fmt.Errorf("max-bytes must be between 1 and %d", maxAllowedBytes)
	}
	client := &http.Client{Timeout: 4 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != "geocables.com" {
			return fmt.Errorf("refusing redirect outside geocables.com")
		}
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		return nil
	}}
	req, _ := http.NewRequest(http.MethodGet, u.String(), nil)
	req.Header.Set("User-Agent", "global-network-latency/0.1 (open-source research collector)")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("source returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return fmt.Errorf("source advertises %d bytes, limit is %d", resp.ContentLength, maxBytes)
	}
	if incDir != "" {
		path, err := incremental.ArchiveAndProcess(incDir, filepath.Join(outDir, "raw"), "geocables/"+dataset, resp.Body, maxBytes)
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	if err := archive.EnsureCapacity(filepath.Join(outDir, "raw"), maxBytes, maxAllowedBytes); err != nil {
		return err
	}
	timestamp := time.Now().UTC().Format("20060102T150405Z")
	baseName := "geocables-" + map[string]string{"daily": "latency-daily", "events": "route-events", "exit-networks": "exit-networks"}[dataset]
	rawFinal := filepath.Join(outDir, "raw", baseName+"-"+timestamp+".csv")
	extension := ".jsonl"
	if dataset == "daily" {
		extension = ".csv"
	}
	normFinal := filepath.Join(outDir, "normalized", baseName+"-"+timestamp+extension)
	if err := os.MkdirAll(filepath.Dir(rawFinal), 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(normFinal), 0755); err != nil {
		return err
	}
	rawTmp, err := os.CreateTemp(filepath.Dir(rawFinal), ".snapshot-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(rawTmp.Name())
	normTmp, err := os.CreateTemp(filepath.Dir(normFinal), ".normalized-*.tmp")
	if err != nil {
		rawTmp.Close()
		return err
	}
	defer os.Remove(normTmp.Name())
	hasher := sha256.New()
	limited := &io.LimitedReader{R: resp.Body, N: maxBytes + 1}
	read, rejected, parseErr := normalize(dataset, normTmp, io.TeeReader(limited, io.MultiWriter(rawTmp, hasher)))
	bytesRead := maxBytes + 1 - limited.N
	if parseErr != nil {
		rawTmp.Close()
		normTmp.Close()
		return parseErr
	}
	if bytesRead > maxBytes {
		rawTmp.Close()
		normTmp.Close()
		return fmt.Errorf("download exceeded configured size limit (%d bytes)", maxBytes)
	}
	if read == 0 || rejected > read/100 {
		rawTmp.Close()
		normTmp.Close()
		return fmt.Errorf("refusing snapshot: %d rows read, %d rejected", read, rejected)
	}
	if err := rawTmp.Sync(); err != nil {
		rawTmp.Close()
		normTmp.Close()
		return err
	}
	if err := normTmp.Sync(); err != nil {
		rawTmp.Close()
		normTmp.Close()
		return err
	}
	if err := rawTmp.Close(); err != nil {
		normTmp.Close()
		return err
	}
	if err := normTmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(rawTmp.Name(), rawFinal); err != nil {
		return err
	}
	if err := os.Rename(normTmp.Name(), normFinal); err != nil {
		_ = os.Remove(rawFinal)
		return err
	}
	manifestDataset := map[string]string{"daily": "daily-latency", "events": "route-events", "exit-networks": "exit-networks"}[dataset]
	m := manifest{Source: "GeoCables", Dataset: manifestDataset, FetchedAtUTC: time.Now().UTC(), SHA256: hex.EncodeToString(hasher.Sum(nil)), Bytes: bytesRead, RowsRead: read, RowsRejected: rejected, RowsWritten: read - rejected, License: "CC BY 4.0", Attribution: "GeoCables — https://geocables.com/dataset"}
	manifestPath := strings.TrimSuffix(normFinal, extension) + ".manifest.json"
	encoded, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(manifestPath, append(encoded, '\n'), 0644); err != nil {
		return err
	}
	fmt.Printf("saved %d normalized rows from %d source records (%d rejected, %d bytes)\nraw: %s\nnormalized: %s\nmanifest: %s\n", m.RowsWritten, read, rejected, bytesRead, rawFinal, normFinal, manifestPath)
	return nil
}

func normalize(dataset string, output io.Writer, source io.Reader) (uint64, uint64, error) {
	if dataset == "daily" {
		return geocables.WriteNormalized(output, source)
	}
	encoder := json.NewEncoder(output)
	if dataset == "events" {
		return geocables.ParseRouteEvents(source, func(e geocables.RouteEvent) error { return encoder.Encode(e) })
	}
	return geocables.ParseExitNetworks(source, func(n geocables.ExitNetwork) error { return encoder.Encode(n) })
}
