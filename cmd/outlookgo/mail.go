package main

import (
	"context"
	"fmt"
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"strings"
	"text/tabwriter"
	"time"
)

func cmdFolders(args []string) error {
	fs, account, jsonOut, _ := flagSet("folders")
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
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		folders, err := client.ListFolders(ctx)
		if err != nil {
			return err
		}
		if *jsonOut {
			return printJSON(folders)
		}
		w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tUNREAD\tTOTAL\tID")
		for _, f := range folders {
			fmt.Fprintf(w, "%s\t%d\t%d\t%s\n", f.DisplayName, f.UnreadItemCount, f.TotalItemCount, f.ID)
		}
		return w.Flush()
	}

	secret, err := imapSecret(acct)
	if err != nil {
		return err
	}
	c, err := imapmail.Connect(*acct, secret)
	if err != nil {
		return err
	}
	defer c.Close()
	folders, err := c.Folders()
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(folders)
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "MAILBOX\tATTRIBUTES")
	for _, f := range folders {
		attrs := make([]string, 0, len(f.Attrs))
		for _, a := range f.Attrs {
			attrs = append(attrs, string(a))
		}
		fmt.Fprintf(w, "%s\t%s\n", f.Name, strings.Join(attrs, " "))
	}
	return w.Flush()
}
func cmdList(args []string) error {
	fs, account, jsonOut, folder := flagSet("list")
	top := fs.Int("top", 25, "number of messages")
	unread := fs.Bool("unread", false, "only unread messages")
	search := fs.String("search", "", "search query")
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
	if *folder == "" {
		*folder = "inbox"
	}
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		opts := graph.ListOptions{Folder: *folder, Top: *top, UnreadOnly: *unread, Search: *search}
		if *search != "" && *folder == "inbox" {
			msgs, err := client.SearchMessages(ctx, *search, *top)
			if err != nil {
				return err
			}
			return printGraphMessages(msgs, *jsonOut)
		}
		msgs, err := client.ListMessages(ctx, opts)
		if err != nil {
			return err
		}
		return printGraphMessages(msgs, *jsonOut)
	}

	secret, err := imapSecret(acct)
	if err != nil {
		return err
	}
	c, err := imapmail.Connect(*acct, secret)
	if err != nil {
		return err
	}
	defer c.Close()
	imapFolder := *folder
	if strings.EqualFold(imapFolder, "inbox") {
		imapFolder = "INBOX"
	}
	var msgs []imapmail.MessageSummary
	if *search != "" {
		msgs, err = c.Search(imapFolder, *search, *top)
	} else {
		msgs, err = c.List(imapFolder, *top)
	}
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(msgs)
	}
	printIMAPMessages(msgs)
	return nil
}
func printGraphMessages(msgs []graph.Message, jsonOut bool) error {
	if jsonOut {
		return printJSON(msgs)
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "READ\tDATE\tFROM\tSUBJECT\tID")
	for _, m := range msgs {
		read := " "
		if m.IsRead != nil && *m.IsRead {
			read = "✓"
		}
		date := m.ReceivedDateTime
		if t, err := time.Parse(time.RFC3339, m.ReceivedDateTime); err == nil {
			date = t.Local().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", read, date, truncate(headerAddress(m.From), 30), truncate(m.Subject, 60), m.ID)
	}
	return w.Flush()
}
func printIMAPMessages(msgs []imapmail.MessageSummary) {
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "READ\tDATE\tFROM\tSUBJECT\tUID")
	for _, m := range msgs {
		read := " "
		for _, f := range m.Flags {
			if f == "\\Seen" {
				read = "✓"
			}
		}
		date := m.Date.Local().Format("2006-01-02 15:04")
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\n", read, date, truncate(m.From, 30), truncate(m.Subject, 60), m.UID)
	}
	_ = w.Flush()
}
