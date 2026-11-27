package scanner

import (
	"net/http"
	"strconv"
	"strings"
)

const (
	defaultScannerPageSize = 50
	maxScannerPageSize     = 100
)

func scannerPage(r *http.Request) (limit, offset int) {
	limit = defaultScannerPageSize
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > maxScannerPageSize {
		limit = maxScannerPageSize
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			offset = parsed
		}
	}
	return limit, offset
}
