package graph

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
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
	// OnlineMeetingURL is all the legacy Outlook REST API reports.
	OnlineMeetingURL string   `json:"onlineMeetingUrl,omitempty"`
	Categories       []string `json:"categories,omitempty"`
	ShowAs           string   `json:"showAs,omitempty"`
	SeriesMasterID   string   `json:"seriesMasterId,omitempty"`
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

// Fields shown in calendar views. Bodies are left out: they are by far the
// largest part of an event and only the preview is displayed. The legacy API
// has no onlineMeeting object, only the link.
const (
	eventSummarySelect = "id,subject,bodyPreview,start,end,isAllDay,isCancelled,location," +
		"organizer,attendees,responseStatus,webLink,onlineMeetingUrl"
	graphSummarySelect = eventSummarySelect + ",onlineMeeting"
)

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
	if c.REST {
		return c.calendarView(ctx, from, to, top, eventSummarySelect+",body,locations,categories,showAs,seriesMasterId")
	}
	return c.calendarView(ctx, from, to, top, eventSelect)
}

// CalendarSummaries is CalendarView without the event bodies.
func (c *Client) CalendarSummaries(ctx context.Context, from, to time.Time, top int) ([]Event, error) {
	fields := graphSummarySelect
	if c.REST {
		fields = eventSummarySelect
	}
	return c.calendarView(ctx, from, to, top, fields)
}

func (c *Client) calendarView(ctx context.Context, from, to time.Time, top int, fields string) ([]Event, error) {
	if top <= 0 || top > 1000 {
		top = 200
	}
	var out []Event
	q := url.Values{}
	q.Set("startDateTime", from.UTC().Format(time.RFC3339))
	q.Set("endDateTime", to.UTC().Format(time.RFC3339))
	q.Set("$top", strconv.Itoa(top))
	if !c.REST {
		q.Set("$orderby", "start/dateTime")
	}
	headers := map[string]string{"Prefer": preferUTC}
	for next, first := "", true; first || next != ""; first = false {
		var page struct {
			Value    []Event `json:"value"`
			NextLink string  `json:"@odata.nextLink"`
		}
		var err error
		if first {
			err = c.getSelected(ctx, "/me/calendarView", q, fields, headers, &page)
		} else {
			err = c.doH(ctx, http.MethodGet, next, headers, nil, &page)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, page.Value...)
		next = page.NextLink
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
