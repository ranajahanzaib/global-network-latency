package analyticsapi

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ranajahanzaib/global-network-latency/packages/contracts"
)

// Resource views retain the underlying evidence and identify the source snapshot.
func resourceData(kind string, items []any, summary map[string]any) map[string]any {
	if items == nil {
		items = []any{}
	}
	if summary == nil {
		summary = map[string]any{}
	}
	return map[string]any{"resource": kind, "items": items, "summary": summary}
}
func (s *Server) resource(w http.ResponseWriter, r *http.Request, kind string, items []any, snapshot string, sources []string, summary map[string]any) {
	writeJSON(w, r, 200, envelope{Data: resourceData(kind, items, summary), SnapshotID: snapshot, Sources: sources})
}
func unavailableResource(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, 503, "report_unavailable", "The required source report is unavailable.")
}
func missingResource(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, 404, "not_found", "No matching resource exists in the available snapshot.")
}
func list(value any) []any { items, _ := value.([]any); return items }
func copyObject(value any) map[string]any {
	result := map[string]any{}
	for k, v := range object(value) {
		result[k] = v
	}
	return result
}
func anomalyKey(row map[string]any) string {
	// Match the browser's stable identity encoding without HTML escaping.
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode([]any{row["observation_date_utc"], row["path_id"], row["probe_id"], row["target"], row["target_country"]})
	digest := sha256.Sum256([]byte(strings.TrimSuffix(b.String(), "\n")))
	return hex.EncodeToString(digest[:])[:24]
}
func (s *Server) analysisRows(key string) ([]any, string, error) {
	path, value, err := s.latestReport(datePattern)
	if err != nil {
		return nil, "", err
	}
	return list(object(value)[key]), strings.TrimSuffix(filepath.Base(path), ".json"), nil
}
func (s *Server) pathRows(key string) ([]any, error) {
	value, err := readJSONFile(filepath.Join(s.dataDir, "analysis", "path-analysis.json"))
	if err != nil {
		return nil, err
	}
	return list(object(value)[key]), nil
}
func (s *Server) exitRows() ([]any, error) {
	value, err := readJSONFile(filepath.Join(s.dataDir, "analysis", "exit-networks.json"))
	if err != nil {
		return nil, err
	}
	return list(object(value)["probe_days"]), nil
}
func (s *Server) resourceList(w http.ResponseWriter, r *http.Request, kind string, items []any, dateField, snapshot string, sources []string, summary map[string]any) {
	page, status, err := paginate(r, items, dateField)
	if err != nil {
		writeAPIError(w, r, status, err.Code, err.Message)
		return
	}
	data := resourceData(kind, list(page["items"]), summary)
	data["pagination"] = page["pagination"]
	data["filters"] = page["filters"]
	writeJSON(w, r, 200, envelope{Data: data, SnapshotID: snapshot, Sources: sources})
}
func (s *Server) mapPaths(w http.ResponseWriter, r *http.Request) {
	items, err := s.pathRows("trace_evidence")
	if err != nil {
		unavailableResource(w, r)
		return
	}
	grouped := map[string]map[string]any{}
	for _, v := range items {
		row := object(v)
		id := stringValue(row["path_id"])
		if id == "" {
			continue
		}
		current := grouped[id]
		if current == nil {
			current = map[string]any{"path_id": id, "trace_count": 0}
			grouped[id] = current
		}
		current["trace_count"] = current["trace_count"].(int) + 1
		stamp, ok := observationInstant(stringValue(row["timestamp_utc"]))
		previous, has := observationInstant(stringValue(current["timestamp_utc"]))
		if ok && (!has || stamp.After(previous)) {
			current["timestamp_utc"] = row["timestamp_utc"]
			current["latest_trace"] = row
		}
	}
	paths := []any{}
	for _, row := range grouped {
		paths = append(paths, row)
	}
	sort.Slice(paths, func(i, j int) bool {
		return stringValue(object(paths[i])["path_id"]) < stringValue(object(paths[j])["path_id"])
	})
	s.resourceList(w, r, "map/paths", paths, "timestamp_utc", "path-analysis", []string{"RIPE Atlas"}, map[string]any{"geography": "Observed hop signatures only; coordinates are available only when supplied by source metadata."})
}
func (s *Server) mapAnomalies(w http.ResponseWriter, r *http.Request) {
	items, snapshot, err := s.analysisRows("anomalies")
	if err != nil {
		unavailableResource(w, r)
		return
	}
	out := make([]any, 0, len(items))
	for _, v := range items {
		row := copyObject(v)
		row["id"] = anomalyKey(row)
		out = append(out, row)
	}
	s.resourceList(w, r, "map/anomalies", out, "observation_date_utc", snapshot, []string{"GeoCables"}, map[string]any{"geography": "Source country metadata; no probe coordinates are inferred."})
}
func (s *Server) anomalyDetail(w http.ResponseWriter, r *http.Request) {
	items, snapshot, err := s.analysisRows("anomalies")
	if err != nil {
		unavailableResource(w, r)
		return
	}
	for _, v := range items {
		row := object(v)
		if anomalyKey(row) == r.PathValue("id") {
			s.resource(w, r, "anomaly", []any{row}, snapshot, []string{"GeoCables"}, nil)
			return
		}
	}
	missingResource(w, r)
}
func (s *Server) incidentDetail(w http.ResponseWriter, r *http.Request) {
	items, snapshot, err := s.analysisRows("incidents")
	if err != nil {
		unavailableResource(w, r)
		return
	}
	for _, v := range items {
		row := object(v)
		if stringValue(row["incident_id"]) != r.PathValue("id") {
			continue
		}
		part := r.PathValue("part")
		selected := []any{row}
		switch part {
		case "":
		case "evidence":
			selected = list(row["paths"])
		case "recovery":
			selected = []any{map[string]any{"recovery_status": row["recovery_status"], "recovery_start_utc": row["recovery_start_utc"], "recovery_end_utc": row["recovery_end_utc"], "recovery_median_rtt_ms": row["recovery_median_rtt_ms"], "state_history": row["state_history"]}}
		case "history":
			selected = list(row["state_history"])
		default:
			missingResource(w, r)
			return
		}
		if part == "evidence" || part == "history" {
			field := "date_utc"
			if part == "evidence" {
				field = "candidate_start_utc"
			}
			s.resourceList(w, r, "incident/"+part, selected, field, snapshot, []string{"GeoCables"}, nil)
		} else {
			s.resource(w, r, "incident/"+part, selected, snapshot, []string{"GeoCables"}, nil)
		}
		return
	}
	missingResource(w, r)
}
func (s *Server) pathDetail(w http.ResponseWriter, r *http.Request) {
	id, part := r.PathValue("id"), r.PathValue("part")
	traces, err := s.pathRows("trace_evidence")
	if err != nil {
		unavailableResource(w, r)
		return
	}
	changes, err := s.pathRows("path_changes")
	if err != nil {
		unavailableResource(w, r)
		return
	}
	matched, changed := []any{}, []any{}
	for _, v := range traces {
		if stringValue(object(v)["path_id"]) == id {
			matched = append(matched, v)
		}
	}
	for _, v := range changes {
		if stringValue(object(v)["path_id"]) == id {
			changed = append(changed, v)
		}
	}
	if len(matched)+len(changed) == 0 {
		missingResource(w, r)
		return
	}
	switch part {
	case "":
		s.resource(w, r, "path", []any{map[string]any{"path_id": id, "trace_count": len(matched), "change_count": len(changed)}}, "path-analysis", []string{"RIPE Atlas"}, nil)
	case "traceroutes":
		raw, err := s.rawPathTraces(id)
		if err != nil {
			unavailableResource(w, r)
			return
		}
		s.resourceList(w, r, "path/traceroutes", raw, "timestamp_utc", "path-analysis", []string{"RIPE Atlas"}, map[string]any{"path_id": id})
	case "traces", "history", "topology":
		s.resourceList(w, r, "path/"+part, matched, "timestamp_utc", "path-analysis", []string{"RIPE Atlas"}, map[string]any{"path_id": id})
	case "changes":
		s.resourceList(w, r, "path/changes", changed, "after_timestamp_utc", "path-analysis", []string{"RIPE Atlas"}, map[string]any{"path_id": id})
	default:
		missingResource(w, r)
	}
}
func (s *Server) regionDetail(w http.ResponseWriter, r *http.Request) {
	code, part := r.PathValue("code"), r.PathValue("part")
	if len(code) != 2 || !isCountryCode(code) || strings.ToUpper(code) != code {
		writeError(w, r, 400, "invalid_country", "Country must be an uppercase two-letter code.")
		return
	}
	if part == "latency" {
		s.latencyAggregate(w, r, "region/latency", code, "")
		return
	}
	if part == "anomalies" || part == "incidents" {
		items, snapshot, err := s.analysisRows(part)
		if err != nil {
			unavailableResource(w, r)
			return
		}
		filtered := []any{}
		field := "observation_date_utc"
		if part == "incidents" {
			field = "candidate_start_utc"
		}
		_, observations, readErr := s.readLatencyRows()
		if readErr != nil {
			unavailableResource(w, r)
			return
		}
		countries := map[string]string{}
		for _, row := range observations {
			countries[row.ProbeID] = row.ProbeCountry
		}
		for _, v := range items {
			row := object(v)
			country := stringValue(row["source_country"])
			if country == "" {
				country = countries[stringValue(row["probe_id"])]
			}
			if country == code {
				filtered = append(filtered, v)
			}
		}
		s.resourceList(w, r, "region/"+part, filtered, field, snapshot, []string{"GeoCables"}, map[string]any{"source_country": code})
		return
	}
	if part != "" && part != "coverage" {
		missingResource(w, r)
		return
	}
	path, value, err := s.latestReport(coveragePattern)
	if err != nil {
		unavailableResource(w, r)
		return
	}
	for _, v := range list(object(value)["probe_country_coverage"]) {
		if stringValue(object(v)["country_code"]) == code {
			s.resource(w, r, "region/"+part, []any{v}, filepath.Base(path), []string{"GeoCables"}, nil)
			return
		}
	}
	missingResource(w, r)
}
func (s *Server) probeDetail(w http.ResponseWriter, r *http.Request) {
	id, part := r.PathValue("id"), r.PathValue("part")
	atlas := strings.HasPrefix(id, "ripe-atlas:")
	if atlas {
		id = strings.TrimPrefix(id, "ripe-atlas:")
	}
	if atlas && part == "exit-networks" {
		missingResource(w, r)
		return
	}
	if atlas && part == "latency" {
		s.atlasProbeLatency(w, r, id)
		return
	}
	if part == "latency" {
		s.latencyAggregate(w, r, "probe/latency", "", id)
		return
	}
	if part == "exit-networks" {
		items, err := s.exitRows()
		if err != nil {
			unavailableResource(w, r)
			return
		}
		filtered := []any{}
		for _, v := range items {
			if stringValue(object(v)["probe_id"]) == id {
				filtered = append(filtered, v)
			}
		}
		s.resourceList(w, r, "probe/exit-networks", filtered, "date", "exit-networks", []string{"GeoCables"}, map[string]any{"probe_id": id})
		return
	}
	if part == "paths" {
		items, err := s.pathRows("trace_evidence")
		if err != nil {
			unavailableResource(w, r)
			return
		}
		filtered := []any{}
		for _, v := range items {
			parts := strings.Split(stringValue(object(v)["path_id"]), "|")
			if len(parts) > 2 && parts[0] == "ripe-atlas" && parts[2] == id {
				filtered = append(filtered, v)
			}
		}
		s.resourceList(w, r, "probe/paths", filtered, "timestamp_utc", "path-analysis", []string{"RIPE Atlas"}, map[string]any{"probe_id": id})
		return
	}
	if part != "" {
		missingResource(w, r)
		return
	}
	if atlas {
		traces, traceErr := s.pathRows("trace_evidence")
		for _, v := range traces {
			parts := strings.Split(stringValue(object(v)["path_id"]), "|")
			if len(parts) > 2 && parts[0] == "ripe-atlas" && parts[2] == id {
				s.resource(w, r, "probe", []any{map[string]any{"probe_id": id, "source": "RIPE Atlas", "country": nil}}, "path-analysis", []string{"RIPE Atlas"}, nil)
				return
			}
		}
		pingPath, pings, pingErr := s.latestJSONLines("normalized", regexp.MustCompile(`^ripe-ping-.+\.jsonl$`))
		for _, v := range pings {
			row := object(v)
			if fmt.Sprint(row["probe_id"]) == id {
				s.resource(w, r, "probe", []any{map[string]any{"probe_id": id, "source": "RIPE Atlas", "country": row["probe_country"]}}, filepath.Base(pingPath), []string{"RIPE Atlas"}, nil)
				return
			}
		}
		if traceErr != nil && pingErr != nil {
			unavailableResource(w, r)
			return
		}
		missingResource(w, r)
		return
	}
	_, rows, err := s.readLatencyRows()
	if err != nil {
		unavailableResource(w, r)
		return
	}
	for _, row := range rows {
		if row.ProbeID == id {
			s.resource(w, r, "probe", []any{map[string]any{"probe_id": id, "country": row.ProbeCountry}}, "", []string{"GeoCables"}, nil)
			return
		}
	}
	missingResource(w, r)
}
func (s *Server) asnDetail(w http.ResponseWriter, r *http.Request) {
	asn, err := strconv.ParseUint(r.PathValue("asn"), 10, 32)
	if err != nil || asn == 0 {
		writeError(w, r, 400, "invalid_asn", "ASN must be a positive 32-bit integer.")
		return
	}
	items, err := s.exitRows()
	if err != nil {
		unavailableResource(w, r)
		return
	}
	result := []any{}
	for _, v := range items {
		row := object(v)
		for _, n := range list(object(row["composition"])["networks"]) {
			if object(n)["asn"] == float64(asn) {
				result = append(result, map[string]any{"date": row["date"], "country": row["country"], "probe_id": row["probe_id"], "network": n})
			}
		}
	}
	if len(result) == 0 {
		missingResource(w, r)
		return
	}
	s.resourceList(w, r, "asn", result, "date", "exit-networks", []string{"GeoCables"}, map[string]any{"asn": asn, "basis": "Observed traces at measurement points"})
}

