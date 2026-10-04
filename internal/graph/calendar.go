package graph

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// graphDateTimeLayout is the naive datetime format Microsoft Graph uses inside
// dateTime/timeZone pairs.
const graphDateTimeLayout = "2006-01-02T15:04:05.0000000"

// DateTimeTimeZone is a Graph date/time with an explicit time zone name.
type DateTimeTimeZone struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

// NewDateTimeTimeZone converts a time.Time to a Graph UTC date/time pair.
func NewDateTimeTimeZone(t time.Time) DateTimeTimeZone {
	return DateTimeTimeZone{DateTime: t.UTC().Format(graphDateTimeLayout), TimeZone: "UTC"}
}

// Time parses the date/time into UTC. Requests are made with
// Prefer: outlook.timezone="UTC", so values are UTC in practice.
func (d DateTimeTimeZone) Time() time.Time {
	if d.DateTime == "" {
		return time.Time{}
	}
	layouts := []string{
		"2006-01-02T15:04:05.9999999",
		"2006-01-02T15:04:05",
		time.RFC3339Nano,
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, d.DateTime); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// Location is an event location.
type Location struct {
	DisplayName string `json:"displayName,omitempty"`
}

// ResponseStatus is the attendee/organizer response state.
type ResponseStatus struct {
	Response string `json:"response,omitempty"` // none, organizer, tentativelyAccepted, accepted, declined, notResponded
	Time     string `json:"time,omitempty"`
}

// Attendee is an event attendee.
type Attendee struct {
	EmailAddress EmailAddress    `json:"emailAddress"`
	Type         string          `json:"type,omitempty"` // required, optional, resource
	Status       *ResponseStatus `json:"status,omitempty"`
}

// OnlineMeetingInfo carries the join link for online meetings.
type OnlineMeetingInfo struct {
	JoinURL      string `json:"joinUrl,omitempty"`
	ConferenceID string `json:"conferenceId,omitempty"`
}

// Event is a Graph event resource.
type Event struct {
	ID             string             `json:"id,omitempty"`
	Subject        string             `json:"subject,omitempty"`
	BodyPreview    string             `json:"bodyPreview,omitempty"`
	Body           *ItemBody          `json:"body,omitempty"`
	Start          DateTimeTimeZone   `json:"start"`
	End            DateTimeTimeZone   `json:"end"`
	IsAllDay       bool               `json:"isAllDay,omitempty"`
	IsCancelled    bool               `json:"isCancelled,omitempty"`
	Location       *Location          `json:"location,omitempty"`
	Locations      []Location         `json:"locations,omitempty"`
	Organizer      *Recipient         `json:"organizer,omitempty"`
	Attendees      []Attendee         `json:"attendees,omitempty"`
	ResponseStatus *ResponseStatus    `json:"responseStatus,omitempty"`
	WebLink        string             `json:"webLink,omitempty"`
	OnlineMeeting  *OnlineMeetingInfo `json:"onlineMeeting,omitempty"`
	Categories     []string           `json:"categories,omitempty"`
	ShowAs         string             `json:"showAs,omitempty"`
	SeriesMasterID string             `json:"seriesMasterId,omitempty"`
}

// Calendar is a Graph calendar resource.
type Calendar struct {
	ID                string        `json:"id"`
	Name              string        `json:"name,omitempty"`
	Color             string        `json:"color,omitempty"`
	HexColor          string        `json:"hexColor,omitempty"`
	IsDefaultCalendar bool          `json:"isDefaultCalendar,omitempty"`
	CanEdit           bool          `json:"canEdit,omitempty"`
	Owner             *EmailAddress `json:"owner,omitempty"`
}

const eventSelect = "id,subject,bodyPreview,body,start,end,isAllDay,isCancelled,location,locations," +
	"organizer,attendees,responseStatus,webLink,onlineMeeting,categories,showAs,seriesMasterId"

const preferUTC = `outlook.timezone="UTC"`

// ListCalendars returns the user's calendars.
func (c *Client) ListCalendars(ctx context.Context) ([]Calendar, error) {
	var out []Calendar
	path := "/me/calendars?$top=100&$select=id,name,color,hexColor,isDefaultCalendar,canEdit"
	if c.REST {
		path = "/me/calendars?$top=100"
	}
	for path != "" {
		var page struct {
			Value    []Calendar `json:"value"`
			NextLink string     `json:"@odata.nextLink"`
		}
		if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Value...)
		path = page.NextLink
	}
	return out, nil
}

