package main

import (
	"context"
	"fmt"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"strconv"
	"strings"
	"time"
)

func cmdRead(args []string) error {
	fs, account, jsonOut, folder := flagSet("read")
	htmlOut := fs.Bool("html", false, "output raw HTML body")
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
		return fmt.Errorf("usage: outlookgo read <id|uid> [--folder inbox]")
	}
	id := rest[0]
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		msg, err := client.GetMessage(ctx, id)
		if err != nil {
			return err
		}
		if *jsonOut {
			return printJSON(msg)
		}
		fmt.Printf("From:    %s\n", headerAddress(msg.From))
		if len(msg.ToRecipients) > 0 {
			var to []string
			for _, r := range msg.ToRecipients {
				to = append(to, headerAddress(&r))
			}
			fmt.Printf("To:      %s\n", strings.Join(to, ", "))
		}
		fmt.Printf("Date:    %s\nSubject: %s\nID:      %s\n", msg.ReceivedDateTime, msg.Subject, msg.ID)
		if msg.HasAttachments != nil && *msg.HasAttachments {
			atts, err := client.ListAttachments(ctx, id)
			if err == nil {
				var names []string
				for _, a := range atts {
					names = append(names, fmt.Sprintf("%s (%s, %d bytes)", a.Name, a.ContentType, a.Size))
				}
				fmt.Printf("Attach:  %s\n", strings.Join(names, "; "))
			}
		}
		fmt.Println(strings.Repeat("-", 72))
		if msg.Body != nil {
			body := msg.Body.Content
			switch {
			case *htmlOut:
				fmt.Println(body)
			case msg.Body.IsHTML():
				fmt.Println(stripHTML(body))
			default:
				fmt.Println(body)
			}
		}
		return nil
	}

	uid, err := strconv.ParseUint(id, 10, 32)
	if err != nil {
		return fmt.Errorf("IMAP message reference must be a numeric UID, got %q", id)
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
	f := *folder
	if f == "" {
		f = "INBOX"
	}
	msg, err := c.Read(f, uint32(uid))
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(msg)
	}
	fmt.Printf("From:    %s\nTo:      %s\n", msg.From, msg.To)
	if msg.Cc != "" {
		fmt.Printf("Cc:      %s\n", msg.Cc)
	}
	fmt.Printf("Date:    %s\nSubject: %s\n", msg.Date.Format(time.RFC3339), msg.Subject)
	if len(msg.Attachments) > 0 {
		var names []string
		for _, a := range msg.Attachments {
			names = append(names, fmt.Sprintf("%s (%s, %d bytes)", a.Filename, a.ContentType, len(a.Data)))
		}
		fmt.Printf("Attach:  %s\n", strings.Join(names, "; "))
	}
	fmt.Println(strings.Repeat("-", 72))
	switch {
	case *htmlOut && msg.HTML != "":
		fmt.Println(msg.HTML)
	case msg.Text != "":
		fmt.Println(msg.Text)
	case msg.HTML != "":
		fmt.Println(stripHTML(msg.HTML))
	}
	return nil
}
func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
