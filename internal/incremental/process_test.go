package incremental

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const header = "observation_date,probe_city,target_city,target_country,samples,rtt_median_ms,rtt_p90_ms,rtt_min_ms,hops_avg,probe_country,probe_id,target_recheck\n"
const row = "2026-12-04,KZ-01,Frankfurt,DE,25,80.5,110.2,75.1,8.4,KZ,KZ-01,no\n"

func input(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func lines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}
func summary(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(path, "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err = json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func TestDailyOverlapRevisionLateAndQuarantine(t *testing.T) {
	root := t.TempDir()
	first, err := Process(root, "geocables/daily", input(t, header+row+row+"bad,row\n"))
	if err != nil {
		t.Fatal(err)
	}
	s := summary(t, first)
	if s["written"] != float64(1) || s["duplicates"] != float64(1) || s["rejected"] != float64(1) || s["snapshot_sha256"] == "" {
		t.Fatal(s)
	}
	if len(lines(t, filepath.Join(first, "quarantine.jsonl"))) != 1 {
		t.Fatal("missing quarantine")
	}
	revised := strings.Replace(row, "80.5", "85", 1)
	late := strings.Replace(row, "2026-12-04", "2026-12-03", 1)
	second, err := Process(root, "geocables/daily", input(t, header+row+revised+late))
	if err != nil {
		t.Fatal(err)
	}
	changes := lines(t, filepath.Join(second, "changes.jsonl"))
	if len(changes) != 2 {
		t.Fatal(changes)
	}
	var a, b Change
	if err = json.Unmarshal([]byte(changes[0]), &a); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal([]byte(changes[1]), &b); err != nil {
		t.Fatal(err)
	}
	if a.Kind != "revision" || a.Late || b.Kind != "insert" || !b.Late {
		t.Fatalf("%+v %+v", a, b)
	}
	third, err := Process(root, "geocables/daily", input(t, header+row+revised+late))
	if err != nil {
		t.Fatal(err)
	}
	if summary(t, third)["duplicates"] != float64(3) || len(lines(t, filepath.Join(third, "changes.jsonl"))) != 0 {
		t.Fatal("replay not deduplicated")
	}
}
func TestRipeAndSourceIsolation(t *testing.T) {
	root := t.TempDir()
	raw := `{"msm_id":100,"prb_id":200,"timestamp":1700000000,"af":4,"sent":1,"rcvd":1,"result":[{"rtt":12}]}` + "\n"
	path, err := Process(root, "ripe/ping/100", input(t, raw+"{broken\n"), map[uint64]string{200: "DE"})
	if err != nil {
		t.Fatal(err)
	}
	if summary(t, path)["rejected"] != float64(1) || !strings.Contains(lines(t, filepath.Join(path, "changes.jsonl"))[0], `"probe_country":"DE"`) {
		t.Fatal("missing enrichment or quarantine")
	}
	other, err := Process(root, "ripe/ping/101", input(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if summary(t, other)["rejected"] != float64(1) {
		t.Fatal("wrong measurement not quarantined")
	}
}
func TestRollbackAndLock(t *testing.T) {
	root := t.TempDir()
	r, err := Begin(root, "test", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Begin(root, "test", "other"); err == nil {
		t.Fatal("concurrent writer accepted")
	}
	if err = r.Add("key", time.Now(), 1); err != nil {
		t.Fatal(err)
	}
	r.Close()
	if _, err = os.Stat(filepath.Join(root, "current")); !os.IsNotExist(err) {
		t.Fatal("uncommitted checkpoint visible")
	}
	r, err = Begin(root, "test", "hash")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.state.Entries) != 0 {
		t.Fatal("aborted state persisted")
	}
}
func TestArchiveLimitAndMalformedHeader(t *testing.T) {
	root := t.TempDir()
	if _, err := ArchiveAndProcess(filepath.Join(root, "inc"), filepath.Join(root, "raw"), "geocables/daily", strings.NewReader("12345"), 4); err == nil {
		t.Fatal("oversized input accepted")
	}
	if _, err := Process(filepath.Join(root, "inc"), "geocables/daily", input(t, "wrong,header\n")); err == nil {
		t.Fatal("invalid header accepted")
	}
}

func TestOtherDatasets(t *testing.T) {
	cases := []struct{ source, raw string }{
		{"geocables/events", "detected_at_utc,event_type,severity,source_city,target_city,cable_id,cable_name,rtt_current_ms,rtt_baseline_ms,ratio,description,cable_page,probe_country,probe_id\n2026-12-04 12:00:00,spike,warning,A,B,c1,C,20,10,2,spike,,DE,p1\n"},
		{"geocables/exit-networks", "observation_date,probe_country,probe_id,exit_asn,exit_network,traces,share_pct\n2026-12-04,DE,p1,AS123,Example,10,50\n"},
		{"ripe/traceroute/12", `{"msm_id":12,"prb_id":34,"timestamp":1700000000,"af":4,"result":[{"hop":1,"result":[{"x":"*"}]}]}` + "\n"},
	}
	for _, tc := range cases {
		t.Run(tc.source, func(t *testing.T) {
			root := t.TempDir()
			path, err := Process(root, tc.source, input(t, tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if summary(t, path)["written"] != float64(1) {
				t.Fatal(summary(t, path))
			}
			path, err = Process(root, tc.source, input(t, tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if summary(t, path)["duplicates"] != float64(1) {
				t.Fatal(summary(t, path))
			}
		})
	}
}