var coveragePattern = regexp.MustCompile(`^duckdb-coverage-\d{8}\.json$`)

func (s *Server) latencyAggregate(w http.ResponseWriter, r *http.Request, kind, region, probe string) {
	path, rows, err := s.readLatencyRows()
	if err != nil {
		unavailableResource(w, r)
		return
	}
	var latest time.Time
	for _, row := range rows {
		if d, ok := observationDate(row.Date); ok && d.After(latest) {
			latest = d
		}
	}
	start, stop, e := boundedRange(r.URL.Query(), latest)
	if e != nil {
		writeAPIError(w, r, 400, e.Code, e.Message)
		return
	}
	metric := r.URL.Query().Get("metric")
	if metric == "" {
		metric = "median"
	}
	if metric != "median" && metric != "p90" && metric != "minimum" && metric != "hops" {
		writeError(w, r, 400, "invalid_metric", "metric must be median, p90, minimum, or hops.")
		return
	}
	type group struct {
		values  []float64
		missing int
	}
	groups := map[string]*group{}
	for _, row := range rows {
		date, ok := observationDate(row.Date)
		if !ok || (!start.IsZero() && date.Before(start)) || (!stop.IsZero() && date.After(stop)) || (region != "" && row.ProbeCountry != region) || (probe != "" && row.ProbeID != probe) {
			continue
		}
		key := row.ProbeCountry + "|" + row.TargetCountry
		if kind == "latency/distribution" {
			key = "all"
		}
		if kind == "region/latency" || kind == "probe/latency" {
			key = row.Date
		}
		g := groups[key]
		if g == nil {
			g = &group{}
			groups[key] = g
		}
		value := row.Median
		switch metric {
		case "p90":
			value = row.P90
		case "minimum":
			value = row.Minimum
		case "hops":
			value = row.Hops
		}
		if value == nil {
			g.missing++
		} else {
			g.values = append(g.values, *value)
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	items := []any{}
	for _, key := range keys {
		g := groups[key]
		sort.Float64s(g.values)
		var med, p10, p90 any
		if len(g.values) > 0 {
			med = medianOf(g.values)
			p10 = g.values[int(float64(len(g.values)-1)*.1)]
			p90 = g.values[int(float64(len(g.values)-1)*.9)]
		}
		item := map[string]any{"key": key, "observed_rows": len(g.values), "missing_rows": g.missing, "median": med, "p10": p10, "p90": p90}
		if kind == "latency/matrix" {
			parts := strings.SplitN(key, "|", 2)
			item["probe_country"] = parts[0]
			item["target_country"] = parts[1]
		}
		if kind == "region/latency" || kind == "probe/latency" {
			item["date_utc"] = key
		}
		items = append(items, item)
	}
	s.resource(w, r, kind, items, strings.TrimSuffix(filepath.Base(path), ".csv"), []string{"GeoCables"}, map[string]any{"metric": metric, "date_from": dateString(start), "date_to": dateString(stop), "basis": "Published daily path aggregates; quantiles use sorted observed rows."})
}
func (s *Server) compareDetail(w http.ResponseWriter, r *http.Request, kind, key string) {
	value, err := readJSONFile(filepath.Join(s.dataDir, "analysis", "cross-source-comparison.json"))
	if err != nil {
		unavailableResource(w, r)
		return
	}
	items := list(object(value)[key])
	field := "date_utc"
	if key == "day_over_day_direction_checks" {
		field = "to_date_utc"
	}
	s.resourceList(w, r, kind, items, field, "cross-source-comparison", []string{"GeoCables", "RIPE Atlas"}, map[string]any{"basis": "Country/day cohorts are not paired by probe or destination."})
}
func (s *Server) replay(w http.ResponseWriter, r *http.Request) {
	anomalies, snapshot, err := s.analysisRows("anomalies")
	if err != nil {
		unavailableResource(w, r)
		return
	}
	incidents, _, _ := s.analysisRows("incidents")
	items := []any{}
	for _, v := range anomalies {
		row := object(v)
		items = append(items, map[string]any{"date_utc": row["observation_date_utc"], "kind": "anomaly", "id": anomalyKey(row), "evidence": row})
	}
	for _, v := range incidents {
		row := object(v)
		items = append(items, map[string]any{"date_utc": row["candidate_start_utc"], "kind": "incident", "id": row["incident_id"], "evidence": row})
	}
	missing := []string{}
	changes, pathErr := s.pathRows("path_changes")
	if pathErr != nil {
		missing = append(missing, "RIPE Atlas path changes")
	} else {
		for _, v := range changes {
			row := object(v)
			items = append(items, map[string]any{"date_utc": row["after_timestamp_utc"], "kind": "path_change", "id": row["path_id"], "evidence": row})
		}
	}
	eventPath, events, eventErr := s.latestJSONLines("normalized", regexp.MustCompile(`^geocables-route-events-.+\.jsonl$`))
	if eventErr != nil {
		missing = append(missing, "GeoCables route events")
	} else {
		for _, v := range events {
			row := object(v)
			items = append(items, map[string]any{"date_utc": row["detected_at_utc"], "kind": "upstream_route_event", "evidence": row})
		}
	}
	sources := map[string]any{"latency_analysis": snapshot}
	if pathErr == nil {
		sources["path_analysis"] = "path-analysis"
	}
	if eventErr == nil {
		sources["route_events"] = filepath.Base(eventPath)
	}
	s.resourceList(w, r, "replay", items, "date_utc", snapshot, []string{"GeoCables", "RIPE Atlas"}, map[string]any{"basis": "Candidate, incident, path change and upstream event dates. Sources remain distinct.", "unavailable_sources": missing, "snapshots": sources})
}
func (s *Server) exports(w http.ResponseWriter, r *http.Request) {
	kind, format := r.URL.Query().Get("resource"), r.URL.Query().Get("format")
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		writeError(w, r, 400, "invalid_format", "format must be json or csv.")
		return
	}
	var items []any
	var snapshot string
	var err error
	switch kind {
	case "anomalies", "incidents":
		items, snapshot, err = s.analysisRows(kind)
	case "path_changes":
		items, err = s.pathRows("path_changes")
		snapshot = "path-analysis"
	case "exit_networks":
		items, err = s.exitRows()
		snapshot = "exit-networks"
	default:
		writeError(w, r, 400, "invalid_resource", "resource must be anomalies, incidents, path_changes, or exit_networks.")
		return
	}
	if err != nil {
		unavailableResource(w, r)
		return
	}
	field := map[string]string{"anomalies": "observation_date_utc", "incidents": "candidate_start_utc", "path_changes": "after_timestamp_utc", "exit_networks": "date"}[kind]
	page, status, e := paginate(r, items, field)
	if e != nil {
		writeAPIError(w, r, status, e.Code, e.Message)
		return
	}
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Disposition", "attachment; filename="+kind+".csv")
		w.Header().Set("X-Snapshot-ID", snapshot)
		if cursor, ok := object(page["pagination"])["next_cursor"].(string); ok {
			w.Header().Set("X-Next-Cursor", cursor)
		}
		writer := csv.NewWriter(w)
		_ = writer.Write([]string{"snapshot_id", "date_utc", "evidence_json"})
		for _, v := range list(page["items"]) {
			b, _ := json.Marshal(v)
			_ = writer.Write([]string{snapshot, stringValue(object(v)[field]), string(b)})
		}
		writer.Flush()
		return
	}
	data := resourceData("exports/"+kind, list(page["items"]), map[string]any{"format": format})
	data["pagination"] = page["pagination"]
	data["filters"] = page["filters"]
	sources := []string{"GeoCables"}
	if kind == "path_changes" {
		sources = []string{"RIPE Atlas"}
	}
	writeJSON(w, r, 200, envelope{Data: data, SnapshotID: snapshot, Sources: sources})
}

