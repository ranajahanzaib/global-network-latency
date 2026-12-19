package analyticsapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

const maxRangeDays = 365

func dateString(date time.Time) string {
	if date.IsZero() {
		return ""
	}
	return date.Format("2006-01-02")
}

// A missing bound is filled from the other bound or the latest source day.
func boundedRange(query url.Values, latest time.Time) (time.Time, time.Time, *apiError) {
	start, err := parseDate(query.Get("date_from"))
	if err != nil {
		return time.Time{}, time.Time{}, &apiError{"invalid_date_from", "date_from must use YYYY-MM-DD"}
	}
	stop, err := parseDate(query.Get("date_to"))
	if err != nil {
		return time.Time{}, time.Time{}, &apiError{"invalid_date_to", "date_to must use YYYY-MM-DD"}
	}
	if start.IsZero() && stop.IsZero() {
		stop = latest
	}
	if start.IsZero() && !stop.IsZero() {
		start = stop.AddDate(0, 0, -maxRangeDays)
	}
	if stop.IsZero() && !start.IsZero() {
		stop = start.AddDate(0, 0, maxRangeDays)
	}
	if !start.IsZero() && !stop.IsZero() && (stop.Before(start) || stop.After(start.AddDate(0, 0, maxRangeDays)) || start.Year() < 1 || stop.Year() > 9999) {
		return time.Time{}, time.Time{}, &apiError{"invalid_date_range", "date_to must not precede date_from and ranges may not exceed 366 calendar days"}
	}
	return start, stop, nil
}

func cursorScope(r *http.Request) string {
	query := r.URL.Query()
	query.Del("cursor")
	if r.URL.Path == "/api/v1/exports" {
		query.Del("format")
	}
	return r.URL.Path + "?" + query.Encode()
}

type pageCursor struct {
	Offset int    `json:"o"`
	Digest string `json:"d"`
}

// Bind cursors to the query and ordered result contents so changed snapshots cannot
// silently skip or repeat rows. Cursors are opaque navigation tokens, not credentials.
func cursorPage[T any](items []T, limit int, raw, scope string) ([]T, *string, *apiError) {
	invalid := &apiError{"invalid_cursor", "cursor is malformed or does not match this result set; restart pagination"}
	if raw == "" && len(items) <= limit {
		return items, nil, nil
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte(scope + "\n"))
	if err := json.NewEncoder(hash).Encode(items); err != nil {
		return nil, nil, invalid
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	offset := 0
	if raw != "" {
		if len(raw) > 256 {
			return nil, nil, invalid
		}
		decoded, err := base64.RawURLEncoding.DecodeString(raw)
		var cursor pageCursor
		if err != nil || json.Unmarshal(decoded, &cursor) != nil || cursor.Digest != digest || cursor.Offset < 0 || cursor.Offset >= len(items) {
			return nil, nil, invalid
		}
		offset = cursor.Offset
	}
	end := offset + min(limit, len(items)-offset)
	if end == len(items) {
		return items[offset:end], nil, nil
	}
	encoded, _ := json.Marshal(pageCursor{Offset: end, Digest: digest})
	next := base64.RawURLEncoding.EncodeToString(encoded)
	return items[offset:end], &next, nil
}
