package main

import (
	"context"
	"flag"
	"fmt"
	"outlookgo/internal/graph"
	"time"
)

// eventFlags collects the shared create/update flags.
type eventFlags struct {
	subject   *string
	start     *string
	end       *string
	allDay    *bool
	location  *string
	body      *string
	attendees *string
	set       map[string]bool
}

func newEventFlags(fs *flag.FlagSet) *eventFlags {
	return &eventFlags{
		subject:   fs.String("subject", "", "event subject"),
		start:     fs.String("start", "", "start time (2026-01-31 14:00 or 14:00)"),
		end:       fs.String("end", "", "end time (default: start + 1h)"),
		allDay:    fs.Bool("all-day", false, "all-day event"),
		location:  fs.String("location", "", "location"),
		body:      fs.String("body", "", "description text"),
		attendees: fs.String("attendees", "", "comma-separated attendee emails"),
		set:       map[string]bool{},
	}
}
func (ef *eventFlags) visit(fs *flag.FlagSet) {
	fs.Visit(func(f *flag.Flag) { ef.set[f.Name] = true })
}
func (ef *eventFlags) input() (graph.EventInput, error) {
	now := time.Now()
	var in graph.EventInput
	in.Subject = *ef.subject
	if *ef.start == "" {
		return in, fmt.Errorf("--start is required")
	}
	start, err := graph.ParseWhen(*ef.start, now)
	if err != nil {
		return in, fmt.Errorf("--start: %w", err)
	}
	end := start.Add(time.Hour)
	if *ef.allDay {
		end = start.AddDate(0, 0, 1)
	}
	if *ef.end != "" {
		if end, err = graph.ParseWhen(*ef.end, now); err != nil {
			return in, fmt.Errorf("--end: %w", err)
		}
	}
	if !end.After(start) {
		return in, fmt.Errorf("--end must be after --start")
	}
	in.Start = graph.NewDateTimeTimeZone(start)
	in.End = graph.NewDateTimeTimeZone(end)
	in.IsAllDay = *ef.allDay
	if *ef.location != "" {
		in.Location = &graph.Location{DisplayName: *ef.location}
	}
	if *ef.body != "" {
		in.Body = &graph.ItemBody{ContentType: "text", Content: *ef.body}
	}
	for _, addr := range parseList(*ef.attendees) {
		in.Attendees = append(in.Attendees, graph.Attendee{
			EmailAddress: graph.EmailAddress{Address: addr},
			Type:         "required",
		})
	}
	return in, nil
}

func cmdEventNew(args []string) error {
	fs := flag.NewFlagSet("event-new", flag.ExitOnError)
	account := fs.String("account", "", "account name or email")
	jsonOut := fs.Bool("json", false, "JSON output")
	ef := newEventFlags(fs)
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	ef.visit(fs)
	cfg, err := resolver()
	if err != nil {
		return err
	}
	ref, rest := splitAccount(cfg, fs.Args(), 0)
	if ref == "" {
		ref = *account
	}
	if err := requireResolved(rest); err != nil {
		return err
	}
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	if err := requireGraphAccount(acct); err != nil {
		return err
	}
	in, err := ef.input()
	if err != nil {
		return err
	}
	ev, err := graph.NewClient(*acct).CreateEvent(context.Background(), in)
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(ev)
	}
	fmt.Printf("Created event %q (%s)\nID: %s\n", ev.Subject, formatEventWhen(*ev), ev.ID)
	return nil
}
func cmdEventUpdate(args []string) error {
	fs := flag.NewFlagSet("event-update", flag.ExitOnError)
	account := fs.String("account", "", "account name or email")
	jsonOut := fs.Bool("json", false, "JSON output")
	ef := newEventFlags(fs)
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	ef.visit(fs)
	cfg, err := resolver()
	if err != nil {
		return err
	}
	ref, rest := splitAccount(cfg, fs.Args(), 1)
	if ref == "" {
		ref = *account
	}
	if len(rest) < 1 {
		return fmt.Errorf("usage: outlookgo event-update <id> [--subject ...] [--start ...] [--end ...]")
	}
	id := rest[0]
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	if err := requireGraphAccount(acct); err != nil {
		return err
	}

	patch := map[string]any{}
	now := time.Now()
	if ef.set["subject"] {
		patch["subject"] = *ef.subject
	}
	if ef.set["all-day"] {
		patch["isAllDay"] = *ef.allDay
	}
	if ef.set["location"] {
		patch["location"] = &graph.Location{DisplayName: *ef.location}
	}
	if ef.set["body"] {
		patch["body"] = &graph.ItemBody{ContentType: "text", Content: *ef.body}
	}
	if ef.set["start"] {
		start, err := graph.ParseWhen(*ef.start, now)
		if err != nil {
			return fmt.Errorf("--start: %w", err)
		}
		patch["start"] = graph.NewDateTimeTimeZone(start)
	}
	if ef.set["end"] {
		end, err := graph.ParseWhen(*ef.end, now)
		if err != nil {
			return fmt.Errorf("--end: %w", err)
		}
		patch["end"] = graph.NewDateTimeTimeZone(end)
	}
	if ef.set["attendees"] {
		var attendees []graph.Attendee
		for _, addr := range parseList(*ef.attendees) {
			attendees = append(attendees, graph.Attendee{EmailAddress: graph.EmailAddress{Address: addr}, Type: "required"})
		}
		patch["attendees"] = attendees
	}
	if len(patch) == 0 {
		return fmt.Errorf("nothing to update (provide at least one of --subject/--start/--end/--location/--body/--all-day/--attendees)")
	}

	ev, err := graph.NewClient(*acct).UpdateEvent(context.Background(), id, patch)
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(ev)
	}
	fmt.Printf("Updated event %q (%s)\n", ev.Subject, formatEventWhen(*ev))
	return nil
}
func cmdEventRm(args []string) error {
	fs, account, _, _ := flagSet("event-rm")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	cfg, err := resolver()
	if err != nil {
		return err
	}
	ref, rest := splitAccount(cfg, fs.Args(), 1)
	if ref == "" {
		ref = *account
	}
	if len(rest) < 1 {
		return fmt.Errorf("usage: outlookgo event-rm <id>")
	}
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	if err := requireGraphAccount(acct); err != nil {
		return err
	}
	if err := graph.NewClient(*acct).DeleteEvent(context.Background(), rest[0]); err != nil {
		return err
	}
	fmt.Println("Event deleted.")
	return nil
}
