package server

import (
	"fmt"
	"net/http"
	"outlookgo/internal/graph"
	"strings"
	"time"
)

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
		writeJSON(w, http.StatusOK, eventDTO(*ev, acct.Email))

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
		writeJSON(w, http.StatusOK, eventDTO(*ev, acct.Email))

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
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	default:
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST, PATCH or DELETE required"))
	}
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
		end = start.AddDate(0, 0, 1)
	}
	if req.End != "" {
		if end, err = graph.ParseWhen(req.End, now); err != nil {
			return in, fmt.Errorf("end: %w", err)
		}
	}
	if !end.After(start) {
		return in, fmt.Errorf("end must be after start")
	}
	in.Subject = req.Subject
	in.Start = graph.NewDateTimeTimeZone(start)
	in.End = graph.NewDateTimeTimeZone(end)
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
	if p.Subject != nil {
		fields["subject"] = *p.Subject
	}
	if p.Start != nil {
		start, err := graph.ParseWhen(*p.Start, now)
		if err != nil {
			return nil, fmt.Errorf("start: %w", err)
		}
		fields["start"] = graph.NewDateTimeTimeZone(start)
	}
	if p.End != nil {
		end, err := graph.ParseWhen(*p.End, now)
		if err != nil {
			return nil, fmt.Errorf("end: %w", err)
		}
		fields["end"] = graph.NewDateTimeTimeZone(end)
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
		var attendees []graph.Attendee
		for _, addr := range *p.Attendees {
			if addr = strings.TrimSpace(addr); addr != "" {
				attendees = append(attendees, graph.Attendee{EmailAddress: graph.EmailAddress{Address: addr}, Type: "required"})
			}
		}
		fields["attendees"] = attendees
	}
	return fields, nil
}
