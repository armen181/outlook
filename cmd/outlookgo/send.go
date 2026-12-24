package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"path/filepath"
	"strconv"
	"strings"
)

func cmdSend(args []string) error {
	fs := flag.NewFlagSet("send", flag.ExitOnError)
	account := fs.String("account", "", "account name or email")
	to := fs.String("to", "", "recipients (comma separated)")
	cc := fs.String("cc", "", "cc recipients")
	bcc := fs.String("bcc", "", "bcc recipients")
	subject := fs.String("subject", "", "subject")
	body := fs.String("body", "", "body text (use - for stdin)")
	bodyFile := fs.String("body-file", "", "read body from file")
	html := fs.Bool("html", false, "body is HTML")
	attach := fs.String("attach", "", "attachments (comma separated paths)")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if *to+*cc+*bcc == "" || (*body == "" && *bodyFile == "") {
		return fmt.Errorf("usage: outlookgo send --to a@b --subject S (--body B | --body-file f)")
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
	text, err := readBody(*body, *bodyFile)
	if err != nil {
		return err
	}
	attachments, err := loadAttachments(*attach)
	if err != nil {
		return err
	}

	ctx := context.Background()
	toList, ccList, bccList := parseList(*to), parseList(*cc), parseList(*bcc)

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		msg := graph.DraftMessage{Subject: *subject}
		ct := "text"
		if *html {
			ct = "html"
		}
		msg.Body = &graph.ItemBody{ContentType: ct, Content: text}
		for _, a := range toList {
			msg.ToRecipients = append(msg.ToRecipients, graph.Recipient{EmailAddress: graph.EmailAddress{Address: a}})
		}
		for _, a := range ccList {
			msg.CcRecipients = append(msg.CcRecipients, graph.Recipient{EmailAddress: graph.EmailAddress{Address: a}})
		}
		for _, a := range bccList {
			msg.BccRecipients = append(msg.BccRecipients, graph.Recipient{EmailAddress: graph.EmailAddress{Address: a}})
		}
		for _, att := range attachments {
			msg.Attachments = append(msg.Attachments, graph.FileAttachment(att.Filename, att.ContentType, att.Data))
		}
		if err := client.SendMessage(ctx, msg, true); err != nil {
			return err
		}
	} else {
		secret, err := imapSecret(acct)
		if err != nil {
			return err
		}
		out := imapmail.Outgoing{
			From:        acct.Email,
			To:          toList,
			Cc:          ccList,
			Bcc:         bccList,
			Subject:     *subject,
			Attachments: attachments,
		}
		if *html {
			out.HTMLBody = text
		} else {
			out.TextBody = text
		}
		if err := imapmail.Send(*acct, secret, out); err != nil {
			return err
		}
	}
	fmt.Println("Message sent.")
	return nil
}
func loadAttachments(list string) ([]imapmail.OutgoingAttachment, error) {
	var out []imapmail.OutgoingAttachment
	for _, path := range parseList(list) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		out = append(out, imapmail.OutgoingAttachment{
			Filename:    filepath.Base(path),
			ContentType: guessContentType(path),
			Data:        data,
		})
	}
	return out, nil
}
func guessContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".log", ".md":
		return "text/plain"
	case ".html", ".htm":
		return "text/html"
	case ".pdf":
		return "application/pdf"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".zip":
		return "application/zip"
	case ".csv":
		return "text/csv"
	case ".json":
		return "application/json"
	default:
		return "application/octet-stream"
	}
}
func cmdReply(args []string) error {
	fs, account, _, folder := flagSet("reply")
	all := fs.Bool("all", false, "reply to all")
	body := fs.String("body", "", "reply text")
	bodyFile := fs.String("body-file", "", "read reply text from file")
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
		return fmt.Errorf("usage: outlookgo reply <id|uid> [--all] --body text")
	}
	id := rest[0]
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	text, err := readBody(*body, *bodyFile)
	if err != nil {
		return err
	}
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		if err := client.Reply(ctx, id, text, *all); err != nil {
			return err
		}
		fmt.Println("Reply sent.")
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
	out, err := c.BuildReply(f, uint32(uid), acct.Email, *all, text)
	if err != nil {
		return err
	}
	if err := imapmail.Send(*acct, secret, *out); err != nil {
		return err
	}
	fmt.Println("Reply sent.")
	return nil
}
func cmdForward(args []string) error {
	fs, account, _, folder := flagSet("forward")
	to := fs.String("to", "", "recipients")
	body := fs.String("body", "", "intro text")
	bodyFile := fs.String("body-file", "", "read intro text from file")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if *to == "" {
		return fmt.Errorf("usage: outlookgo forward <id|uid> --to a@b")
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
		return fmt.Errorf("usage: outlookgo forward <id|uid> --to a@b")
	}
	id := rest[0]
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	text, err := readBody(*body, *bodyFile)
	if err != nil {
		return err
	}
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		if err := client.Forward(ctx, id, text, parseList(*to)); err != nil {
			return err
		}
		fmt.Println("Message forwarded.")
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
	out, err := c.BuildForward(f, uint32(uid), acct.Email, parseList(*to), text)
	if err != nil {
		return err
	}
	if err := imapmail.Send(*acct, secret, *out); err != nil {
		return err
	}
	fmt.Println("Message forwarded.")
	return nil
}
