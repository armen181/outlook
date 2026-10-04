package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"outlookgo/internal/graph"
	"text/tabwriter"
	"time"
)

func formatEventWhen(ev graph.Event) string {
	when := graph.EventTimeString(&ev)
	if when == "" {
		return "-"
	}
	return when
}
func cmdCalendars(args []string) error {
	fs, account, jsonOut, _ := flagSet("calendars")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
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
	calendars, err := graph.NewClient(*acct).ListCalendars(context.Background())
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(calendars)
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tDEFAULT\tID")
	for _, c := range calendars {
		def := ""
		if c.IsDefaultCalendar {
			def = "*"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", c.Name, def, c.ID)
	}
	return w.Flush()
}
func cmdEvents(args []string) error {
	fs, account, jsonOut, _ := flagSet("events")
	fromFlag := fs.String("from", "", "range start (default: today)")
	toFlag := fs.String("to", "", "range end (default: +30 days)")
	top := fs.Int("top", 200, "max events")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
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

	now := time.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	to := from.AddDate(0, 0, 30)
	if *fromFlag != "" {
		if from, err = graph.ParseWhen(*fromFlag, now); err != nil {
			return fmt.Errorf("--from: %w", err)
		}
	}
	if *toFlag != "" {
		if to, err = graph.ParseWhen(*toFlag, now); err != nil {
			return fmt.Errorf("--to: %w", err)
		}
	}
	if !to.After(from) {
		return fmt.Errorf("--to must be after --from")
	}

	events, err := graph.NewClient(*acct).CalendarView(context.Background(), from, to, *top)
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(events)
	}
	if len(events) == 0 {
		fmt.Printf("No events between %s and %s.\n", from.Format("2006-01-02"), to.Format("2006-01-02"))
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "WHEN\tSUBJECT\tLOCATION\tID")
	for _, ev := range events {
		location := ""
		if ev.Location != nil {
			location = ev.Location.DisplayName
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", formatEventWhen(ev), truncate(ev.Subject, 60), truncate(location, 25), ev.ID)
	}
	return w.Flush()
}

func cmdEventRespond(args []string) error {
	fs := flag.NewFlagSet("event-respond", flag.ExitOnError)
	account := fs.String("account", "", "account name or email")
	accept := fs.Bool("accept", false, "accept the invitation")
	decline := fs.Bool("decline", false, "decline the invitation")
	tentative := fs.Bool("tentative", false, "tentatively accept")
	comment := fs.String("comment", "", "optional response comment")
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
		return fmt.Errorf("usage: outlookgo event-respond <id> --accept|--decline|--tentative")
	}
	var selections []string
	if *accept {
		selections = append(selections, graph.ResponseAccept)
	}
	if *decline {
		selections = append(selections, graph.ResponseDecline)
	}
	if *tentative {
		selections = append(selections, graph.ResponseTentative)
	}
	if len(selections) != 1 {
		return fmt.Errorf("exactly one of --accept, --decline or --tentative is required")
	}
	response := selections[0]
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	if err := requireGraphAccount(acct); err != nil {
		return err
	}
	if err := graph.NewClient(*acct).RespondEvent(context.Background(), rest[0], response, *comment, true); err != nil {
		return err
	}
	fmt.Printf("Response sent (%s).\n", response)
	return nil
}
