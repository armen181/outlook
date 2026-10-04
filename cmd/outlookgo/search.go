package main

import (
	"context"
	"fmt"
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
)

func cmdSearch(args []string) error {
	fs, account, jsonOut, folder := flagSet("search")
	top := fs.Int("top", 25, "max results")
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
		return fmt.Errorf("usage: outlookgo search <query> [--folder inbox]")
	}
	query := strings.Join(rest, " ")
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		var msgs []graph.Message
		var err error
		if *folder != "" && *folder != "inbox" {
			msgs, err = client.ListMessages(ctx, graph.ListOptions{Folder: *folder, Top: *top, Search: query})
		} else {
			msgs, err = client.SearchMessages(ctx, query, *top)
		}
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
	f := *folder
	if f == "" {
		f = "INBOX"
	}
	msgs, err := c.Search(f, query, *top)
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(msgs)
	}
	printIMAPMessages(msgs)
	return nil
}
func cmdAttachments(args []string) error {
	fs, account, jsonOut, folder := flagSet("attachments")
	saveDir := fs.String("save", "", "directory to save attachments into")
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
		return fmt.Errorf("usage: outlookgo attachments <id|uid> [--save dir]")
	}
	id := rest[0]
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		atts, err := client.ListAttachments(ctx, id)
		if err != nil {
			return err
		}
		if *saveDir == "" {
			if *jsonOut {
				return printJSON(atts)
			}
			w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tTYPE\tSIZE\tID")
			for _, a := range atts {
				fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", a.Name, a.ContentType, a.Size, a.ID)
			}
			return w.Flush()
		}
		if err := os.MkdirAll(*saveDir, 0o755); err != nil {
			return err
		}
		var saved []string
		for _, a := range atts {
			path := filepath.Join(*saveDir, filepath.Base(a.Name))
			f, err := os.Create(path)
			if err != nil {
				return err
			}
			if err := client.DownloadAttachment(ctx, id, a.ID, f); err != nil {
				f.Close()
				return err
			}
			f.Close()
			saved = append(saved, path)
		}
		if *jsonOut {
			return printJSON(saved)
		}
		for _, p := range saved {
			fmt.Println(p)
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
	if *jsonOut && *saveDir == "" {
		return printJSON(msg.Attachments)
	}
	if *saveDir == "" {
		w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tTYPE\tSIZE")
		for _, a := range msg.Attachments {
			fmt.Fprintf(w, "%s\t%s\t%d\n", a.Filename, a.ContentType, len(a.Data))
		}
		return w.Flush()
	}
	saved, err := imapmail.SaveAttachments(msg.Attachments, *saveDir)
	if err != nil {
		return err
	}
	for _, p := range saved {
		fmt.Println(p)
	}
	return nil
}
