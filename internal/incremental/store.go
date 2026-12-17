// Package incremental maintains immutable ingestion runs and a per-source checkpoint.
package incremental

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type Entry struct {
	Hash string          `json:"hash"`
	Seen map[string]bool `json:"seen"`
}
type Checkpoint struct {
	Source    string           `json:"source"`
	Watermark time.Time        `json:"watermark_utc"`
	Entries   map[string]Entry `json:"entries"`
	Snapshot  string           `json:"snapshot_sha256"`
}
type Change struct {
	Key    string    `json:"key"`
	Time   time.Time `json:"observation_time_utc"`
	Kind   string    `json:"kind"`
	Late   bool      `json:"late"`
	Record any       `json:"record"`
}
type Rejection struct {
	Source   string `json:"source"`
	Snapshot string `json:"snapshot_sha256"`
	Line     uint64 `json:"line"`
	Reason   string `json:"reason"`
	Raw      any    `json:"raw"`
}

type Run struct {
	dir, temp                     string
	state                         Checkpoint
	previous                      time.Time
	changes, quarantine           *os.File
	duplicates, written, rejected uint64
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// Begin holds an exclusive directory lock until Close. Runs are committed by
// atomically renaming a directory containing both the journal and checkpoint.
func Begin(root, source, snapshot string) (*Run, error) {
	if err := os.MkdirAll(root, 0755); err != nil {
		return nil, err
	}
	lock := filepath.Join(root, ".lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return nil, fmt.Errorf("acquire ingestion lock: %w", err)
	}
	r := &Run{dir: root}
	fail := func(err error) (*Run, error) { r.Close(); return nil, err }
	r.state = Checkpoint{Source: source, Entries: map[string]Entry{}}
	current, err := os.ReadFile(filepath.Join(root, "current"))
	if err == nil {
		name := string(current)
		if filepath.Base(name) != name || name == "." || name == ".." {
			return fail(fmt.Errorf("invalid checkpoint pointer"))
		}
		data, e := os.ReadFile(filepath.Join(root, name, "checkpoint.json"))
		if e != nil {
			return fail(e)
		}
		if e = json.Unmarshal(data, &r.state); e != nil {
			return fail(e)
		}
		if r.state.Source != source || r.state.Entries == nil {
			return fail(fmt.Errorf("checkpoint source mismatch or invalid entries"))
		}
	} else if !os.IsNotExist(err) {
		return fail(err)
	}
	for _, entry := range r.state.Entries {
		if entry.Seen == nil {
			return fail(fmt.Errorf("invalid checkpoint entry"))
		}
	}
	r.previous = r.state.Watermark
	r.state.Snapshot = snapshot
	r.temp, err = os.MkdirTemp(root, ".run-")
	if err != nil {
		return fail(err)
	}
	r.changes, err = os.Create(filepath.Join(r.temp, "changes.jsonl"))
	if err != nil {
		return fail(err)
	}
	r.quarantine, err = os.Create(filepath.Join(r.temp, "quarantine.jsonl"))
	if err != nil {
		return fail(err)
	}
	return r, nil
}
func (r *Run) Add(key string, at time.Time, record any) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	hash := digest(data)
	entry, exists := r.state.Entries[key]
	if exists && entry.Seen[hash] {
		r.duplicates++
		return nil
	}
	kind := "insert"
	if exists {
		kind = "revision"
	} else {
		entry.Seen = map[string]bool{}
	}
	entry.Hash = hash
	entry.Seen[hash] = true
	r.state.Entries[key] = entry
	if at.After(r.state.Watermark) {
		r.state.Watermark = at.UTC()
	}
	r.written++
	return json.NewEncoder(r.changes).Encode(Change{key, at.UTC(), kind, !r.previous.IsZero() && at.Before(r.previous), record})
}
func (r *Run) Reject(line uint64, raw any, reason error) error {
	r.rejected++
	return json.NewEncoder(r.quarantine).Encode(Rejection{r.state.Source, r.state.Snapshot, line, reason.Error(), raw})
}
func (r *Run) Commit() (string, error) {
	for _, f := range []*os.File{r.changes, r.quarantine} {
		if err := f.Sync(); err != nil {
			return "", err
		}
		if err := f.Close(); err != nil {
			return "", err
		}
	}
	b, err := json.MarshalIndent(r.state, "", "  ")
	if err != nil {
		return "", err
	}
	if err = writeSynced(filepath.Join(r.temp, "checkpoint.json"), append(b, '\n')); err != nil {
		return "", err
	}
	attribution := "GeoCables — https://geocables.com/dataset"
	if len(r.state.Source) >= 5 && r.state.Source[:5] == "ripe/" {
		attribution = "RIPE Atlas — https://atlas.ripe.net/"
	}
	summary := struct {
		Source      string `json:"source"`
		Snapshot    string `json:"snapshot_sha256"`
		Attribution string `json:"attribution"`
		Written     uint64 `json:"written"`
		Duplicates  uint64 `json:"duplicates"`
		Rejected    uint64 `json:"rejected"`
	}{r.state.Source, r.state.Snapshot, attribution, r.written, r.duplicates, r.rejected}
	b, err = json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return "", err
	}
	if err = writeSynced(filepath.Join(r.temp, "summary.json"), append(b, '\n')); err != nil {
		return "", err
	}
	name := "run-" + filepath.Base(r.temp)[5:]
	if err = os.Rename(r.temp, filepath.Join(r.dir, name)); err != nil {
		return "", err
	}
	r.temp = ""
	pointer, err := os.CreateTemp(r.dir, ".current-")
	if err != nil {
		return "", err
	}
	defer os.Remove(pointer.Name())
	if _, err = io.WriteString(pointer, name); err != nil {
		pointer.Close()
		return "", err
	}
	if err = pointer.Sync(); err != nil {
		pointer.Close()
		return "", err
	}
	if err = pointer.Close(); err != nil {
		return "", err
	}
	if err = os.Rename(pointer.Name(), filepath.Join(r.dir, "current")); err != nil {
		return "", err
	}
	return filepath.Join(r.dir, name), nil
}
func writeSynced(path string, b []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
func (r *Run) Close() {
	if r.changes != nil {
		r.changes.Close()
	}
	if r.quarantine != nil {
		r.quarantine.Close()
	}
	if r.temp != "" {
		os.RemoveAll(r.temp)
	}
	os.Remove(filepath.Join(r.dir, ".lock"))
}
