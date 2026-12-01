package scanner

import (
	"strings"
	"testing"
)

func TestMaskActivityTicketReference(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{name: "empty", code: "", want: ""},
		{name: "short code", code: "ABCD", want: "••••"},
		{name: "long code", code: "TICKET-ABC1234", want: "••••1234"},
		{name: "trims whitespace", code: "  CODE-9876  ", want: "••••9876"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := maskActivityTicketReference(tt.code); got != tt.want {
				t.Fatalf("maskActivityTicketReference(%q) = %q, want %q", tt.code, got, tt.want)
			}
		})
	}
}

func TestScannerRecentActivityReturnsSuccessfulActionsForAuthorizedEvent(t *testing.T) {
	f := setup(t)
	f.event(t, "ev_activity", "org1")
	f.event(t, "ev_activity_other", "org2")
	f.Exec(t, `insert into scan_ledger(request_id, payload_hash, event_id, actor_id, action, result_code, response_payload, created_at) values
		('activity-in', 'hash-in', 'ev_activity', 'owner', 'GATE_IN', 'GATE_IN_OK', '{"message":"Gate masuk berhasil"}', '2026-11-25 10:00:00'),
		('activity-out', 'hash-out', 'ev_activity', 'adm', 'GATE_OUT', 'GATE_OUT_OK', '{"message":"Gate keluar berhasil"}', '2026-11-25 10:01:00'),
		('activity-rejected', 'hash-rejected', 'ev_activity', 'owner', 'GATE_IN', 'GATE_IN_REJECTED', '{"message":"Ditolak"}', '2026-11-25 10:02:00'),
		('activity-other', 'hash-other', 'ev_activity_other', 'other', 'REDEEM', 'REDEEM_OK', '{"message":"Penukaran berhasil"}', '2026-11-25 10:03:00')`)

	t.Run("returns only successful actions in newest-first order", func(t *testing.T) {
		rec := f.do(t, "GET", "/api/scanner/recent-activity?eventId=ev_activity", nil, f.owner)
		expect(t, rec, 200, "")
		activities := decode(t, rec)["activities"].([]any)
		if len(activities) != 2 {
			t.Fatalf("expected 2 successful activities, got %+v", activities)
		}
		first := activities[0].(map[string]any)
		second := activities[1].(map[string]any)
		if first["id"] != "2" || first["action"] != "GATE_OUT" || first["actorName"] != "adm" {
			t.Fatalf("unexpected newest activity: %+v", first)
		}
		if second["id"] != "1" || second["action"] != "GATE_IN" || second["message"] != "Gate masuk berhasil" {
			t.Fatalf("unexpected earlier activity: %+v", second)
		}
	})

	t.Run("rejects activity access for another organization", func(t *testing.T) {
		rec := f.do(t, "GET", "/api/scanner/recent-activity?eventId=ev_activity", nil, f.other)
		expect(t, rec, 403, "")
	})

	t.Run("requires a specific event", func(t *testing.T) {
		rec := f.do(t, "GET", "/api/scanner/recent-activity?eventId=all", nil, f.owner)
		expect(t, rec, 400, "")
	})
}

func TestScannerRecentActivityReturnsMaskedReferencesAndBatchCounts(t *testing.T) {
	f := setup(t)
	f.event(t, "ev_activity_details", "org1")
	f.Exec(t, `insert into scan_ledger(request_id, payload_hash, event_id, actor_id, action, result_code, response_payload, created_at) values
		('activity-detail-gate', 'hash-detail-gate', 'ev_activity_details', 'owner', 'GATE_IN', 'GATE_IN_OK', '{"message":"Gate masuk berhasil","ticketCode":"SECRET-TICKET-1234"}', '2026-11-25 10:00:00'),
		('activity-detail-redeem', 'hash-detail-redeem', 'ev_activity_details', 'owner', 'REDEEM', 'REDEEM_OK', '{"message":"Penukaran e-tiket berhasil","redeemedCount":2,"activatedTickets":["SECRET-ACTIVATED-01","SECRET-ACTIVATED-02"]}', '2026-11-25 10:01:00'),
		('activity-detail-ots', 'hash-detail-ots', 'ev_activity_details', 'owner', 'OTS', 'OTS_OK', '{"message":"Tiket OTS berhasil diaktifkan","activatedCount":3,"activatedTickets":["SECRET-OTS-01","SECRET-OTS-02","SECRET-OTS-03"]}', '2026-11-25 10:02:00'),
		('activity-detail-replace', 'hash-detail-replace', 'ev_activity_details', 'owner', 'REPLACE', 'REPLACE_OK', '{"message":"Tiket fisik berhasil diganti","oldCode":"SECRET-OLD-1234","newCode":"SECRET-NEW-5678"}', '2026-11-25 10:03:00')`)

	rec := f.do(t, "GET", "/api/scanner/recent-activity?eventId=ev_activity_details", nil, f.owner)
	expect(t, rec, 200, "")
	activities := decode(t, rec)["activities"].([]any)
	byAction := make(map[string]map[string]any, len(activities))
	for _, raw := range activities {
		item := raw.(map[string]any)
		byAction[item["action"].(string)] = item
	}

	if got := byAction["GATE_IN"]["ticketReference"]; got != "••••1234" {
		t.Fatalf("gate ticket reference %v, want masked suffix", got)
	}
	if got := byAction["REDEEM"]["affectedCount"]; got != float64(2) {
		t.Fatalf("redeem affected count %v, want 2", got)
	}
	if got := byAction["OTS"]["affectedCount"]; got != float64(3) {
		t.Fatalf("OTS affected count %v, want 3", got)
	}
	if got := byAction["REPLACE"]["oldTicketReference"]; got != "••••1234" {
		t.Fatalf("old ticket reference %v, want masked suffix", got)
	}
	if got := byAction["REPLACE"]["newTicketReference"]; got != "••••5678" {
		t.Fatalf("new ticket reference %v, want masked suffix", got)
	}

	body := string(rec.Body.Bytes())
	for _, secret := range []string{"SECRET-TICKET-1234", "SECRET-ACTIVATED-01", "SECRET-OTS-01", "SECRET-OLD-1234", "SECRET-NEW-5678"} {
		if strings.Contains(body, secret) {
			t.Fatalf("response leaked raw ticket code %q: %s", secret, body)
		}
	}
}