// CalendarView lists events between from and to (inclusive), expanded from
// recurring series, newest ordering by start time.
func (c *Client) CalendarView(ctx context.Context, from, to time.Time, top int) ([]Event, error) {
	if top <= 0 || top > 1000 {
		top = 200
	}
	var out []Event
	q := url.Values{}
	q.Set("startDateTime", from.UTC().Format(time.RFC3339))
	q.Set("endDateTime", to.UTC().Format(time.RFC3339))
	q.Set("$top", strconv.Itoa(top))
	if !c.REST {
		q.Set("$select", eventSelect)
		q.Set("$orderby", "start/dateTime")
	}
	path := "/me/calendarView?" + q.Encode()
	headers := map[string]string{"Prefer": preferUTC}
	for path != "" {
		var page struct {
			Value    []Event `json:"value"`
			NextLink string  `json:"@odata.nextLink"`
		}
		if err := c.doH(ctx, http.MethodGet, path, headers, nil, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Value...)
		path = page.NextLink
	}
	return out, nil
}

// GetEvent fetches a single event.
func (c *Client) GetEvent(ctx context.Context, id string) (*Event, error) {
	var ev Event
	if err := c.doH(ctx, http.MethodGet, "/me/events/"+url.PathEscape(id), map[string]string{"Prefer": preferUTC}, nil, &ev); err != nil {
		return nil, err
	}
	return &ev, nil
}

// EventInput is the writable subset of an event.
type EventInput struct {
	Subject    string           `json:"subject,omitempty"`
	Body       *ItemBody        `json:"body,omitempty"`
	Start      DateTimeTimeZone `json:"start"`
	End        DateTimeTimeZone `json:"end"`
	IsAllDay   bool             `json:"isAllDay,omitempty"`
	Location   *Location        `json:"location,omitempty"`
	Attendees  []Attendee       `json:"attendees,omitempty"`
	Categories []string         `json:"categories,omitempty"`
}

// CreateEvent creates an event on the user's default calendar.
func (c *Client) CreateEvent(ctx context.Context, in EventInput) (*Event, error) {
	body := any(in)
	if c.REST {
		body = pascalize(in)
	}
	var ev Event
	if err := c.doH(ctx, http.MethodPost, "/me/events", map[string]string{"Prefer": preferUTC}, body, &ev); err != nil {
		return nil, err
	}
	return &ev, nil
}

// UpdateEvent patches an existing event with the given Graph fields
// (e.g. {"subject": "new", "start": {...}, "end": {...}}).
func (c *Client) UpdateEvent(ctx context.Context, id string, patch map[string]any) (*Event, error) {
	body := any(patch)
	if c.REST {
		body = pascalizeMap(patch)
	}
	var ev Event
	if err := c.doH(ctx, http.MethodPatch, "/me/events/"+url.PathEscape(id), map[string]string{"Prefer": preferUTC}, body, &ev); err != nil {
		return nil, err
	}
	return &ev, nil
}

// DeleteEvent removes an event.
func (c *Client) DeleteEvent(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/me/events/"+url.PathEscape(id), nil, nil)
}

// Response values for RespondEvent.
const (
	ResponseAccept    = "accept"
	ResponseDecline   = "decline"
	ResponseTentative = "tentativelyAccept"
)

// RespondEvent responds to a meeting invitation.
func (c *Client) RespondEvent(ctx context.Context, id, response, comment string, sendResponse bool) error {
	action := map[string]string{
		ResponseAccept:    "accept",
		ResponseDecline:   "decline",
		ResponseTentative: "tentativelyAccept",
	}[response]
	if action == "" {
		return fmt.Errorf("invalid response %q (want accept, decline or tentativelyAccept)", response)
	}
	body := map[string]any{"comment": comment, "sendResponse": sendResponse}
	if c.REST {
		body = pascalizeMap(body)
	}
	return c.do(ctx, http.MethodPost, "/me/events/"+url.PathEscape(id)+"/"+action, body, nil)
}

// EventTimeString renders an event range for display.
func EventTimeString(ev *Event) string {
	start := ev.Start.Time()
	end := ev.End.Time()
	if start.IsZero() {
		return ""
	}
	if ev.IsAllDay {
		return start.Format("Mon 02 Jan 2006") + " (all day)"
	}
	if start.Year() == end.Year() && start.YearDay() == end.YearDay() {
		return start.Format("Mon 02 Jan 2006 15:04") + "-" + end.Format("15:04")
	}
	return start.Format("Mon 02 Jan 2006 15:04") + " - " + end.Format("Mon 02 Jan 2006 15:04")
}

// ParseWhen parses user-friendly date/time input into a local time.
// Accepted: RFC3339, "2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05",
// "2006-01-02", "15:04" (today).
func ParseWhen(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty date/time")
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	for _, layout := range []string{"15:04:05", "15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local), nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse %q (try 2026-01-31 14:00 or 14:00)", s)
}
