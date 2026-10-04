package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"outlookgo/internal/graph"
)

// calendarEventDTO is the UI-facing event shape (times in RFC3339 UTC).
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
	if !start.IsZero() {
		dto.Start = start.Format(time.RFC3339)
	}
	if !end.IsZero() {
		dto.End = end.Format(time.RFC3339)
	}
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
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local).AddDate(0, 0, -7)
	to := from.AddDate(0, 2, 7)
	if v := r.URL.Query().Get("from"); v != "" {
		if from, err = graph.ParseWhen(v, now); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("from: %w", err))
			return
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		if to, err = graph.ParseWhen(v, now); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("to: %w", err))
			return
		}
	}
	if !to.After(from) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("to must be after from"))
		return
	}

	// Cache-first: the calendar opens instantly from disk and (when the copy is
	// older than the cache window) refreshes in the background, so the UI can
	// show the previous data with an "updating" indicator instead of waiting.
	cache, _ := s.loadCalendarCache(acct.Key())
	hasCache := cache != nil && len(cache.Events) > 0
	covers := hasCache && !cache.From.After(from) && !cache.To.Before(to)
	ttl := s.cacheTTL()
	if !forceRefresh(r) && ttl > 0 && hasCache {
		// Whatever is stored is shown immediately (only the requested window);
		// a background refresh runs when it is stale or does not cover the
		// requested range yet.
		events := filterEventsByRange(cache.Events, from, to)
		fresh := time.Since(cache.Updated) < ttl
		if fresh && covers {
			writeJSON(w, http.StatusOK, map[string]any{
				"events": events, "syncedAt": cache.Updated,
				"cached": true, "stale": false,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"events": events, "syncedAt": cache.Updated,
			"cached": true, "stale": !fresh, "refreshing": true,
		})
		s.refreshCalendarAsync(acct, from, to)
		return
	}

	events, syncedAt, err := s.fetchCalendarRange(r.Context(), acct, from, to, true)
	if err != nil {
		// Offline / transient failure: fall back to the last synced cache.
		if cache != nil && len(cache.Events) > 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"events":   cache.Events,
				"syncedAt": cache.Updated,
				"cached":   true,
				"stale":    true,
				"warning":  err.Error(),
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

// filterEventsByRange keeps only events starting inside [from, to].
func filterEventsByRange(events []calendarEventDTO, from, to time.Time) []calendarEventDTO {
	out := make([]calendarEventDTO, 0, len(events))
	for _, ev := range events {
		start, err := time.Parse(time.RFC3339, ev.Start)
		if err != nil {
			out = append(out, ev)
			continue
		}
		if !start.Before(from) && !start.After(to) {
			out = append(out, ev)
		}
	}
	return out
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
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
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
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	_, syncedAt, err := s.fetchCalendarRange(ctx, acct, time.Now().AddDate(0, 0, -7), time.Now().AddDate(0, 0, 30), true)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "syncedAt": syncedAt})
}
