package server

import (
	"fmt"
	"net/http"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"strings"
	"time"
)

// eventRequest describes a new event. For all-day events only the dates count
// and End is the last day (inclusive).
type eventRequest struct {
	Account   string   `json:"account"`
	Subject   string   `json:"subject"`
	Start     string   `json:"start"`
	End       string   `json:"end"`
	AllDay    bool     `json:"allDay"`
	Location  string   `json:"location"`
	Body      string   `json:"body"`
	Attendees []string `json:"attendees"`
}

type eventPatch struct {
	Subject   *string   `json:"subject"`
	Start     *string   `json:"start"`
	End       *string   `json:"end"`
	AllDay    *bool     `json:"allDay"`
	Location  *string   `json:"location"`
	Body      *string   `json:"body"`
	Attendees *[]string `json:"attendees"`
}

func (s *Server) handleCalendarEvent(w http.ResponseWriter, r *http.Request) {
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !isGraph(acct) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("calendar requires a Microsoft Graph account"))
		return
	}
	client := graph.NewClient(*acct)
	ctx := r.Context()

	switch r.Method {
	case http.MethodGet:
		s.handleEventDetail(w, r, acct)

	case http.MethodPost:
		var req eventRequest
		if err := readJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		in, err := buildEventInput(req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		ev, err := client.CreateEvent(ctx, in)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, s.storeEvent(acct, ev))

	case http.MethodPatch:
		id := r.URL.Query().Get("id")
		if id == "" {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("id is required"))
			return
		}
		var patch eventPatch
		if err := readJSON(r, &patch); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		fields, err := patchFields(patch)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if len(fields) == 0 {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("nothing to update"))
			return
		}
		ev, err := client.UpdateEvent(ctx, id, fields)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, s.storeEvent(acct, ev))

	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		if id == "" {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("id is required"))
			return
		}
		if err := client.DeleteEvent(ctx, id); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		s.editCachedEvents(acct, func(events []calendarEventDTO) []calendarEventDTO {
			return withoutEvent(events, id)
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	default:
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("GET, POST, PATCH or DELETE required"))
	}
}

// handleEventDetail returns one event with its whole description; the lists
// carry only the first lines.
func (s *Server) handleEventDetail(w http.ResponseWriter, r *http.Request, acct *config.Account) {
	id := r.URL.Query().Get("id")
	if id == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("id is required"))
		return
	}
	ev, err := graph.NewClient(*acct).GetEvent(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	detail := struct {
		calendarEventDTO
		Body       string `json:"body"`
		BodyIsHTML bool   `json:"bodyIsHtml"`
	}{calendarEventDTO: eventDTO(*ev, acct.Email)}
	if ev.Body != nil {
		detail.Body, detail.BodyIsHTML = ev.Body.Content, ev.Body.IsHTML()
	}
	writeJSON(w, http.StatusOK, detail)
}

// storeEvent puts a created or changed event into the cached calendar and
// returns its UI shape.
func (s *Server) storeEvent(acct *config.Account, ev *graph.Event) calendarEventDTO {
	dto := eventDTO(*ev, acct.Email)
	s.editCachedEvents(acct, func(events []calendarEventDTO) []calendarEventDTO {
		return append(withoutEvent(events, dto.ID), dto)
	})
	return dto
}

func buildEventInput(req eventRequest) (graph.EventInput, error) {
	var in graph.EventInput
	if req.Start == "" {
		return in, fmt.Errorf("start is required")
	}
	now := time.Now()
	start, err := graph.ParseWhen(req.Start, now)
	if err != nil {
		return in, fmt.Errorf("start: %w", err)
	}
	end := start.Add(time.Hour)
	if req.AllDay {
		end = start
	}
	if req.End != "" {
		if end, err = graph.ParseWhen(req.End, now); err != nil {
			return in, fmt.Errorf("end: %w", err)
		}
	}
	if req.AllDay {
		in.Start, in.End = graph.AllDayStart(start), graph.AllDayEnd(end)
	} else {
		in.Start, in.End = graph.NewDateTimeTimeZone(start), graph.NewDateTimeTimeZone(end)
	}
	if !in.End.Time().After(in.Start.Time()) {
		return in, fmt.Errorf("end must be after start")
	}
	in.Subject = req.Subject
	in.IsAllDay = req.AllDay
	if req.Location != "" {
		in.Location = &graph.Location{DisplayName: req.Location}
	}
	if req.Body != "" {
		in.Body = &graph.ItemBody{ContentType: "text", Content: req.Body}
	}
	for _, addr := range req.Attendees {
		if addr = strings.TrimSpace(addr); addr != "" {
			in.Attendees = append(in.Attendees, graph.Attendee{
				EmailAddress: graph.EmailAddress{Address: addr}, Type: "required",
			})
		}
	}
	return in, nil
}

func patchFields(p eventPatch) (map[string]any, error) {
	fields := map[string]any{}
	now := time.Now()
	startOf, endOf := graph.NewDateTimeTimeZone, graph.NewDateTimeTimeZone
	if p.AllDay != nil && *p.AllDay {
		startOf, endOf = graph.AllDayStart, graph.AllDayEnd
	}
	if p.Subject != nil {
		fields["subject"] = *p.Subject
	}
	if p.Start != nil {
		start, err := graph.ParseWhen(*p.Start, now)
		if err != nil {
			return nil, fmt.Errorf("start: %w", err)
		}
		fields["start"] = startOf(start)
	}
	if p.End != nil {
		end, err := graph.ParseWhen(*p.End, now)
		if err != nil {
			return nil, fmt.Errorf("end: %w", err)
		}
		fields["end"] = endOf(end)
	}
	if p.AllDay != nil {
		fields["isAllDay"] = *p.AllDay
	}
	if p.Location != nil {
		fields["location"] = &graph.Location{DisplayName: *p.Location}
	}
	if p.Body != nil {
		fields["body"] = &graph.ItemBody{ContentType: "text", Content: *p.Body}
	}
	if p.Attendees != nil {
		fields["attendees"] = graph.Required(*p.Attendees)
	}
	return fields, nil
}
