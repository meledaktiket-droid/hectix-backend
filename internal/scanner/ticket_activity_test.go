package scanner

import "testing"

func TestScannerPhysicalTicketActivityCountsAndPagesSuccessfulScans(t *testing.T) {
	f := setup(t)
	f.event(t, "ev_ticket_activity", "org1")
	f.event(t, "ev_ticket_activity_other", "org2")
	f.Exec(t, `insert into event_session(id, event_id, name, starts_at, ends_at, status, allow_reentry, quota_limit, current_inside, unique_entered, created_at)
		values('ses_ticket_activity', 'ev_ticket_activity', 'Hari Pertama', now(), now() + interval '1 day', 'open', true, 100, 0, 0, now()),
		      ('ses_ticket_activity_2', 'ev_ticket_activity', 'Hari Kedua', now() + interval '1 day', now() + interval '2 days', 'open', true, 100, 0, 0, now())`)
	f.Exec(t, `insert into physical_batch(id, event_id, request_id, payload_hash, name, access_type, quantity, generated_by, generated_at)
		values('pb_ticket_activity', 'ev_ticket_activity', 'req-ticket-activity', 'hash-ticket-activity', 'Batch', 'DAY_1', 2, 'owner', now())`)
	f.Exec(t, `insert into physical_ticket(id, batch_id, event_id, serial_number, code, access_type, validity_status, assignment_status)
		values('pt_ticket_activity', 'pb_ticket_activity', 'ev_ticket_activity', '001', 'WR-ACTIVITY-001', 'DAY_1', 'ACTIVE', 'ASSIGNED'),
		      ('pt_ticket_activity_other', 'pb_ticket_activity', 'ev_ticket_activity', '002', 'WR-ACTIVITY-002', 'DAY_1', 'ACTIVE', 'ASSIGNED')`)
	f.Exec(t, `insert into scan_ledger(request_id, payload_hash, event_id, session_id, actor_id, action, target_id, result_code, response_payload, created_at) values
		('ticket-activity-in-1', 'ha1', 'ev_ticket_activity', 'ses_ticket_activity', 'owner', 'GATE_IN', 'pt_ticket_activity', 'GATE_IN_OK', '{"gateLabel":"Gate Utama"}', '2026-11-25 10:00:00'),
		('ticket-activity-out-1', 'ha2', 'ev_ticket_activity', 'ses_ticket_activity', 'adm', 'GATE_OUT', 'pt_ticket_activity', 'GATE_OUT_OK', '{"gateLabel":"Gate Timur"}', '2026-11-25 10:10:00'),
		('ticket-activity-in-2', 'ha3', 'ev_ticket_activity', 'ses_ticket_activity', 'adm', 'GATE_IN', 'pt_ticket_activity', 'GATE_IN_OK', '{"gateLabel":"Gate Selatan"}', '2026-11-25 10:20:00'),
		('ticket-activity-out-2', 'ha4', 'ev_ticket_activity', 'ses_ticket_activity', 'owner', 'GATE_OUT', 'pt_ticket_activity', 'GATE_OUT_OK', '{"gateLabel":"Gate Barat"}', '2026-11-25 10:30:00'),
		('ticket-activity-in-3', 'ha5', 'ev_ticket_activity', 'ses_ticket_activity', 'owner', 'GATE_IN', 'pt_ticket_activity', 'GATE_IN_OK', '{"gateLabel":"Gate Utama"}', '2026-11-25 10:40:00'),
		('ticket-activity-rejected', 'ha6', 'ev_ticket_activity', 'ses_ticket_activity', 'adm', 'GATE_OUT', 'pt_ticket_activity', 'GATE_OUT_REJECTED', '{"gateLabel":"Gate Utama"}', '2026-11-25 10:50:00'),
		('ticket-activity-other-ticket', 'ha7', 'ev_ticket_activity', 'ses_ticket_activity', 'adm', 'GATE_IN', 'pt_ticket_activity_other', 'GATE_IN_OK', '{"gateLabel":"Gate Utama"}', '2026-11-25 10:55:00'),
		('ticket-activity-in-session-2', 'ha8', 'ev_ticket_activity', 'ses_ticket_activity_2', 'adm', 'GATE_IN', 'pt_ticket_activity', 'GATE_IN_OK', '{"gateLabel":"Gate Sesi 2"}', '2026-11-25 10:45:00')`)

	t.Run("returns total counts and a cursor-paged successful timeline", func(t *testing.T) {
		first := f.do(t, "GET", "/api/scanner/physical-tickets/pt_ticket_activity/activity?eventId=ev_ticket_activity&limit=2", nil, f.owner)
		expect(t, first, 200, "")
		firstData := decode(t, first)
		if firstData["checkInCount"] != float64(4) || firstData["checkOutCount"] != float64(2) || firstData["hasMore"] != true {
			t.Fatalf("unexpected activity summary: %+v", firstData)
		}
		firstActivities := firstData["activities"].([]any)
		if len(firstActivities) != 2 {
			t.Fatalf("expected 2 activity rows, got %+v", firstActivities)
		}
		latest := firstActivities[0].(map[string]any)
		if latest["action"] != "GATE_IN" || latest["actorName"] != "adm" || latest["sessionName"] != "Hari Kedua" || latest["gateLabel"] != "Gate Sesi 2" {
			t.Fatalf("unexpected latest activity: %+v", latest)
		}

		cursor := firstData["nextCursor"].(string)
		second := f.do(t, "GET", "/api/scanner/physical-tickets/pt_ticket_activity/activity?eventId=ev_ticket_activity&limit=2&cursor="+cursor, nil, f.owner)
		expect(t, second, 200, "")
		secondData := decode(t, second)
		secondActivities := secondData["activities"].([]any)
		if secondData["checkInCount"] != float64(4) || secondData["checkOutCount"] != float64(2) || secondData["hasMore"] != true || len(secondActivities) != 2 {
			t.Fatalf("unexpected second page: %+v", secondData)
		}
		if firstActivities[0].(map[string]any)["id"] == secondActivities[0].(map[string]any)["id"] {
			t.Fatalf("cursor repeated an activity: first=%+v second=%+v", firstActivities, secondActivities)
		}

		thirdCursor := secondData["nextCursor"].(string)
		third := f.do(t, "GET", "/api/scanner/physical-tickets/pt_ticket_activity/activity?eventId=ev_ticket_activity&limit=2&cursor="+thirdCursor, nil, f.owner)
		expect(t, third, 200, "")
		thirdData := decode(t, third)
		thirdActivities := thirdData["activities"].([]any)
		if thirdData["checkInCount"] != float64(4) || thirdData["checkOutCount"] != float64(2) || thirdData["hasMore"] != false || len(thirdActivities) != 2 {
			t.Fatalf("unexpected third page: %+v", thirdData)
		}
		if secondActivities[1].(map[string]any)["id"] == thirdActivities[0].(map[string]any)["id"] {
			t.Fatalf("cursor repeated an activity: second=%+v third=%+v", secondActivities, thirdActivities)
		}
	})

	t.Run("requires access to the event and ticket", func(t *testing.T) {
		forbidden := f.do(t, "GET", "/api/scanner/physical-tickets/pt_ticket_activity/activity?eventId=ev_ticket_activity", nil, f.other)
		expect(t, forbidden, 403, "")

		wrongEvent := f.do(t, "GET", "/api/scanner/physical-tickets/pt_ticket_activity/activity?eventId=ev_ticket_activity_other", nil, f.other)
		expect(t, wrongEvent, 404, "")
	})

	t.Run("rejects invalid cursors", func(t *testing.T) {
		rec := f.do(t, "GET", "/api/scanner/physical-tickets/pt_ticket_activity/activity?eventId=ev_ticket_activity&cursor=not-a-cursor", nil, f.owner)
		expect(t, rec, 400, "")
	})
}