func (s *Server) regions(w http.ResponseWriter, r *http.Request) {
	path, value, err := s.latestReport(coveragePattern)
	if err != nil {
		unavailableResource(w, r)
		return
	}
	s.staticResourcePage(w, r, "regions", list(object(value)["probe_country_coverage"]), filepath.Base(path), []string{"GeoCables"}, map[string]any{"basis": "Observed measurement points by source country."})
}
func (s *Server) probes(w http.ResponseWriter, r *http.Request) {
	path, rows, err := s.readLatencyRows()
	if err != nil {
		rows = nil
	}
	countries := map[string]string{}
	for _, row := range rows {
		countries[row.ProbeID] = row.ProbeCountry
	}
	ids := make([]string, 0, len(countries))
	for id := range countries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	items := []any{}
	for _, id := range ids {
		items = append(items, map[string]any{"probe_id": id, "country": countries[id], "source": "GeoCables"})
	}
	atlasAvailable := false
	seen := map[string]bool{}
	if traces, traceErr := s.pathRows("trace_evidence"); traceErr == nil {
		atlasAvailable = true
		for _, v := range traces {
			parts := strings.Split(stringValue(object(v)["path_id"]), "|")
			if len(parts) > 2 && parts[0] == "ripe-atlas" && !seen[parts[2]] {
				seen[parts[2]] = true
				items = append(items, map[string]any{"probe_id": "ripe-atlas:" + parts[2], "source": "RIPE Atlas", "country": nil})
			}
		}
	}
	if _, pings, pingErr := s.latestJSONLines("normalized", regexp.MustCompile(`^ripe-ping-.+\.jsonl$`)); pingErr == nil {
		atlasAvailable = true
		for _, v := range pings {
			row := object(v)
			id := fmt.Sprint(row["probe_id"])
			if id != "<nil>" && !seen[id] {
				seen[id] = true
				items = append(items, map[string]any{"probe_id": "ripe-atlas:" + id, "source": "RIPE Atlas", "country": row["probe_country"]})
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		return stringValue(object(items[i])["probe_id"]) < stringValue(object(items[j])["probe_id"])
	})
	if err != nil && !atlasAvailable {
		unavailableResource(w, r)
		return
	}
	snapshot := strings.TrimSuffix(filepath.Base(path), ".csv")
	if path == "" {
		snapshot = "path-analysis"
	}
	s.staticResourcePage(w, r, "probes", items, snapshot, []string{"GeoCables", "RIPE Atlas"}, map[string]any{"atlas_directory_available": atlasAvailable, "geocables_directory_available": err == nil})
}
func (s *Server) comparePaths(w http.ResponseWriter, r *http.Request) {
	left, right := r.URL.Query().Get("left"), r.URL.Query().Get("right")
	if left == "" || right == "" || len(left) > 512 || len(right) > 512 {
		writeError(w, r, 400, "invalid_paths", "Provide left and right path identifiers.")
		return
	}
	traces, err := s.pathRows("trace_evidence")
	if err != nil {
		unavailableResource(w, r)
		return
	}
	a, b := []any{}, []any{}
	for _, v := range traces {
		id := stringValue(object(v)["path_id"])
		if id == left {
			a = append(a, v)
		}
		if id == right {
			b = append(b, v)
		}
	}
	if len(a) == 0 || len(b) == 0 {
		missingResource(w, r)
		return
	}
	latest := func(traces []any) map[string]any {
		var result map[string]any
		var stamp time.Time
		for _, v := range traces {
			row := object(v)
			t, ok := observationInstant(stringValue(row["timestamp_utc"]))
			if ok && (result == nil || t.After(stamp)) {
				result = row
				stamp = t
			}
		}
		return result
	}
	leftTrace, rightTrace := latest(a), latest(b)
	equal := map[string]any{}
	for _, key := range []string{"asn_signature", "hop_position_signature", "geographic_signature"} {
		l, rr := stringValue(object(leftTrace[key])["sha256"]), stringValue(object(rightTrace[key])["sha256"])
		if l == "" || rr == "" {
			equal[key] = nil
		} else {
			equal[key] = l == rr
		}
	}
	s.resource(w, r, "paths/compare", []any{
		map[string]any{"path_id": left, "trace_count": len(a), "latest_trace": leftTrace},
		map[string]any{"path_id": right, "trace_count": len(b), "latest_trace": rightTrace},
	}, "path-analysis", []string{"RIPE Atlas"}, map[string]any{"latest_signature_equality": equal, "basis": "Latest observed signatures; equality does not establish identical physical routes."})
}

// Validate the query surface for resource routes before accessing artifacts.
func validateResourceRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contracts.ResponseContract(r.URL.EscapedPath(), 200) != "ApiResource" {
			next.ServeHTTP(w, r)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		allowed := map[string]bool{}
		paged := path == "map/paths" || path == "map/anomalies" || path == "replay" || path == "exports" ||
			strings.HasPrefix(path, "paths/") && (strings.HasSuffix(path, "/history") || strings.HasSuffix(path, "/traceroutes") || strings.HasSuffix(path, "/traces") || strings.HasSuffix(path, "/changes") || strings.HasSuffix(path, "/topology")) ||
			strings.HasPrefix(path, "incidents/") && (strings.HasSuffix(path, "/evidence") || strings.HasSuffix(path, "/history")) ||
			strings.HasPrefix(path, "probes/") && (strings.HasSuffix(path, "/paths") || strings.HasSuffix(path, "/exit-networks")) ||
			strings.HasPrefix(path, "regions/") && (strings.HasSuffix(path, "/anomalies") || strings.HasSuffix(path, "/incidents")) ||
			strings.HasPrefix(path, "asns/") || path == "compare/agreement" || path == "compare/matches" || path == "regions" || path == "probes"
		if paged {
			for _, key := range []string{"limit", "cursor", "sort", "date_from", "date_to"} {
				allowed[key] = true
			}
		}
		if paged && path != "regions" && path != "probes" {
			for _, key := range []string{"probe_id", "target_country", "target", "classification", "state"} {
				allowed[key] = true
			}
		}
		if strings.HasPrefix(path, "latency/") || strings.HasSuffix(path, "/latency") {
			for _, key := range []string{"date_from", "date_to", "metric"} {
				allowed[key] = true
			}
		}
		if path == "exports" {
			allowed["resource"] = true
			allowed["format"] = true
		}
		if path == "paths/compare" {
			allowed["left"] = true
			allowed["right"] = true
		}
		for key, values := range r.URL.Query() {
			if !allowed[key] || len(values) != 1 || len(values[0]) > 512 {
				writeError(w, r, 400, "invalid_query", "Unknown, repeated, or oversized query parameter.")
				return
			}
		}
		q := r.URL.Query()
		if raw := q.Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 100 {
				writeError(w, r, 400, "invalid_limit", "limit must be an integer from 1 to 100")
				return
			}
		}
		if sort := q.Get("sort"); sort != "" && sort != "date_asc" && sort != "date_desc" {
			writeError(w, r, 400, "invalid_sort", "sort must be date_asc or date_desc")
			return
		}
		if _, _, err := boundedRange(q, time.Time{}); err != nil {
			writeAPIError(w, r, 400, err.Code, err.Message)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) staticResourcePage(w http.ResponseWriter, r *http.Request, kind string, items []any, snapshot string, sources []string, summary map[string]any) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, _ = strconv.Atoi(raw)
	}
	if r.URL.Query().Has("date_from") || r.URL.Query().Has("date_to") || r.URL.Query().Has("sort") {
		writeError(w, r, 400, "invalid_query", "Date and sort parameters do not apply to this directory.")
		return
	}
	page, next, err := cursorPage(items, limit, r.URL.Query().Get("cursor"), cursorScope(r))
	if err != nil {
		writeAPIError(w, r, 400, err.Code, err.Message)
		return
	}
	data := resourceData(kind, page, summary)
	data["pagination"] = map[string]any{"limit": limit, "total": len(items), "next_cursor": next}
	writeJSON(w, r, 200, envelope{Data: data, SnapshotID: snapshot, Sources: sources})
}

