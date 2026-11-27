package scanner

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"hectix/backend/internal/httpx"
)

type dashboardEventHub struct {
	mu          sync.Mutex
	subscribers map[string]map[chan struct{}]struct{}
}

func newDashboardEventHub() *dashboardEventHub {
	return &dashboardEventHub{subscribers: make(map[string]map[chan struct{}]struct{})}
}

func (h *dashboardEventHub) subscribe(eventID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.subscribers[eventID] == nil {
		h.subscribers[eventID] = make(map[chan struct{}]struct{})
	}
	h.subscribers[eventID][ch] = struct{}{}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		delete(h.subscribers[eventID], ch)
		if len(h.subscribers[eventID]) == 0 {
			delete(h.subscribers, eventID)
		}
		h.mu.Unlock()
	}
}

func (h *dashboardEventHub) publish(eventID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subscribers[eventID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (h *handlers) scannerDashboardStream(w http.ResponseWriter, r *http.Request) {
	eventID := strings.TrimSpace(r.URL.Query().Get("eventId"))
	if eventID == "" || eventID == "all" {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{
			"result": "INVALID_PARAMS",
			"error":  "Pilih event untuk melihat aktivitas tercatat",
		})
		return
	}
	if _, ok := h.eventAccess(w, r, eventID); !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.Error(w, http.StatusInternalServerError, "Streaming tidak tersedia")
		return
	}

	updates, unsubscribe := h.dashboardEvents.subscribe(eventID)
	defer unsubscribe()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil {
		return
	}
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-updates:
			if _, err := fmt.Fprint(w, "event: dashboard.updated\ndata: {}\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
