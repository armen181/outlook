package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"outlookgo/internal/graph"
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
		end:       fs.String("end", "", "end time (default: start + 1h), or the last day of an all-day event"),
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
		end = start
	}
	if *ef.end != "" {
		if end, err = graph.ParseWhen(*ef.end, now); err != nil {
			return in, fmt.Errorf("--end: %w", err)
		}
	}
	startOf, endOf := boundaries(*ef.allDay)
	in.Start, in.End = startOf(start), endOf(end)
	if !in.End.Time().After(in.Start.Time()) {
		return in, fmt.Errorf("--end must be after --start")
	}
	in.IsAllDay = *ef.allDay
	if *ef.location != "" {
		in.Location = &graph.Location{DisplayName: *ef.location}
	}
	if *ef.body != "" {
		in.Body = &graph.ItemBody{ContentType: "text", Content: *ef.body}
	}
	in.Attendees = graph.Required(parseList(*ef.attendees))
	return in, nil
}

// boundaries returns how the start and end of an event are stored. The end of
// an all-day event is its last day.
func boundaries(allDay bool) (start, end func(time.Time) graph.DateTimeTimeZone) {
	if allDay {
		return graph.AllDayStart, graph.AllDayEnd
	}
	return graph.NewDateTimeTimeZone, graph.NewDateTimeTimeZone
}

// patch returns the fields that were given on the command line.
func (ef *eventFlags) patch(allDay bool) (map[string]any, error) {
	patch := map[string]any{}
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
	if ef.set["attendees"] {
		patch["attendees"] = graph.Required(parseList(*ef.attendees))
	}
	startOf, endOf := boundaries(allDay)
	for _, f := range []struct {
		name, value string
		store       func(time.Time) graph.DateTimeTimeZone
	}{{"start", *ef.start, startOf}, {"end", *ef.end, endOf}} {
		if !ef.set[f.name] {
			continue
		}
		t, err := graph.ParseWhen(f.value, time.Now())
		if err != nil {
			return nil, fmt.Errorf("--%s: %w", f.name, err)
		}
		patch[f.name] = f.store(t)
	}
	if len(patch) == 0 {
		return nil, fmt.Errorf("nothing to update (provide at least one of --subject/--start/--end/--location/--body/--all-day/--attendees)")
	}
	return patch, nil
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

	client := graph.NewClient(*acct)
	allDay := *ef.allDay
	if !ef.set["all-day"] && (ef.set["start"] || ef.set["end"]) {
		// Dates of all-day events are stored differently.
		current, err := client.GetEvent(context.Background(), id)
		if err != nil {
			return err
		}
		allDay = current.IsAllDay
	}
	patch, err := ef.patch(allDay)
	if err != nil {
		return err
	}
	ev, err := client.UpdateEvent(context.Background(), id, patch)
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
