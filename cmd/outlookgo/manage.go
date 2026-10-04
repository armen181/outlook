package main

import (
	"context"
	"fmt"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"strconv"
)

func cmdMove(args []string) error {
	fs, account, _, folder := flagSet("move")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	cfg, err := resolver()
	if err != nil {
		return err
	}
	ref, rest := splitAccount(cfg, fs.Args(), 2)
	if ref == "" {
		ref = *account
	}
	if len(rest) < 2 {
		return fmt.Errorf("usage: outlookgo move <id|uid> <destination-folder>")
	}
	id, dest := rest[0], rest[1]
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		if _, err := client.MoveMessage(ctx, id, dest); err != nil {
			return err
		}
		fmt.Println("Message moved.")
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
	if err := c.Move(f, []uint32{uint32(uid)}, dest); err != nil {
		return err
	}
	fmt.Println("Message moved.")
	return nil
}
func cmdDelete(args []string) error {
	fs, account, _, folder := flagSet("delete")
	permanent := fs.Bool("permanent", false, "delete permanently (skip Trash)")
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
		return fmt.Errorf("usage: outlookgo delete <id|uid> [--permanent]")
	}
	id := rest[0]
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		if *permanent {
			if err := client.DeleteMessage(ctx, id); err != nil {
				return err
			}
		} else {
			if _, err := client.MoveMessage(ctx, id, graph.FolderDeletedItems); err != nil {
				return err
			}
		}
		fmt.Println("Message deleted.")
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
	if err := c.Delete(f, []uint32{uint32(uid)}, *permanent); err != nil {
		return err
	}
	fmt.Println("Message deleted.")
	return nil
}
func cmdMark(args []string) error {
	fs, account, _, folder := flagSet("mark")
	unread := fs.Bool("unread", false, "mark as unread")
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
		return fmt.Errorf("usage: outlookgo mark <id|uid> [--unread]")
	}
	id := rest[0]
	acct, err := resolveAccount(cfg, ref)
	if err != nil {
		return err
	}
	ctx := context.Background()

	if acct.Protocol == config.ProtocolGraph {
		client := graph.NewClient(*acct)
		if err := client.SetRead(ctx, id, !*unread); err != nil {
			return err
		}
	} else {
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
		if err := c.MarkSeen(f, []uint32{uint32(uid)}, !*unread); err != nil {
			return err
		}
	}
	if *unread {
		fmt.Println("Marked as unread.")
	} else {
		fmt.Println("Marked as read.")
	}
	return nil
}
