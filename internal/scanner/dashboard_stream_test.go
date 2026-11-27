package scanner

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDashboardEventHubScopesAndCoalescesUpdates(t *testing.T) {
	hub := newDashboardEventHub()
	first, unsubscribeFirst := hub.subscribe("event-1")
	defer unsubscribeFirst()
	second, unsubscribeSecond := hub.subscribe("event-2")
	defer unsubscribeSecond()

	hub.publish("event-1")
	hub.publish("event-1")

	select {
	case <-first:
	default:
		t.Fatal("expected update for subscribed event")
	}
	select {
	case <-first:
		t.Fatal("expected duplicate updates to coalesce")
	default:
	}
	select {
	case <-second:
		t.Fatal("received update for a different event")
	default:
	}
}

func TestScannerDashboardStreamRequiresEventAccess(t *testing.T) {
	f := setup(t)
	f.event(t, "ev_stream_auth", "org1")

	rec := f.do(t, http.MethodGet, "/api/scanner/dashboard/stream?eventId=ev_stream_auth", nil, f.other)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want %d: %s", rec.Code, http.StatusForbidden, rec.Body)
	}
}

func TestScannerDashboardStreamPublishesCommittedGateIn(t *testing.T) {
	f := setup(t)
	f.event(t, "ev_stream_gate", "org1")
	f.ticket(t, "tt_stream_gate", "ev_stream_gate", 50000, 10, 1, 0)
	f.order(t, "ord_stream_gate", "ev_stream_gate", "buyer", "paid", "tt_stream_gate", 50000, 1, "2026-11-19 10:00:00")
	f.Exec(t, `insert into event_session(id, event_id, name, starts_at, ends_at, status, allow_reentry, quota_limit, current_inside, unique_entered, created_at)
		values('ses_stream_gate', 'ev_stream_gate', 'Stream Gate', now() - interval '1 hour', now() + interval '5 hours', 'open', true, 1000, 0, 0, now())`)
	f.Exec(t, `insert into physical_batch(id, event_id, request_id, payload_hash, name, access_type, quantity, generated_by, generated_at)
		values('pb_stream_gate', 'ev_stream_gate', 'req-pb-stream', 'hash-pb-stream', 'Stream Batch', 'DAY_1', 1, 'owner', now())`)
	f.Exec(t, `insert into physical_ticket(id, batch_id, event_id, serial_number, code, access_type, validity_status, assignment_status, created_at)
		values('pt_stream_gate', 'pb_stream_gate', 'ev_stream_gate', '0001', 'WR-STREAM-01', 'DAY_1', 'ACTIVE', 'ASSIGNED', now())`)

	server := httptest.NewServer(f.Router)
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/scanner/dashboard/stream?eventId=ev_stream_gate", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = f.App.Host
	req.AddCookie(f.owner)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("content type %q, want text/event-stream", got)
	}
	reader := bufio.NewReader(resp.Body)
	connected, err := readSSEBlock(reader, time.Second)
	if err != nil || connected != ": connected\n\n" {
		t.Fatalf("initial stream block %q, err %v", connected, err)
	}

	gateResult := f.do(t, http.MethodPost, "/api/scanner/gate-in", map[string]any{
		"requestId": "req-stream-gate-in",
		"code":      "WR-STREAM-01",
		"eventId":   "ev_stream_gate",
		"sessionId": "ses_stream_gate",
	}, f.owner)
	expect(t, gateResult, http.StatusOK, "")

	update, err := readSSEBlock(reader, time.Second)
	if err != nil || update != "event: dashboard.updated\ndata: {}\n\n" {
		t.Fatalf("dashboard update %q, err %v", update, err)
	}
}

func readSSEBlock(reader *bufio.Reader, timeout time.Duration) (string, error) {
	type result struct {
		block string
		err   error
	}
	done := make(chan result, 1)
	go func() {
		var block strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				done <- result{err: err}
				return
			}
			block.WriteString(line)
			if line == "\n" {
				done <- result{block: block.String()}
				return
			}
		}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case got := <-done:
		return got.block, got.err
	case <-timer.C:
		return "", errors.New("timed out waiting for SSE block")
	}
}
