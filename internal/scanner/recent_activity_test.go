package scanner

import (
	"testing"
)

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
