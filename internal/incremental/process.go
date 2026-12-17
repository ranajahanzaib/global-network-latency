package incremental

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ranajahanzaib/global-network-latency/internal/archive"
	"github.com/ranajahanzaib/global-network-latency/internal/geocables"
	"github.com/ranajahanzaib/global-network-latency/internal/ripe"
)

// Process reads an immutable raw snapshot. Source identifies the dataset and,
// for Atlas, the measurement. Different sources have separate checkpoints.
func Process(root, source, path string, countries ...map[uint64]string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	snapshot := hex.EncodeToString(h.Sum(nil))
	run, err := Begin(filepath.Join(root, digest([]byte(source))), source, snapshot)
	if err != nil {
		return "", err
	}
	defer run.Close()
	csvReject := func(n uint64, raw []string, e error) error { return run.Reject(n, raw, e) }
	jsonReject := func(n uint64, raw json.RawMessage, e error) error {
		// Invalid JSON cannot be embedded as a JSON value.
		return run.Reject(n, string(raw), e)
	}
	key := func(parts ...any) string { b, _ := json.Marshal(parts); return string(b) }
	var parseErr error
	switch source {
	case "geocables/daily":
		_, _, parseErr = geocables.ParseDaily(f, func(v geocables.DailyObservation) error {
			return run.Add(key(v.ObservationDate, v.ProbeID, v.Target, v.TargetCountry), v.ObservationDate, v)
		}, csvReject)
	case "geocables/events":
		_, _, parseErr = geocables.ParseRouteEvents(f, func(v geocables.RouteEvent) error {
			return run.Add(key(v.DetectedAtUTC, v.EventType, v.Source, v.Target, v.CableID, v.ProbeID), v.DetectedAtUTC, v)
		}, csvReject)
	case "geocables/exit-networks":
		_, _, parseErr = geocables.ParseExitNetworks(f, func(v geocables.ExitNetwork) error {
			identity := v.ASN
			if !strings.HasPrefix(identity, "AS") {
				identity += "/" + v.Network
			}
			return run.Add(key(v.ObservationDate, v.ProbeID, identity), v.ObservationDate, v)
		}, csvReject)
	default:
		parsedKind, id, valid := ripeSource(source)
		if !valid {
			return "", fmt.Errorf("unsupported source %q", source)
		}
		switch parsedKind {
		case "ping":
			_, _, parseErr = ripe.ParsePing(f, func(v ripe.PingObservation) error {
				if len(countries) > 0 {
					v.ProbeCountry = countries[0][v.ProbeID]
				}
				if v.MeasurementID != id {
					return run.Reject(0, v, fmt.Errorf("measurement ID differs from source"))
				}
				return run.Add(key(v.MeasurementID, v.ProbeID, v.TimestampUTC, v.AddressFamily, v.Target, v.DestinationIP), v.TimestampUTC, v)
			}, jsonReject)
		case "traceroute":
			_, _, parseErr = ripe.ParseTraceroute(f, func(v ripe.TraceObservation) error {
				if len(countries) > 0 {
					v.ProbeCountry = countries[0][v.ProbeID]
				}
				if v.MeasurementID != id {
					return run.Reject(0, v, fmt.Errorf("measurement ID differs from source"))
				}
				return run.Add(key(v.MeasurementID, v.ProbeID, v.TimestampUTC, v.AddressFamily, v.Target, v.DestinationIP), v.TimestampUTC, v)
			}, jsonReject)
		default:
			return "", fmt.Errorf("unsupported source %q", source)
		}
	}
	if parseErr != nil {
		return "", parseErr
	}
	return run.Commit()
}

func ripeSource(source string) (string, uint64, bool) {
	parts := strings.Split(source, "/")
	if len(parts) != 3 || parts[0] != "ripe" || (parts[1] != "ping" && parts[1] != "traceroute") {
		return "", 0, false
	}
	id, err := strconv.ParseUint(parts[2], 10, 64)
	return parts[1], id, err == nil && id > 0 && strconv.FormatUint(id, 10) == parts[2]
}

// ArchiveAndProcess saves a bounded, content-addressed raw snapshot before processing.
func ArchiveAndProcess(root, rawDir, source string, input io.Reader, maxBytes int64, countries ...map[uint64]string) (string, error) {
	if err := archive.EnsureCapacity(rawDir, maxBytes, archive.RawLimitBytes); err != nil {
		return "", err
	}
	if err := os.MkdirAll(rawDir, 0755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(rawDir, ".snapshot-")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(input, maxBytes+1))
	if err != nil {
		f.Close()
		return "", err
	}
	if n > maxBytes {
		f.Close()
		return "", fmt.Errorf("snapshot exceeds %d bytes", maxBytes)
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	path := filepath.Join(rawDir, digest([]byte(source))+"-"+hex.EncodeToString(h.Sum(nil))+".raw")
	if err = os.Rename(f.Name(), path); err != nil {
		return "", err
	}
	return Process(root, source, path, countries...)
}
