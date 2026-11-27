package scanner

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"hectix/backend/internal/httpx"
)

type physicalTicketActivity struct {
	ID          string     `json:"id"`
	Action      string     `json:"action"`
	ActorName   string     `json:"actorName"`
	SessionName string     `json:"sessionName"`
	GateLabel   string     `json:"gateLabel"`
	CreatedAt   httpx.Time `json:"createdAt"`
}

func (h *handlers) scannerPhysicalTicketActivity(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}

	eventID := strings.TrimSpace(r.URL.Query().Get("eventId"))
	ticketID := strings.TrimSpace(chi.URLParam(r, "ticketID"))
	if eventID == "" || eventID == "all" || ticketID == "" {
		httpx.JSON(w, http.StatusBadRequest, map[string]any{
			"result": "INVALID_PARAMS",
			"error":  "Event dan tiket wajib dipilih",
		})
		return
	}
	if _, ok := h.eventAccess(w, r, eventID); !ok {
		return
	}

	var ticketExists bool
	if err := h.db.QueryRow(r.Context(), `
		select exists(select 1 from physical_ticket where id = $1 and event_id = $2)`,
		ticketID, eventID).Scan(&ticketExists); err != nil {
		serverError(w, "physical ticket activity access", err)
		return
	}
	if !ticketExists {
		httpx.JSON(w, http.StatusNotFound, map[string]any{"error": "Tiket fisik tidak ditemukan"})
		return
	}

	var checkInCount, checkOutCount int
	if err := h.db.QueryRow(r.Context(), `
		select count(*) filter (where result_code = 'GATE_IN_OK')::int,
		       count(*) filter (where result_code = 'GATE_OUT_OK')::int
		from scan_ledger
		where event_id = $1 and target_id = $2
		  and result_code in ('GATE_IN_OK', 'GATE_OUT_OK')`, eventID, ticketID).
		Scan(&checkInCount, &checkOutCount); err != nil {
		serverError(w, "physical ticket activity counts", err)
		return
	}

	limit := 20
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil {
			httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": "Limit tidak valid"})
			return
		}
		if parsed < 1 {
			parsed = 1
		}
		if parsed > 50 {
			parsed = 50
		}
		limit = parsed
	}

	var beforeCreatedAtMicros, beforeID int64
	if rawCursor := strings.TrimSpace(r.URL.Query().Get("cursor")); rawCursor != "" {
		createdAtValue, idValue, found := strings.Cut(rawCursor, ":")
		createdAtMicros, createdAtErr := strconv.ParseInt(createdAtValue, 10, 64)
		id, idErr := strconv.ParseInt(idValue, 10, 64)
		if !found || createdAtErr != nil || idErr != nil || createdAtMicros < 1 || id < 1 {
			httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": "Cursor tidak valid"})
			return
		}
		beforeCreatedAtMicros = createdAtMicros
		beforeID = id
	}

	rows, err := h.db.Query(r.Context(), `
		select sl.id::text, sl.action,
		       coalesce(u.name, u.email, 'Petugas'),
		       coalesce(es.name, ''),
		       coalesce(sl.response_payload->>'gateLabel', ''),
		       sl.created_at
		from scan_ledger sl
		join "user" u on u.id = sl.actor_id
		left join event_session es on es.id = sl.session_id
		where sl.event_id = $1 and sl.target_id = $2
		  and sl.result_code in ('GATE_IN_OK', 'GATE_OUT_OK')
		  and ($4::bigint = 0 or
		       (sl.created_at, sl.id) < (timestamp 'epoch' + $3::bigint * interval '1 microsecond', $4::bigint))
		order by sl.created_at desc, sl.id desc
		limit $5`, eventID, ticketID, beforeCreatedAtMicros, beforeID, limit+1)
	if err != nil {
		serverError(w, "physical ticket activity query", err)
		return
	}
	defer rows.Close()

	activities := make([]physicalTicketActivity, 0, limit+1)
	for rows.Next() {
		var item physicalTicketActivity
		if err := rows.Scan(&item.ID, &item.Action, &item.ActorName, &item.SessionName, &item.GateLabel, &item.CreatedAt); err != nil {
			serverError(w, "scan physical ticket activity row", err)
			return
		}
		activities = append(activities, item)
	}
	if err := rows.Err(); err != nil {
		serverError(w, "physical ticket activity rows", err)
		return
	}

	hasMore := len(activities) > limit
	if hasMore {
		activities = activities[:limit]
	}
	var nextCursor any
	if hasMore && len(activities) > 0 {
		lastActivity := activities[len(activities)-1]
		nextCursor = fmt.Sprintf("%d:%s", lastActivity.CreatedAt.Time.UnixMicro(), lastActivity.ID)
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"checkInCount":  checkInCount,
		"checkOutCount": checkOutCount,
		"activities":    activities,
		"hasMore":       hasMore,
		"nextCursor":    nextCursor,
	})
}
