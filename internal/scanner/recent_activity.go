package scanner

import (
	"net/http"
	"strings"

	"hectix/backend/internal/httpx"
)

type recentActivity struct {
	ID                 string     `json:"id"`
	Action             string     `json:"action"`
	ActorName          string     `json:"actorName"`
	SessionName        string     `json:"sessionName"`
	Message            string     `json:"message"`
	TicketReference    string     `json:"ticketReference,omitempty"`
	OldTicketReference string     `json:"oldTicketReference,omitempty"`
	NewTicketReference string     `json:"newTicketReference,omitempty"`
	AffectedCount      int        `json:"affectedCount,omitempty"`
	CreatedAt          httpx.Time `json:"createdAt"`
}

func maskActivityTicketReference(code string) string {
	runes := []rune(strings.TrimSpace(code))
	if len(runes) == 0 {
		return ""
	}
	if len(runes) <= 4 {
		return "••••"
	}
	return "••••" + string(runes[len(runes)-4:])
}

func (h *handlers) scannerRecentActivity(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}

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

	rows, err := h.db.Query(r.Context(), `
		select sl.id::text, sl.action,
		       coalesce(u.name, u.email, 'Petugas'),
		       coalesce(es.name, ''),
		       coalesce(sl.response_payload->>'message', 'Aktivitas berhasil dicatat'),
		       coalesce(sl.response_payload->>'ticketCode', ''),
		       coalesce(sl.response_payload->>'oldCode', ''),
		       coalesce(sl.response_payload->>'newCode', ''),
		       coalesce(case sl.action
		           when 'REDEEM' then nullif(sl.response_payload->>'redeemedCount', '')::int
		           when 'OTS' then nullif(sl.response_payload->>'activatedCount', '')::int
		           else 0
		       end, 0),
		       sl.created_at
		from scan_ledger sl
		join "user" u on u.id = sl.actor_id
		left join event_session es on es.id = sl.session_id
		where sl.event_id = $1
		  and sl.result_code in ('GATE_IN_OK', 'GATE_OUT_OK', 'REDEEM_OK', 'OTS_OK', 'REPLACE_OK')
		order by sl.created_at desc, sl.id desc
		limit 20`, eventID)
	if err != nil {
		serverError(w, "scanner recent activity", err)
		return
	}
	defer rows.Close()

	activities := make([]recentActivity, 0, 20)
	for rows.Next() {
		var item recentActivity
		var ticketCode, oldCode, newCode string
		if err := rows.Scan(&item.ID, &item.Action, &item.ActorName, &item.SessionName, &item.Message, &ticketCode, &oldCode, &newCode, &item.AffectedCount, &item.CreatedAt); err != nil {
			serverError(w, "scan recent activity row", err)
			return
		}
		item.TicketReference = maskActivityTicketReference(ticketCode)
		item.OldTicketReference = maskActivityTicketReference(oldCode)
		item.NewTicketReference = maskActivityTicketReference(newCode)
		activities = append(activities, item)
	}
	if err := rows.Err(); err != nil {
		serverError(w, "scanner recent activity rows", err)
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{"activities": activities})
}
