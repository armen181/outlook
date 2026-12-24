package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"outlookgo/internal/graph"
)

// calendarEventDTO is the UI-facing event shape. Times are RFC3339 UTC; all-day
// events carry plain dates ("2026-05-10", end exclusive).
type calendarEventDTO struct {
	ID          string                `json:"id"`
	Subject     string                `json:"subject"`
	Start       string                `json:"start"`
	End         string                `json:"end"`
	AllDay      bool                  `json:"allDay"`
	Location    string                `json:"location"`
	Organizer   string                `json:"organizer"`
	Attendees   []calendarAttendeeDTO `json:"attendees"`
	MyResponse  string                `json:"myResponse"`
	IsOrganizer bool                  `json:"isOrganizer"`
	WebLink     string                `json:"webLink"`
	JoinURL     string                `json:"joinUrl"`
	Preview     string                `json:"preview"`
	IsCancelled bool                  `json:"isCancelled"`
}

type calendarAttendeeDTO struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Status  string `json:"status"`
	Type    string `json:"type"`
}

func eventDTO(ev graph.Event, self string) calendarEventDTO {
	dto := calendarEventDTO{
		ID:          ev.ID,
		Subject:     ev.Subject,
		AllDay:      ev.IsAllDay,
		Preview:     ev.BodyPreview,
		WebLink:     ev.WebLink,
		IsCancelled: ev.IsCancelled,
		Attendees:   []calendarAttendeeDTO{},
	}
	start := ev.Start.Time()
	end := ev.End.Time()
	format := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		if ev.IsAllDay {
			return graph.AllDayDate(t).Format(dateOnly)
		}
		return t.Format(time.RFC3339)
	}
	dto.Start, dto.End = format(start), format(end)
	if ev.Location != nil {
		dto.Location = ev.Location.DisplayName
	}
	if ev.Organizer != nil {
		dto.Organizer = formatAddr(ev.Organizer)
		dto.IsOrganizer = equalAddress(ev.Organizer.EmailAddress.Address, self)
	}
	if ev.ResponseStatus != nil {
		dto.MyResponse = ev.ResponseStatus.Response
	}
	if ev.OnlineMeeting != nil {
		dto.JoinURL = ev.OnlineMeeting.JoinURL
	}
	if dto.JoinURL == "" {
		dto.JoinURL = ev.OnlineMeetingURL
	}
	for _, a := range ev.Attendees {
		status := ""
		if a.Status != nil {
			status = a.Status.Response
		}
		dto.Attendees = append(dto.Attendees, calendarAttendeeDTO{
			Name: a.EmailAddress.Name, Address: a.EmailAddress.Address, Status: status, Type: a.Type,
		})
	}
	return dto
}

func equalAddress(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(a, b)
}

// --- cache ---

// --- range ---

// rangeFromQuery reads the parameters from and to, which are optional.
func rangeFromQuery(r *http.Request, from, to time.Time) (time.Time, time.Time, error) {
	now := time.Now()
	for _, p := range []struct {
		name string
		at   *time.Time
	}{{"from", &from}, {"to", &to}} {
		v := r.URL.Query().Get(p.name)
		if v == "" {
			continue
		}
		t, err := graph.ParseWhen(v, now)
		if err != nil {
			return from, to, fmt.Errorf("%s: %w", p.name, err)
		}
		*p.at = t
	}
	if !to.After(from) {
		return from, to, fmt.Errorf("to must be after from")
	}
	return from, to, nil
}

func (s *Server) handleCalendarRange(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("GET required"))
		return
	}
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !isGraph(acct) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("calendar requires a Microsoft Graph account"))
		return
	}
	now := time.Now()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local).AddDate(0, 0, -7)
	from, to, err := rangeFromQuery(r, month, month.AddDate(0, 2, 7))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	// Cache-first: the calendar opens instantly from disk and (when the copy is
	// older than the cache window) refreshes in the background, so the UI can
	// show the previous data with an "updating" indicator instead of waiting.
	cache, _ := s.loadCalendarCache(acct.Key())
	ttl := s.cacheTTL()
	if cache != nil && ttl > 0 && !forceRefresh(r) {
		// Whatever is stored is shown immediately; a background refresh runs
		// when it is out of date or does not cover the requested range yet.
		covered, fresh := cache.status(from, to, ttl)
		resp := map[string]any{
			"events": filterEventsByRange(cache.Events, from, to), "syncedAt": cache.Updated,
			"cached": true, "stale": time.Since(cache.Updated) >= ttl,
		}
		if !covered || !fresh {
			resp["refreshing"] = true
			s.refreshCalendarAsync(acct, from, to)
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	events, syncedAt, err := s.fetchCalendarRange(r.Context(), acct, from, to)
	if err != nil {
		// Offline / transient failure: fall back to the last synced cache.
		if cache != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"events": filterEventsByRange(cache.Events, from, to), "syncedAt": cache.Updated,
				"cached": true, "stale": true, "warning": err.Error(),
			})
			return
		}
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events":   events,
		"syncedAt": syncedAt,
		"cached":   false,
		"stale":    false,
	})
}

// --- create / update / delete ---

// --- respond ---

type respondRequest struct {
	Account  string `json:"account"`
	ID       string `json:"id"`
	Response string `json:"response"` // accept | decline | tentativelyAccept
	Comment  string `json:"comment"`
}

func (s *Server) handleCalendarRespond(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var req respondRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	acct, err := s.account(req.Account)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !isGraph(acct) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("calendar requires a Microsoft Graph account"))
		return
	}
	if req.ID == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("id is required"))
		return
	}
	if err := graph.NewClient(*acct).RespondEvent(r.Context(), req.ID, req.Response, req.Comment, true); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	s.editCachedEvents(acct, func(events []calendarEventDTO) []calendarEventDTO {
		for i := range events {
			if events[i].ID == req.ID {
				events[i].MyResponse = respondedStatus[req.Response]
			}
		}
		return events
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// respondedStatus maps a response action to the status Graph reports for it.
var respondedStatus = map[string]string{
	graph.ResponseAccept:    "accepted",
	graph.ResponseDecline:   "declined",
	graph.ResponseTentative: "tentativelyAccepted",
}

// --- manual sync ---

func (s *Server) handleCalendarSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	acct, err := s.account(r.URL.Query().Get("account"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !isGraph(acct) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("calendar requires a Microsoft Graph account"))
		return
	}
	from, to, err := rangeFromQuery(r, time.Now().AddDate(0, 0, -7), time.Now().AddDate(0, 0, 30))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	_, syncedAt, err := s.fetchCalendarRange(ctx, acct, from, to)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "syncedAt": syncedAt})
}