func (s *Server) rawPathTraces(id string) ([]any, error) {
	value, err := readJSONFile(filepath.Join(s.dataDir, "analysis", "path-analysis.json"))
	if err != nil {
		return nil, err
	}
	name := stringValue(object(value)["source_file"])
	if filepath.Base(name) != name || !regexp.MustCompile(`^ripe-traceroute-.+\.jsonl$`).MatchString(name) {
		return nil, os.ErrNotExist
	}
	_, rows, err := s.latestJSONLines("normalized", regexp.MustCompile("^"+regexp.QuoteMeta(name)+"$"))
	if err != nil {
		return nil, err
	}
	result := []any{}
	for _, v := range rows {
		row := object(v)
		field := func(key string) string {
			x := row[key]
			if x == nil || x == "" {
				return "unknown"
			}
			return fmt.Sprint(x)
		}
		path := fmt.Sprintf("ripe-atlas|%s|%s|%s|%s|%s|%s", field("measurement_id"), field("probe_id"), field("address_family"), field("protocol"), field("destination_ip"), field("target"))
		if path == id {
			result = append(result, v)
		}
	}
	return result, nil
}

func (s *Server) atlasProbeLatency(w http.ResponseWriter, r *http.Request, id string) {
	pingPath, rows, err := s.latestJSONLines("normalized", regexp.MustCompile(`^ripe-ping-.+\.jsonl$`))
	if err != nil {
		unavailableResource(w, r)
		return
	}
	metric := r.URL.Query().Get("metric")
	if metric == "" {
		metric = "median"
	}
	if metric != "median" && metric != "p90" && metric != "minimum" {
		writeError(w, r, 400, "invalid_metric", "Atlas ping metrics must be median, p90, or minimum.")
		return
	}
	var latest time.Time
	for _, v := range rows {
		row := object(v)
		if fmt.Sprint(row["probe_id"]) != id {
			continue
		}
		if t, ok := observationInstant(stringValue(row["timestamp_utc"])); ok && t.After(latest) {
			latest = t
		}
	}
	start, stop, e := boundedRange(r.URL.Query(), latest)
	if e != nil {
		writeAPIError(w, r, 400, e.Code, e.Message)
		return
	}
	groups := map[string][]float64{}
	for _, v := range rows {
		row := object(v)
		if fmt.Sprint(row["probe_id"]) != id {
			continue
		}
		day, ok := observationDate(stringValue(row["timestamp_utc"]))
		if !ok || (!start.IsZero() && day.Before(start)) || (!stop.IsZero() && day.After(stop)) {
			continue
		}
		key := dateString(day) + "|" + stringValue(row["target"])
		if _, ok := groups[key]; !ok {
			groups[key] = []float64{}
		}
		for _, value := range list(row["rtt_ms"]) {
			if n, ok := value.(float64); ok && n >= 0 {
				groups[key] = append(groups[key], n)
			}
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	items := []any{}
	for _, key := range keys {
		values := groups[key]
		sort.Float64s(values)
		var result any
		if len(values) > 0 {
			switch metric {
			case "median":
				result = medianOf(values)
			case "minimum":
				result = values[0]
			case "p90":
				result = values[int(float64(len(values)-1)*.9)]
			}
		}
		parts := strings.SplitN(key, "|", 2)
		items = append(items, map[string]any{"date_utc": parts[0], "target": parts[1], "value": result, "samples": len(values)})
	}
	s.resource(w, r, "probe/latency", items, filepath.Base(pingPath), []string{"RIPE Atlas"}, map[string]any{"metric": metric, "basis": "Observed ping RTT samples in the latest normalized ping snapshot.", "date_from": dateString(start), "date_to": dateString(stop)})
}
